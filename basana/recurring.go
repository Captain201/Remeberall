package main

// Recurrence (TSK-14): on-done (default) and schedule modes, plus Task cloning shared with duplicate.

import (
	"encoding/json"
	"time"
)

type recSpec struct {
	Every    int    `json:"every"`
	Unit     string `json:"unit"` // day | week | month | year
	Weekdays []int  `json:"weekdays,omitempty"`
	Mode     string `json:"mode"` // on_done | schedule
	NextOn   string `json:"next_on,omitempty"`
}

func normaliseRecurrence(v any) (string, error) {
	m, ok := v.(map[string]any)
	if !ok {
		return "", bad("recurrence", "Choose how often this repeats")
	}
	a := Args(m)
	r := recSpec{Every: int(a.Int("every")), Unit: a.Str("unit"), Mode: a.Str("mode"), NextOn: a.Str("next_on")}
	if r.Every < 1 || r.Every > 365 {
		return "", bad("recurrence", "Repeat every 1 to 365")
	}
	if !inStrs([]string{"day", "week", "month", "year"}, r.Unit) {
		return "", bad("recurrence", "Repeat daily, weekly, monthly or yearly")
	}
	if r.Mode == "" {
		r.Mode = "on_done"
	}
	if r.Mode != "on_done" && r.Mode != "schedule" {
		return "", bad("recurrence", "Unknown repeat mode")
	}
	if r.Unit == "week" {
		for _, d := range a.Ints("weekdays") {
			if d < 0 || d > 6 {
				return "", bad("recurrence", "Weekdays are 0 (Sunday) to 6 (Saturday)")
			}
			r.Weekdays = append(r.Weekdays, int(d))
		}
	}
	if r.NextOn != "" && !validDate(r.NextOn) {
		return "", bad("recurrence", "Use a real date")
	}
	b, _ := json.Marshal(r)
	return string(b), nil
}

func parseRec(s string) *recSpec {
	if s == "" {
		return nil
	}
	var r recSpec
	if json.Unmarshal([]byte(s), &r) != nil || r.Every < 1 {
		return nil
	}
	return &r
}

func daysIn(y int, m time.Month) int { return time.Date(y, m+1, 0, 0, 0, 0, 0, time.UTC).Day() }

