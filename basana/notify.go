package main

// Notifications (docs/11): one event, two views. The bell entry and the ct_outbox row are written in the same
// transaction as the change that caused them. The sender, acks, receipts and status catch-up run in the background.

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type Note struct {
	Kind      string
	To        []string
	TaskID    int64
	ProjectID int64
	Title     string
	Message   string
	Link      string
	RefKind   string
	RefID     string
	RefLabel  string
	Private   bool   // hide details (private Project with "send details" off)
	Level     string // overrides the type's default level (Automations)
}

type pendingNote struct{ Note }

type notifType struct {
	Type    string `json:"type"`
	Label   string `json:"label"`
	Default string `json:"default"`
	Max     string `json:"max"`
}

var notifTypes = []notifType{
	{"comment.mentioned", "Someone mentions you", "medium", "high"},
	{"task.assigned", "A task is assigned to you", "medium", "high"},
	{"task.due_soon", "A task is due soon", "high", "high"},
	{"task.overdue", "A task is overdue", "high", "high"},
	{"project.added_private", "You are added to a private project", "medium", "high"},
	{"project.ownership_received", "You become a project Owner", "high", "high"},
	{"project.owner_reassigned", "A project you collaborate on gets a new Owner", "medium", "high"},
	{"comment.followed", "A comment on a task you follow", "low", "medium"},
	{"task.completed_by_other", "Someone completes your task", "low", "medium"},
	{"task.unblocked", "A task you own is unblocked", "low", "medium"},
	{"task.due_changed", "The due date changes on a task you follow", "low", "medium"},
	{"task.collaborator_added", "You are added as a task collaborator", "medium", "high"},
	{"task.recurred", "A repeating task comes back", "low", "medium"},
	{"email.thread_reply", "A reply arrives on a linked email", "low", "medium"},
	{"automation.paused", "An automation is paused", "medium", "high"},
	{"automation.failed", "An automation couldn't run", "medium", "high"},
	{"automation.message", "An automation notifies you", "medium", "high"},
	{"google.broken", "Your Google connection needs attention", "medium", "high"},
}

func notifTypeList() []notifType { return notifTypes }

func notifLevelsDefaults() map[string]string {
	m := map[string]string{}
	for _, t := range notifTypes {
		m[t.Type] = t.Default
	}
	return m
}

func levelRank(l string) int {
	switch l {
	case "high":
		return 3
	case "medium":
		return 2
	case "low":
		return 1
	}
	return 0
}

// userLevels returns the User's chosen levels merged over the defaults.
func userLevels(c *Conn, uid string) map[string]string {
	lv := notifLevelsDefaults()
	if r, _ := c.One("SELECT value FROM prefs WHERE user_id=? AND key='notif_levels'", uid); r != nil {
		var m map[string]string
		if json.Unmarshal([]byte(r.Str("value")), &m) == nil {
			for k, v := range m {
				if _, ok := lv[k]; ok && (v == "none" || levelRank(v) > 0) {
					lv[k] = v
				}
			}
		}
	}
	return lv
}

func (cx *Cx) notify(n Note) {
	if len(n.To) == 0 {
		return
	}
	cx.notes = append(cx.notes, pendingNote{n})
}

// noteDetails says whether a Task's details may be sent to Captain's Tools in notifications.
func (cx *Cx) noteDetails(taskID int64) bool {
	ps := cx.taskProjects(taskID)
	if len(ps) == 0 {
		return true
	}
	for _, p := range ps {
		if r := cx.q1("SELECT notify_details FROM projects WHERE id=?", p); r != nil && r.Int("notify_details") == 1 {
			return true
		}
	}
	return false
}

func (cx *Cx) actorLabel() (string, string) {
	if cx.actor == "system" {
		return "system", "Remeberall"
	}
	if strings.HasPrefix(cx.actor, "automation:") {
		id, _ := strconv.ParseInt(strings.TrimPrefix(cx.actor, "automation:"), 10, 64)
		if r := cx.q1("SELECT name FROM automations WHERE id=?", id); r != nil {
			return cx.actor, "Automation: " + r.Str("name")
		}
		return cx.actor, "Automation"
	}
	return cx.actor, cx.userName(cx.actor)
}

func cutWords(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	cut := string(r[:n-1])
	if i := strings.LastIndex(cut, " "); i > n/2 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,.;:") + "…"
}

