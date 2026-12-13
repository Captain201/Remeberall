package main

// Scheduler (docs/09 section 6, docs/14): one goroutine, a tick every 20 seconds, work keyed to the Brisbane clock.
// Everything is idempotent through trigger_marks and kv so a restart catches up without double firing.

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func (a *App) kvGet(k string) string {
	var v string
	a.db.Do(func(c *Conn) error {
		if r, _ := c.One("SELECT value FROM kv WHERE key=?", k); r != nil {
			v = r.Str("value")
		}
		return nil
	})
	return v
}

func (a *App) kvSet(k, v string) {
	a.db.Do(func(c *Conn) error {
		c.Exec("INSERT INTO kv(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", k, v)
		return nil
	})
}

func (a *App) schedulerLoop(stop <-chan struct{}) {
	t := time.NewTicker(20 * time.Second)
	defer t.Stop()
	a.schedTick(time.Now()) // catch up straight away
	lastMin := ""
	for {
		select {
		case <-stop:
			return
		case now := <-t.C:
			if m := now.In(a.cfg.Loc).Format("15:04"); m != lastMin {
				lastMin = m
				a.schedTick(now)
			}
		}
	}
}

func (a *App) schedTick(now time.Time) {
	defer func() {
		if p := recover(); p != nil {
			log.Printf("[sched] panic: %v", p)
		}
	}()
	n := now.In(a.cfg.Loc)
	day, hm := n.Format("2006-01-02"), n.Format("15:04")
	a.runScheduleTriggers(n, day, hm)
	if a.cfg.DueCheckTime <= hm && a.kvGet("last_due_day") != day {
		a.kvSet("last_due_day", day)
		a.dailyDue(day)
		a.dailyHousekeeping()
	}
	if a.cfg.BackupTime <= hm && a.kvGet("last_backup_day") != day {
		a.kvSet("last_backup_day", day)
		if name, err := a.backupNow(); err != nil {
			log.Printf("[backup] failed: %v", err)
		} else {
			log.Printf("[backup] wrote %s", name)
		}
	}
	if n.Minute()%10 == 0 {
		a.scheduledRecurrence()
	}
	if a.cfg.CTURL != "" && a.cfg.CTToken != "" {
		if last := a.kvGet("staff_sync_at"); last == "" || mustTime(last).Before(now.Add(-6*time.Hour)) {
			a.syncStaff()
		}
	}
}

func mustTime(s string) time.Time { t, _ := time.Parse(time.RFC3339, s); return t }

func (a *App) sysCx(c *Conn) *Cx {
	cx := a.newCx(c, &User{ID: "system", Name: "Remeberall", Access: "editor"}, true, nil)
	cx.actor = "system"
	return cx
}

func (a *App) scheduledRecurrence() {
	var cx *Cx
	a.db.Tx(func(c *Conn) error {
		cx = a.sysCx(c)
		if cx.runScheduledRecurrence() > 0 {
			return cx.flushNotes()
		}
		cx = nil
		return nil
	})
	if cx != nil {
		a.afterCommit(cx)
	}
}

// mark returns true if (automation, task, kind, day) had not fired before and records it.
func mark(c *Conn, aid, tid int64, kind, day string) bool {
	_, ch, err := c.Exec("INSERT OR IGNORE INTO trigger_marks(automation_id,task_id,kind,day) VALUES(?,?,?,?)", aid, tid, kind, day)
	return err == nil && ch > 0
}

func (a *App) runScheduleTriggers(n time.Time, day, hm string) {
	var jobs []job
	a.db.Tx(func(c *Conn) error {
		autos, _ := c.Query(`SELECT * FROM automations WHERE enabled=1 AND (triggers LIKE '%schedule.daily%' OR triggers LIKE '%schedule.weekly%')`)
		for _, au := range autos {
			var trigs []Block
			json.Unmarshal([]byte(au.Str("triggers")), &trigs)
			for _, t := range trigs {
				if t.Type != "schedule.daily" && t.Type != "schedule.weekly" {
					continue
				}
				at := pStr(t.Params, "time")
				if at == "" || hm < at {
					continue
				}
				if t.Type == "schedule.weekly" {
					ok := false
					l, _ := t.Params["weekdays"].([]any)
					for _, d := range l {
						if f, _ := d.(float64); int(f) == int(n.Weekday()) {
							ok = true
						}
					}
					if !ok {
						continue
					}
				}
				if mark(c, au.Int("id"), 0, t.Type+":"+at, day) {
					jobs = append(jobs, job{autoID: au.Int("id"), ev: Event{Type: t.Type, ProjectID: au.Int("project_id")}, key: t.Type})
				}
			}
		}
		return nil
	})
	if len(jobs) > 0 && a.engine != nil {
		a.engine.enqueueJobs(jobs)
	}
}