func nextOccurrence(r *recSpec, base string) string {
	t, err := time.Parse("2006-01-02", base)
	if err != nil {
		return base
	}
	switch r.Unit {
	case "day":
		return t.AddDate(0, 0, r.Every).Format("2006-01-02")
	case "week":
		if len(r.Weekdays) == 0 {
			return t.AddDate(0, 0, 7*r.Every).Format("2006-01-02")
		}
		has := func(w time.Weekday) bool {
			for _, d := range r.Weekdays {
				if time.Weekday(d) == w {
					return true
				}
			}
			return false
		}
		for d := t.AddDate(0, 0, 1); d.Weekday() != time.Sunday; d = d.AddDate(0, 0, 1) {
			if has(d.Weekday()) {
				return d.Format("2006-01-02")
			}
		}
		ws := t.AddDate(0, 0, -int(t.Weekday())+7*r.Every)
		for i := 0; i < 7; i++ {
			if d := ws.AddDate(0, 0, i); has(d.Weekday()) {
				return d.Format("2006-01-02")
			}
		}
		return t.AddDate(0, 0, 7*r.Every).Format("2006-01-02")
	case "month":
		y, m := t.Year(), int(t.Month())+r.Every
		y += (m - 1) / 12
		m = (m-1)%12 + 1
		day := t.Day()
		if day == daysIn(t.Year(), t.Month()) || day > daysIn(y, time.Month(m)) {
			day = daysIn(y, time.Month(m))
		}
		return time.Date(y, time.Month(m), day, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
	default: // year
		y := t.Year() + r.Every
		day := t.Day()
		if day > daysIn(y, t.Month()) {
			day = daysIn(y, t.Month())
		}
		return time.Date(y, t.Month(), day, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
	}
}

type cloneOpts struct {
	subtasks   bool
	keepStatus bool
	suffix     string
	placeAfter bool
	dueSet     string // overrides the shifted due date when non-empty
}

// cloneTree copies a Task (and optionally its Subtasks) with dates shifted by `shift` days. Placements are kept.
func (cx *Cx) cloneTree(src, parent int64, shift int, o cloneOpts) int64 {
	t := cx.q1("SELECT * FROM tasks WHERE id=?", src)
	st := t.Int("status_id")
	var completed any
	if o.keepStatus {
		completed = nullStr(t.Str("completed_at"))
	} else {
		st = cx.defaultStatus().Int("id")
	}
	sh := func(d string) any {
		if d == "" {
			return nil
		}
		return addDays(d, shift)
	}
	due := sh(t.Str("due_date"))
	if o.dueSet != "" {
		due = o.dueSet
	}
	var par any
	if parent != 0 {
		par = parent
	}
	var owner, asg, by, rec any
	if t.Str("owner_id") != "" {
		owner = t.Str("owner_id")
	}
	if t.Str("assignee_id") != "" {
		asg, by = t.Str("assignee_id"), cx.actor
	}
	if t.Str("recurrence") != "" {
		rec = t.Str("recurrence")
	}
	pos := t.Num("pos")
	if parent != 0 && parent == t.Int("parent_id") {
		pos = positionIn(func() []sib {
			rows, _ := cx.c.Query("SELECT id,pos FROM tasks WHERE parent_id=? AND deleted_at IS NULL ORDER BY pos", parent)
			return sibsFrom(rows, "id")
		}, func(i int64, p float64) { cx.exec("UPDATE tasks SET pos=? WHERE id=?", p, i); cx.touch("tasks", i) }, 0, src)
	}
	nid := cx.exec(`INSERT INTO tasks(title,description,status_id,assignee_id,assigned_by,owner_id,creator_id,start_date,due_date,is_milestone,parent_id,pos,recurrence,completed_at,created_at,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		t.Str("title")+o.suffix, t.Str("description"), st, asg, by, owner, cx.actor, sh(t.Str("start_date")), due, t.Int("is_milestone"), par, pos, rec, completed, cx.now, cx.now)
	cx.touch("tasks", nid)
	if parent == 0 || parent != t.Int("parent_id") && false {
		pls, _ := cx.c.Query("SELECT * FROM placements WHERE task_id=?", src)
		for _, p := range pls {
			var pp float64
			if o.placeAfter {
				pp = cx.placePos(p.Int("project_id"), p.Int("section_id"), 0, 0, src)
			} else {
				pp = cx.q1("SELECT COALESCE(MAX(pos),0)+1000 AS p FROM placements WHERE project_id=? AND section_id=?", p.Int("project_id"), p.Int("section_id")).Num("p")
			}
			cx.exec("INSERT INTO placements(task_id,project_id,section_id,pos) VALUES(?,?,?,?)", nid, p.Int("project_id"), p.Int("section_id"), pp)
			cx.touchS("placements", sk(nid)+":"+sk(p.Int("project_id")))
		}
	}
	cx.exec("INSERT INTO field_values(task_id,field_id,value) SELECT ?,field_id,value FROM field_values WHERE task_id=?", nid, src)
	cx.exec("INSERT INTO task_collaborators(task_id,user_id,added_by,added_at) SELECT ?,user_id,?,? FROM task_collaborators WHERE task_id=?", nid, cx.actor, cx.now, src)
	cx.exec("INSERT OR IGNORE INTO followers(task_id,user_id,auto) SELECT ?,user_id,1 FROM followers WHERE task_id=?", nid, src)
	cx.autoFollow(nid, cx.actor)
	if o.subtasks {
		kids, _ := cx.c.Query("SELECT id FROM tasks WHERE parent_id=? AND deleted_at IS NULL ORDER BY pos", src)
		for _, k := range kids {
			sub := o
			sub.suffix, sub.dueSet, sub.placeAfter = "", "", false
			cx.cloneTree(k.Int("id"), nid, shift, sub)
		}
	}
	return nid
}

// spawnRecurrence creates the next copy when an on-done repeating Task is completed.
func (cx *Cx) spawnRecurrence(id int64) {
	t := cx.q1("SELECT * FROM tasks WHERE id=? AND deleted_at IS NULL", id)
	if t == nil || t.Int("recurred_to") != 0 {
		return
	}
	r := parseRec(t.Str("recurrence"))
	if r == nil || r.Mode != "on_done" {
		return
	}
	base := t.Str("due_date")
	if base == "" {
		base = t.Str("start_date")
	}
	if base == "" {
		base = today(cx.app.cfg.Loc)
	}
	next := nextOccurrence(r, base)
	shift := daysBetween(base, next)
	o := cloneOpts{subtasks: true}
	if t.Str("due_date") == "" {
		o.dueSet = next
	}
	nid := cx.cloneTree(id, t.Int("parent_id"), shift, o)
	cx.exec("UPDATE tasks SET recurred_to=? WHERE id=?", nid, id)
	cx.touch("tasks", id)
	cx.announceRecurred(nid)
}

func (cx *Cx) announceRecurred(nid int64) {
	n := cx.q1("SELECT * FROM tasks WHERE id=?", nid)
	project := cx.anyProject(nid)
	cx.activity(nid, project, "task.created", map[string]any{"title": n.Str("title"), "recurred": true})
	cx.emit(Event{Type: "task.created", TaskID: nid, ProjectID: project})
	pls, _ := cx.c.Query("SELECT * FROM placements WHERE task_id=?", nid)
	for _, p := range pls {
		cx.emit(Event{Type: "task.added_to_project", TaskID: nid, ProjectID: p.Int("project_id"), Data: map[string]any{"section_id": p.Int("section_id")}})
	}
	if as := n.Str("assignee_id"); as != "" && as != cx.actor {
		cx.notify(Note{Kind: "task.recurred", To: []string{as}, TaskID: nid, ProjectID: project, Title: n.Str("title") + " is back (repeating task)",
			Link: "/?task=" + sk(nid), RefKind: "task", RefID: sk(nid), RefLabel: n.Str("title"), Private: !cx.noteDetails(nid)})
	}
}

// runScheduledRecurrence creates copies for schedule-mode repeating Tasks whose next date has arrived.
// Called once per scheduler tick inside a system transaction. It is idempotent: next_on moves forward in the same transaction.
func (cx *Cx) runScheduledRecurrence() int {
	todayS := today(cx.app.cfg.Loc)
	rows, _ := cx.c.Query("SELECT * FROM tasks WHERE recurrence IS NOT NULL AND deleted_at IS NULL AND parent_id IS NULL AND recurrence LIKE '%\"schedule\"%'")
	n := 0
	for _, t := range rows {
		r := parseRec(t.Str("recurrence"))
		if r == nil || r.Mode != "schedule" {
			continue
		}
		if r.NextOn == "" {
			base := t.Str("due_date")
			if base == "" {
				base = todayS
			}
			r.NextOn = nextOccurrence(r, base)
			b, _ := json.Marshal(r)
			cx.exec("UPDATE tasks SET recurrence=? WHERE id=?", string(b), t.Int("id"))
			cx.touch("tasks", t.Int("id"))
		}
		guard := 0
		for r.NextOn != "" && r.NextOn <= todayS && guard < 50 {
			guard++
			base := t.Str("due_date")
			if base == "" {
				base = r.NextOn
			}
			shift := daysBetween(base, r.NextOn)
			nid := cx.cloneTree(t.Int("id"), 0, shift, cloneOpts{subtasks: true, dueSet: r.NextOn})
			// the copy keeps repeating from the schedule; the original keeps its own dates
			cx.exec("UPDATE tasks SET recurrence=NULL WHERE id=?", nid)
			cx.touch("tasks", nid)
			cx.announceRecurred(nid)
			n++
			r.NextOn = nextOccurrence(r, r.NextOn)
		}
		b, _ := json.Marshal(r)
		cx.exec("UPDATE tasks SET recurrence=? WHERE id=?", string(b), t.Int("id"))
		cx.touch("tasks", t.Int("id"))
	}
	return n
}