type bellEntry struct {
	uid, level string
}

// flushNotes turns the queued Notes into bell entries and outbox events (inside the open transaction).
func (cx *Cx) flushNotes() error {
	if len(cx.notes) == 0 {
		return nil
	}
	levels := map[string]map[string]string{}
	type pick struct {
		idx   int
		level string
	}
	best := map[string]pick{}
	for i, n := range cx.notes {
		for _, uid := range n.To {
			if uid == cx.actor || uid == "" {
				continue
			}
			ur := cx.userRow(uid)
			if ur == nil || ur.Int("active") != 1 {
				continue
			}
			lv, ok := levels[uid]
			if !ok {
				lv = userLevels(cx.c, uid)
				levels[uid] = lv
			}
			l := lv[n.Kind]
			if n.Level != "" && lv[n.Kind] != "none" {
				l = n.Level
			}
			if l == "" {
				l = "medium"
			}
			if l == "none" {
				continue
			}
			key := uid + "|" + n.RefKind + "|" + n.RefID
			if cur, seen := best[key]; !seen || levelRank(l) > levelRank(cur.level) {
				best[key] = pick{i, l}
			}
		}
	}
	aid, aname := cx.actorLabel()
	for i, n := range cx.notes {
		var rec []bellEntry
		seen := map[string]bool{}
		for _, uid := range n.To {
			if seen[uid] {
				continue
			}
			seen[uid] = true
			if p, ok := best[uid+"|"+n.RefKind+"|"+n.RefID]; ok && p.idx == i {
				rec = append(rec, bellEntry{uid, p.level})
			}
		}
		if len(rec) == 0 {
			continue
		}
		title, msg := cutWords(n.Title, 100), cutWords(n.Message, 500)
		if n.Private {
			title, msg = "A task in a private project", ""
		}
		evID := uuid4()
		top, users := "low", []string{}
		for _, r := range rec {
			if levelRank(r.level) > levelRank(top) {
				top = r.level
			}
			users = append(users, r.uid)
		}
		ref := map[string]any{"kind": n.RefKind, "id": n.RefID, "label": n.RefLabel, "body": msg, "actor": map[string]any{"id": aid, "name": aname}}
		for _, r := range rec {
			var t, p any
			if n.TaskID != 0 {
				t = n.TaskID
			}
			if n.ProjectID != 0 {
				p = n.ProjectID
			}
			id := cx.exec(`INSERT INTO notifications(user_id,task_id,project_id,kind,message,priority,at,ref,event_id,link) VALUES(?,?,?,?,?,?,?,?,?,?)`,
				r.uid, t, p, n.Kind, title, r.level, cx.now, toJSON(ref), evID, n.Link)
			cx.touchU("notifications", sk(id), r.uid)
		}
		ev := map[string]any{"id": evID, "type": n.Kind, "level": top, "title": title, "to": map[string]any{"users": users}, "link": n.Link, "at": cx.now,
			"actor": map[string]any{"id": aid, "name": aname}, "ref": map[string]any{"kind": n.RefKind, "id": n.RefID, "label": cutWords(n.RefLabel, 100)}}
		if msg != "" {
			ev["message"] = msg
		}
		if n.ProjectID != 0 {
			ev["meta"] = map[string]any{"project": strconv.FormatInt(n.ProjectID, 10)}
		}
		if n.Private {
			ev["ref"] = map[string]any{"kind": n.RefKind, "id": n.RefID}
		}
		st := 0
		if !cx.app.ctEnabled() {
			st = -1 // skipped: no Captain's Tools address or secret
		}
		cx.exec("INSERT INTO ct_outbox(event_id,kind,payload,attempts,created,next_at) VALUES(?,?,?,?,?,?)", evID, "notify", toJSON(ev), st, time.Now().Unix(), time.Now().Unix())
		cx.outbox = true
	}
	cx.notes = nil
	return nil
}

func (a *App) ctEnabled() bool { return a.cfg.NotifyURL != "" && a.cfg.SSOSecret != "" }

// ---------- sender ----------

func (a *App) kickOutbox() {
	select {
	case a.outboxKick <- struct{}{}:
	default:
	}
}

var ctBackoff = []time.Duration{5 * time.Second, 15 * time.Second, time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour, 3 * time.Hour, 6 * time.Hour}