// dailyDue: notifications for due soon / overdue Tasks, and the date triggers of Automations.
func (a *App) dailyDue(day string) {
	tomorrow := addDays(day, 1)
	var cx *Cx
	var jobs []job
	err := a.db.Tx(func(c *Conn) error {
		cx = a.sysCx(c)
		type item struct {
			id    int64
			title string
			due   string
			kind  string
		}
		perUser := map[string][]item{}
		order := []string{}
		add := func(uid string, it item) {
			if _, ok := perUser[uid]; !ok {
				order = append(order, uid)
			}
			perUser[uid] = append(perUser[uid], it)
		}
		soon, _ := c.Query(`SELECT t.id,t.title,t.due_date,t.assignee_id FROM tasks t JOIN statuses s ON s.id=t.status_id
			WHERE t.deleted_at IS NULL AND s.type<>'done' AND t.due_date IN (?,?) ORDER BY t.due_date,t.id`, day, tomorrow)
		for _, t := range soon {
			if !mark(c, 0, t.Int("id"), "due_soon", day) {
				continue
			}
			to := []string{}
			if t.Str("assignee_id") != "" {
				to = append(to, t.Str("assignee_id"))
			}
			cr, _ := c.Query("SELECT user_id FROM task_collaborators WHERE task_id=?", t.Int("id"))
			for _, r := range cr {
				to = append(to, r.Str("user_id"))
			}
			for _, u := range to {
				add(u, item{t.Int("id"), t.Str("title"), t.Str("due_date"), "task.due_soon"})
			}
		}
		over, _ := c.Query(`SELECT t.id,t.title,t.due_date,t.assignee_id FROM tasks t JOIN statuses s ON s.id=t.status_id
			WHERE t.deleted_at IS NULL AND s.type<>'done' AND t.assignee_id IS NOT NULL AND t.due_date<? AND t.due_date>=? ORDER BY t.due_date,t.id`, day, addDays(day, -3))
		for _, t := range over {
			if mark(c, 0, t.Int("id"), "overdue", t.Str("due_date")) {
				add(t.Str("assignee_id"), item{t.Int("id"), t.Str("title"), t.Str("due_date"), "task.overdue"})
			}
		}
		for _, uid := range order {
			items := perUser[uid]
			for i, it := range items {
				if i >= 5 {
					break
				}
				verb := "is due today"
				if it.kind == "task.overdue" {
					verb = "is overdue"
				} else if it.due == tomorrow {
					verb = "is due tomorrow"
				}
				cx.notify(Note{Kind: it.kind, To: []string{uid}, TaskID: it.id, ProjectID: cx.anyProject(it.id), Title: it.title + " " + verb,
					Message: "Due " + it.due, Link: "/?task=" + sk(it.id), RefKind: "task", RefID: sk(it.id), RefLabel: it.title, Private: !cx.noteDetails(it.id)})
			}
			if len(items) > 5 {
				cx.notify(Note{Kind: items[0].kind, To: []string{uid}, Title: fmt.Sprintf("and %d more tasks need attention", len(items)-5), Link: "/my-tasks",
					RefKind: "user", RefID: uid + ":" + day, RefLabel: "My Tasks"})
			}
		}
		// Automation date triggers
		autos, _ := c.Query(`SELECT * FROM automations WHERE enabled=1 AND triggers LIKE '%"date.%'`)
		for _, au := range autos {
			var trigs []Block
			json.Unmarshal([]byte(au.Str("triggers")), &trigs)
			for _, t := range trigs {
				col, target, kind := "", "", ""
				switch t.Type {
				case "date.due_in":
					col, target, kind = "due_date", addDays(day, int(pInt(t.Params, "days"))), "due_in:"+strconv.FormatInt(pInt(t.Params, "days"), 10)
				case "date.start_in":
					col, target, kind = "start_date", addDays(day, int(pInt(t.Params, "days"))), "start_in:"+strconv.FormatInt(pInt(t.Params, "days"), 10)
				case "date.overdue":
					col, target, kind = "due_date", addDays(day, -1), "overdue"
				default:
					continue
				}
				var rows []Row
				if au.Int("project_id") == 0 { // My automations: tasks assigned to the owner
					rows, _ = c.Query(`SELECT t.id FROM tasks t JOIN statuses s ON s.id=t.status_id
						WHERE t.assignee_id=? AND t.deleted_at IS NULL AND s.type<>'done' AND t.`+col+`=? ORDER BY t.id LIMIT 500`, au.Str("created_by"), target)
				} else {
					rows, _ = c.Query(`SELECT t.id FROM placements pl JOIN tasks t ON t.id=pl.task_id JOIN statuses s ON s.id=t.status_id
						WHERE pl.project_id=? AND t.deleted_at IS NULL AND s.type<>'done' AND t.`+col+`=? ORDER BY t.id LIMIT 500`, au.Int("project_id"), target)
				}
				for _, r := range rows {
					if mark(c, au.Int("id"), r.Int("id"), kind, target) {
						jobs = append(jobs, job{autoID: au.Int("id"), ev: Event{Type: t.Type, TaskID: r.Int("id"), ProjectID: au.Int("project_id")}, key: t.Type})
					}
				}
			}
		}
		return cx.flushNotes()
	})
	if err != nil {
		log.Printf("[sched] daily due failed: %v", err)
		return
	}
	a.afterCommit(cx)
	if len(jobs) > 0 {
		a.engine.enqueueJobs(jobs)
	}
}