func (a *App) outboxLoop(stop <-chan struct{}) {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	catch := time.NewTicker(10 * time.Minute)
	defer catch.Stop()
	go a.statusCatchup()
	for {
		select {
		case <-stop:
			return
		case <-a.outboxKick:
		case <-t.C:
		case <-catch.C:
			go a.statusCatchup()
		}
		a.drainOutbox()
	}
}

func (a *App) ctPost(path, typ, key string, body map[string]any) (code int, resp []byte, err error) {
	tok := makeToken(a.cfg.SSOSecret, map[string]any{"v": 1, "typ": typ, "aud": "captainstools", "iss": a.cfg.SSOAudience,
		"iat": time.Now().Unix(), "exp": time.Now().Unix() + 60, "jti": randHex(8), key: body})
	cl := &http.Client{Timeout: 10 * time.Second}
	res, err := cl.PostForm(strings.TrimRight(a.cfg.NotifyURL, "/")+path, url.Values{"t": {tok}})
	if err != nil {
		return 0, nil, fmt.Errorf("unreachable")
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<16))
	return res.StatusCode, b, nil
}

func (a *App) drainOutbox() {
	if !a.ctEnabled() {
		return
	}
	var rows []Row
	a.db.Do(func(c *Conn) error {
		rows, _ = c.Query("SELECT * FROM ct_outbox WHERE attempts>=0 AND next_at<=? ORDER BY id LIMIT 25", time.Now().Unix())
		return nil
	})
	for _, r := range rows {
		var ev map[string]any
		json.Unmarshal([]byte(r.Str("payload")), &ev)
		path, typ, key := "", "notify", "event"
		if r.Str("kind") == "ack" {
			path, typ, key = "/ack", "ack", "ack"
		}
		code, body, err := a.ctPost(path, typ, key, ev)
		done, drop := false, false
		switch {
		case err != nil:
		case code >= 200 && code < 300:
			done = true
		case code == 400 || code == 413 || code == 403:
			drop = true
			log.Printf("[ct] %s dropped (%d)", r.Str("kind"), code)
		default:
			log.Printf("[ct] %s will retry (%d)", r.Str("kind"), code)
		}
		_ = body
		age := time.Since(time.Unix(r.Int("created"), 0))
		a.db.Tx(func(c *Conn) error {
			switch {
			case done || drop || age > 24*time.Hour:
				c.Exec("DELETE FROM ct_outbox WHERE id=?", r.Int("id"))
			default:
				n := int(r.Int("attempts")) + 1
				d := ctBackoff[len(ctBackoff)-1]
				if n <= len(ctBackoff) {
					d = ctBackoff[n-1]
				}
				c.Exec("UPDATE ct_outbox SET attempts=?,next_at=? WHERE id=?", n, time.Now().Add(d).Unix(), r.Int("id"))
			}
			return nil
		})
	}
	a.db.Tx(func(c *Conn) error { // tidy skipped rows
		c.Exec("DELETE FROM ct_outbox WHERE attempts<0 AND created<?", time.Now().Add(-48*time.Hour).Unix())
		return nil
	})
}

// queueAck stores an ack for the background sender. key guards duplicates (docs/11 section 6).
func queueAck(c *Conn, uid string, ref map[string]any, eventID string, guardKey string, window int64) {
	now := time.Now().Unix()
	if g, _ := c.One("SELECT at FROM ct_ack_sent WHERE user_id=? AND key=?", uid, guardKey); g != nil && (window == 0 || g.Int("at") > now-window) {
		return
	}
	c.Exec("INSERT OR REPLACE INTO ct_ack_sent(user_id,key,at) VALUES(?,?,?)", uid, guardKey, now)
	ack := map[string]any{"by": map[string]any{"id": uid}, "at": time.Now().UTC().Format(time.RFC3339)}
	if eventID != "" {
		ack["event_id"] = eventID
	} else {
		ack["ref"] = ref
	}
	c.Exec("INSERT INTO ct_outbox(event_id,kind,payload,attempts,created,next_at) VALUES(?,?,?,?,?,?)", uuid4(), "ack", toJSON(ack), 0, now, now)
}

// ---------- bell commands ----------

func init() {
	regPersonal("notification.read", cmdNotifRead)
	regPersonal("notification.opened", cmdNotifOpened)
	regPersonal("notification.settings", cmdNotifSettings)
}

func (cx *Cx) markRead(rows []Row) {
	for _, r := range rows {
		cx.exec("UPDATE notifications SET read_at=? WHERE id=? AND read_at IS NULL", cx.now, r.Int("id"))
		cx.touchU("notifications", sk(r.Int("id")), cx.actor)
		if r.Str("event_id") != "" && r.Str("priority") != "low" && cx.app.ctEnabled() {
			queueAck(cx.c, cx.actor, nil, r.Str("event_id"), r.Str("event_id"), 0)
		}
	}
}

func cmdNotifRead(cx *Cx, a Args) (any, error) {
	var rows []Row
	if a.Bool("all") {
		rows, _ = cx.c.Query("SELECT * FROM notifications WHERE user_id=? AND read_at IS NULL", cx.actor)
	} else {
		for _, id := range a.Ints("ids") {
			if r := cx.q1("SELECT * FROM notifications WHERE id=? AND user_id=? AND read_at IS NULL", id, cx.actor); r != nil {
				rows = append(rows, r)
			}
		}
	}
	cx.markRead(rows)
	cx.kickLater()
	return nil, nil
}

func (cx *Cx) kickLater() { cx.outbox = true }

// cmdNotifOpened is sent by the browser when a Task or Project panel opens: marks matching bell entries read and
// queues an ack by ref, at most once per person per item per hour.
func cmdNotifOpened(cx *Cx, a Args) (any, error) {
	kind, id := a.Str("kind"), a.Str("id")
	if kind != "task" && kind != "project" {
		return nil, bad("kind", "Unknown item")
	}
	rows, _ := cx.c.Query(`SELECT * FROM notifications WHERE user_id=? AND read_at IS NULL AND json_extract(ref,'$.kind')=? AND json_extract(ref,'$.id')=?`, cx.actor, kind, id)
	if len(rows) == 0 {
		return nil, nil
	}
	for _, r := range rows {
		cx.exec("UPDATE notifications SET read_at=? WHERE id=?", cx.now, r.Int("id"))
		cx.touchU("notifications", sk(r.Int("id")), cx.actor)
	}
	if cx.app.ctEnabled() {
		queueAck(cx.c, cx.actor, map[string]any{"kind": kind, "id": id}, "", "ref:"+kind+":"+id, 3600)
		cx.kickLater()
	}
	return nil, nil
}

func cmdNotifSettings(cx *Cx, a Args) (any, error) {
	in := a.Map("levels")
	out := map[string]string{}
	for _, t := range notifTypes {
		v, ok := in[t.Type]
		if !ok {
			continue
		}
		s, _ := v.(string)
		if s != "none" && levelRank(s) == 0 {
			return nil, bad("levels", "Unknown level")
		}
		if levelRank(s) > levelRank(t.Max) {
			s = t.Max
		}
		out[t.Type] = s
	}
	cx.exec("INSERT INTO prefs(user_id,key,value) VALUES(?,?,?) ON CONFLICT(user_id,key) DO UPDATE SET value=excluded.value", cx.actor, "notif_levels", toJSON(out))
	cx.touchU("prefs", "notif_levels", cx.actor)
	return nil, nil
}

// ---------- receipts and status ----------