func (a *App) dailyHousekeeping() {
	if n := a.purgeExpiredTrash(); n > 0 {
		log.Printf("[trash] purged %d item(s)", n)
	}
	a.db.Tx(func(c *Conn) error {
		now := time.Now()
		cut := now.AddDate(0, 0, -30).Unix()
		// changes older than 30 days are pruned; clients that far behind re-bootstrap (min_rev)
		if r, _ := c.One("SELECT COALESCE(MAX(rev),0) AS m FROM changes WHERE at<?", cut); r != nil && r.Int("m") > 0 {
			c.Exec("INSERT INTO kv(key,value) VALUES('min_rev',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", strconv.FormatInt(r.Int("m"), 10))
			c.Exec("DELETE FROM changes WHERE rev<=?", r.Int("m"))
		}
		c.Exec("DELETE FROM cmd_log WHERE at<?", now.Add(-48*time.Hour).Unix())
		c.Exec("DELETE FROM sessions WHERE expires<?", now.Unix())
		c.Exec("DELETE FROM trigger_marks WHERE day<?", addDays(today(a.cfg.Loc), -45))
		c.Exec("DELETE FROM notifications WHERE at<? AND read_at IS NOT NULL", now.AddDate(0, 0, -90).UTC().Format(time.RFC3339))
		c.Exec("DELETE FROM ct_ack_sent WHERE at<?", now.AddDate(0, 0, -30).Unix())
		c.Exec(`DELETE FROM automation_runs WHERE id NOT IN (SELECT id FROM automation_runs r2 WHERE r2.automation_id=automation_runs.automation_id ORDER BY id DESC LIMIT 200)`)
		return nil
	})
}

// syncStaff reads the optional Captain's Tools staff list (docs/11 section 4). The endpoint shape is an assumption (docs/17).
func (a *App) syncStaff() {
	status := map[string]any{"at": nowUTC()}
	req, _ := http.NewRequest("GET", strings.TrimRight(a.cfg.CTURL, "/")+"/api/staff", nil)
	req.Header.Set("Authorization", "Bearer "+a.cfg.CTToken)
	res, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err == nil {
		defer res.Body.Close()
		var staff []struct {
			ID     any    `json:"id"`
			Name   string `json:"name"`
			Email  string `json:"email"`
			Role   string `json:"role"`
			Access string `json:"access_for_basana"`
			Active *bool  `json:"active"`
		}
		b, _ := io.ReadAll(io.LimitReader(res.Body, 4<<20))
		if res.StatusCode != 200 {
			err = fmt.Errorf("status %d", res.StatusCode)
		} else if e := json.Unmarshal(b, &staff); e != nil {
			err = e
		} else {
			a.db.Tx(func(c *Conn) error {
				for _, s := range staff {
					id := fmt.Sprint(s.ID)
					if f, ok := s.ID.(float64); ok {
						id = strconv.FormatInt(int64(f), 10)
					}
					if id == "" || id == "<nil>" {
						continue
					}
					access := s.Access
					if access == "" {
						access = a.cfg.roleAccess(strings.ToLower(s.Role))
					}
					active := s.Active == nil || *s.Active
					if ex, _ := c.One("SELECT id FROM users WHERE id=?", id); ex == nil {
						c.Exec("INSERT INTO users(id,name,email,role,access,active) VALUES(?,?,?,?,?,?)", id, firstNonEmpty(s.Name, id), s.Email, s.Role, access, btoi(active))
					} else {
						c.Exec("UPDATE users SET name=?,email=?,role=?,access=?,active=? WHERE id=?", firstNonEmpty(s.Name, id), s.Email, s.Role, access, btoi(active), id)
					}
					touch(c, "users", id, "")
				}
				return nil
			})
			status["ok"], status["count"] = true, len(staff)
			a.hub.wake()
		}
	}
	if err != nil {
		status["ok"], status["error"] = false, err.Error()
		log.Printf("[staff] sync failed: %v", err)
	}
	a.kvSet("staff_sync_at", nowUTC())
	b, _ := json.Marshal(status)
	a.kvSet("staff_sync", string(b))
}

func firstNonEmpty(s ...string) string {
	for _, x := range s {
		if x != "" {
			return x
		}
	}
	return ""
}