// handleReceipt: POST /ct/receipt (standards 14.3).
func (a *App) handleReceipt(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost || a.cfg.SSOSecret == "" {
		w.WriteHeader(401)
		io.WriteString(w, `{"error":"no"}`)
		return
	}
	tok := readToken(r)
	p, err := verifyToken(a.cfg.SSOSecret, tok)
	now := time.Now()
	if err == nil {
		err = checkClaims(p, "receipt", a.cfg.SSOAudience, now, false)
	}
	if err == nil {
		if iss, _ := p["iss"].(string); iss != "captainstools" {
			err = errToken
		}
	}
	if err == nil {
		exp, _ := p["exp"].(float64)
		if !a.jti.use(tokenID(p, tok), int64(exp), now) {
			err = errToken
		}
	}
	if err != nil {
		w.WriteHeader(401)
		io.WriteString(w, `{"error":"no"}`)
		return
	}
	rc, _ := p["receipt"].(map[string]any)
	evID, _ := rc["event_id"].(string)
	by, _ := rc["by"].(map[string]any)
	byID := ""
	switch v := by["id"].(type) {
	case string:
		byID = v
	case float64:
		byID = strconv.FormatInt(int64(v), 10)
	}
	byName, _ := by["name"].(string)
	at, _ := rc["at"].(string)
	if evID == "" || byID == "" {
		w.WriteHeader(400)
		io.WriteString(w, `{"error":"bad receipt"}`)
		return
	}
	if st, _ := rc["state"].(string); st != "read" {
		io.WriteString(w, `{"ok":true,"status":"recorded"}`)
		return
	}
	if _, e := time.Parse(time.RFC3339, at); e != nil {
		at = nowUTC()
	}
	status := "recorded"
	a.db.Tx(func(c *Conn) error {
		known, _ := c.One("SELECT 1 AS x FROM notifications WHERE event_id=? LIMIT 1", evID)
		if known == nil {
			status = "unknown_event"
			return nil
		}
		old, _ := c.One("SELECT at FROM ct_reads WHERE event_id=? AND user_id=?", evID, byID)
		if old != nil {
			status = "duplicate"
			if at < old.Str("at") {
				c.Exec("UPDATE ct_reads SET at=?,name=? WHERE event_id=? AND user_id=?", at, byName, evID, byID)
			}
		} else {
			c.Exec("INSERT INTO ct_reads(event_id,user_id,name,at) VALUES(?,?,?,?)", evID, byID, byName, at)
		}
		rows, _ := c.Query("SELECT id FROM notifications WHERE event_id=? AND user_id=? AND read_at IS NULL", evID, byID)
		for _, n := range rows {
			c.Exec("UPDATE notifications SET read_at=? WHERE id=?", at, n.Int("id"))
			touch(c, "notifications", sk(n.Int("id")), byID)
		}
		// let the sender's Task show "Read by ..." : announce the Task
		if t, _ := c.One("SELECT task_id FROM notifications WHERE event_id=? LIMIT 1", evID); t != nil && t.Int("task_id") != 0 {
			touchID(c, "tasks", t.Int("task_id"))
		}
		return nil
	})
	a.hub.wake()
	json.NewEncoder(w).Encode(map[string]any{"ok": true, "status": status})
}

// statusCatchup asks Captain's Tools which recent unread events have been read (safety net, every 10 minutes).
func (a *App) statusCatchup() {
	if !a.ctEnabled() {
		return
	}
	var ids []string
	a.db.Do(func(c *Conn) error {
		rows, _ := c.Query("SELECT DISTINCT event_id FROM notifications WHERE read_at IS NULL AND event_id IS NOT NULL AND event_id<>'' AND priority<>'low' AND at>? LIMIT 100",
			time.Now().Add(-7*24*time.Hour).UTC().Format(time.RFC3339))
		for _, r := range rows {
			ids = append(ids, r.Str("event_id"))
		}
		return nil
	})
	if len(ids) == 0 {
		return
	}
	code, body, err := a.ctPost("/status", "status", "status", map[string]any{"events": ids})
	if err != nil || code != 200 {
		return
	}
	var res struct {
		Events []struct {
			ID      string `json:"id"`
			State   string `json:"state"`
			Readers []struct {
				ID string `json:"id"`
				At string `json:"at"`
			} `json:"readers"`
		} `json:"events"`
	}
	if json.Unmarshal(body, &res) != nil {
		return
	}
	a.db.Tx(func(c *Conn) error {
		for _, e := range res.Events {
			if e.State != "read" {
				continue
			}
			for _, rd := range e.Readers {
				c.Exec("INSERT OR IGNORE INTO ct_reads(event_id,user_id,name,at) VALUES(?,?,?,?)", e.ID, rd.ID, "", rd.At)
				rows, _ := c.Query("SELECT id FROM notifications WHERE event_id=? AND user_id=? AND read_at IS NULL", e.ID, rd.ID)
				for _, n := range rows {
					c.Exec("UPDATE notifications SET read_at=? WHERE id=?", rd.At, n.Int("id"))
					touch(c, "notifications", sk(n.Int("id")), rd.ID)
				}
			}
		}
		return nil
	})
	a.hub.wake()
}

// handleCTStatus: POST /ct/status is reserved for Captain's Tools health probes; it answers a minimal ok.
func (a *App) handleCTStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	io.WriteString(w, `{"ok":true}`)
}
