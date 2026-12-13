package main

// Task, dependency, follower, collaborator and comment commands (docs/05 sections 3.3 and 3.4).

import (
	"encoding/json"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

func init() {
	reg("task.create", cmdTaskCreate)
	reg("task.update", cmdTaskUpdate)
	reg("task.set_status", cmdTaskSetStatus)
	reg("task.assign", cmdTaskAssign)
	reg("task.set_field", cmdTaskSetField)
	reg("task.move", cmdTaskMove)
	reg("task.reparent", cmdTaskReparent)
	reg("task.place", cmdTaskPlace)
	reg("task.unplace", cmdTaskUnplace)
	reg("task.duplicate", cmdTaskDuplicate)
	reg("task.delete", cmdTaskDelete)
	reg("task.restore", cmdTaskRestore)
	reg("task.add_dep", func(cx *Cx, a Args) (any, error) { return cmdDep(cx, a, true) })
	reg("task.remove_dep", func(cx *Cx, a Args) (any, error) { return cmdDep(cx, a, false) })
	reg("task.follow", func(cx *Cx, a Args) (any, error) { return cmdFollow(cx, a, true) })
	reg("task.unfollow", func(cx *Cx, a Args) (any, error) { return cmdFollow(cx, a, false) })
	reg("task.add_collab", func(cx *Cx, a Args) (any, error) { return cmdCollab(cx, a, true) })
	reg("task.remove_collab", func(cx *Cx, a Args) (any, error) { return cmdCollab(cx, a, false) })
	reg("task.bulk", cmdTaskBulk)
	reg("comment.add", cmdCommentAdd)
	reg("comment.edit", cmdCommentEdit)
	reg("comment.delete", cmdCommentDelete)
}

func sk(id int64) string { return strconv.FormatInt(id, 10) }

// ---------- small helpers ----------

func (cx *Cx) bump(id int64) {
	cx.exec("UPDATE tasks SET updated_at=? WHERE id=?", cx.now, id)
	cx.touch("tasks", id)
}

func (cx *Cx) autoFollow(taskID int64, uid string) {
	if uid == "" || strings.HasPrefix(uid, "automation:") {
		return
	}
	cx.exec("INSERT OR IGNORE INTO followers(task_id,user_id,auto) VALUES(?,?,1)", taskID, uid)
}

func (cx *Cx) defaultStatus() Row { return cx.q1("SELECT * FROM statuses WHERE is_default=1") }

func (cx *Cx) statusRow(id int64) (Row, error) {
	s := cx.q1("SELECT * FROM statuses WHERE id=?", id)
	if s == nil || s.Int("retired") == 1 {
		return nil, bad("status_id", "That status isn't available")
	}
	return s, nil
}

func (cx *Cx) depthOf(id int64) int { return len(cx.chainOf(id)) }

func (cx *Cx) height(id int64) int {
	rows, _ := cx.c.Query("SELECT id FROM tasks WHERE parent_id=? AND deleted_at IS NULL", id)
	h := 0
	for _, r := range rows {
		if x := cx.height(r.Int("id")); x > h {
			h = x
		}
	}
	return h + 1
}

func (cx *Cx) taskTitle(id int64) string {
	if r := cx.q1("SELECT title FROM tasks WHERE id=?", id); r != nil {
		return r.Str("title")
	}
	return ""
}

func (cx *Cx) anyProject(id int64) int64 {
	if ps := cx.taskProjects(id); len(ps) > 0 {
		return ps[0]
	}
	return 0
}

func validDateOrEmpty(field, s string) error {
	if s != "" && !validDate(s) {
		return bad(field, "Use a real date")
	}
	return nil
}

func (cx *Cx) checkDates(start, due string) error {
	if start != "" && due != "" && start > due {
		return bad("due_date", "The due date can't be before the start date")
	}
	return nil
}

func (cx *Cx) assigneeCheck(taskID int64, uid string) error {
	if err := cx.editorUser(uid, "user_id"); err != nil {
		return err
	}
	if !cx.canSeeTaskAs(taskID, uid) {
		return &CmdErr{400, "invalid", cx.userName(uid) + " can't see this task yet. Add them as a Collaborator first, or add them to the project.", map[string]any{"field": "user_id", "user_id": uid, "cannot_see": true}}
	}
	return nil
}

// ---------- create ----------

func cmdTaskCreate(cx *Cx, a Args) (any, error) {
	title := a.Str("title")
	if err := cx.requireLen("title", title, 1, 200); err != nil {
		return nil, err
	}
	desc := a.Raw("description")
	if len([]rune(desc)) > 20000 {
		return nil, bad("description", "That description is too long")
	}
	start, due := a.Str("start_date"), a.Str("due_date")
	if err := validDateOrEmpty("start_date", start); err != nil {
		return nil, err
	}
	if err := validDateOrEmpty("due_date", due); err != nil {
		return nil, err
	}
	if err := cx.checkDates(start, due); err != nil {
		return nil, err
	}
	var st Row
	var err error
	if sid := a.Int("status_id"); sid != 0 {
		if st, err = cx.statusRow(sid); err != nil {
			return nil, err
		}
	} else {
		st = cx.defaultStatus()
	}
	assignee := a.Str("assignee_id")
	parent, pid := a.Int("parent_id"), a.Int("project_id")
	var par, owner, assigned any
	var sec int64
	var pos float64
	switch {
	case parent != 0:
		p, err := cx.taskFor(parent, true)
		if err != nil {
			return nil, err
		}
		if cx.depthOf(parent)+1 > maxSubtaskDepth {
			return nil, limitErr("Subtasks can only go " + strconv.Itoa(maxSubtaskDepth) + " levels deep")
		}
		par = p.Int("id")
		pos = positionIn(func() []sib {
			rows, _ := cx.c.Query("SELECT id,pos FROM tasks WHERE parent_id=? AND deleted_at IS NULL ORDER BY pos", parent)
			return sibsFrom(rows, "id")
		}, func(id int64, p float64) { cx.exec("UPDATE tasks SET pos=? WHERE id=?", p, id); cx.touch("tasks", id) }, a.Int("before"), a.Int("after"))
	case pid != 0:
		if _, err := cx.workProject(pid); err != nil {
			return nil, err
		}
		sec = a.Int("section_id")
		if sec == 0 {
			if s := cx.q1("SELECT id FROM sections WHERE project_id=? ORDER BY pos LIMIT 1", pid); s != nil {
				sec = s.Int("id")
			}
		} else if cx.q1("SELECT 1 AS x FROM sections WHERE id=? AND project_id=?", sec, pid) == nil {
			return nil, bad("section_id", "That section isn't in this project")
		}
		if sec == 0 {
			return nil, conflict("This project has no sections")
		}
		pos = positionIn(func() []sib {
			rows, _ := cx.c.Query("SELECT task_id AS id,pos FROM placements WHERE project_id=? AND section_id=? ORDER BY pos", pid, sec)
			return sibsFrom(rows, "id")
		}, func(id int64, p float64) {
			cx.exec("UPDATE placements SET pos=? WHERE task_id=? AND project_id=?", p, id, pid)
			cx.touchS("placements", sk(id)+":"+sk(pid))
		}, a.Int("before"), a.Int("after"))
	default:
		o := assignee
		if o == "" {
			o = cx.actor
		}
		if strings.HasPrefix(o, "automation:") {
			return nil, bad("project_id", "Choose a project for this task")
		}
		owner = o
		pos = float64(cx.q1("SELECT COALESCE(MAX(pos),0)+1000 AS p FROM tasks WHERE owner_id=?", o).Num("p"))
	}
	if assignee != "" {
		if err := cx.editorUser(assignee, "assignee_id"); err != nil {
			return nil, err
		}
		assigned = cx.actor
	}
	var asg any
	if assignee != "" {
		asg = assignee
	}
	var completed any
	if st.Str("type") == "done" {
		completed = cx.now
	}
	id := cx.exec(`INSERT INTO tasks(title,description,status_id,assignee_id,assigned_by,owner_id,creator_id,start_date,due_date,parent_id,pos,completed_at,created_at,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, title, desc, st.Int("id"), asg, assigned, owner, cx.actor, nullStr(start), nullStr(due), par, pos, completed, cx.now, cx.now)
	// A personal task follows its assignee. If someone makes one for somebody else, keep the creator on it as a
	// Collaborator so it doesn't become a task they made and can never open again.
	keptAccess := false
	if o, ok := owner.(string); ok && o != "" && o != cx.actor && !strings.HasPrefix(cx.actor, "automation:") && !cx.sys {
		cx.exec("INSERT OR IGNORE INTO task_collaborators(task_id,user_id,added_by,added_at) VALUES(?,?,?,?)", id, cx.actor, cx.actor, cx.now)
		keptAccess = true
	}
	if pid != 0 {
		cx.exec("INSERT INTO placements(task_id,project_id,section_id,pos) VALUES(?,?,?,?)", id, pid, sec, pos)
		cx.touchS("placements", sk(id)+":"+sk(pid))
	}
	if assignee != "" && parent == 0 && pid != 0 && !cx.canSeeTaskAs(id, assignee) {
		return nil, bad("assignee_id", cx.userName(assignee)+" can't see that project")
	}
	cx.touch("tasks", id)
	cx.autoFollow(id, cx.actor)
	cx.autoFollow(id, assignee)
	cx.activity(id, pid, "task.created", map[string]any{"title": title})
	project := pid
	if parent != 0 {
		project = cx.anyProject(parent)
	}
	cx.emit(Event{Type: "task.created", TaskID: id, ProjectID: project, Data: map[string]any{"section_id": sec}})
	if pid != 0 {
		cx.emit(Event{Type: "task.added_to_project", TaskID: id, ProjectID: pid, Data: map[string]any{"section_id": sec}})
	}
	if assignee != "" {
		cx.noteAssigned(id, assignee)
		cx.emit(Event{Type: "task.assigned", TaskID: id, ProjectID: project, Data: map[string]any{"user": assignee}})
	}
	return map[string]any{"id": id, "kept_access": keptAccess}, nil
}

func (cx *Cx) noteAssigned(taskID int64, uid string) {
	if uid == cx.actor {
		return
	}
	cx.notify(Note{Kind: "task.assigned", To: []string{uid}, TaskID: taskID, ProjectID: cx.anyProject(taskID),
		Title: cx.userName(cx.actor) + " assigned you " + cx.taskTitle(taskID), Link: "/?task=" + sk(taskID),
		RefKind: "task", RefID: sk(taskID), RefLabel: cx.taskTitle(taskID), Private: !cx.noteDetails(taskID)})
}

// ---------- update ----------

func cmdTaskUpdate(cx *Cx, a Args) (any, error) {
	id := a.Int("id")
	t, err := cx.taskFor(id, true)
	if err != nil {
		return nil, err
	}
	patch := a.Map("patch")
	start, due := t.Str("start_date"), t.Str("due_date")
	changed := []string{}
	dueChanged := false
	for k, v := range patch {
		switch k {
		case "title":
			s := strings.TrimSpace(toStr(v))
			if err := cx.requireLen("title", s, 1, 200); err != nil {
				return nil, err
			}
			cx.exec("UPDATE tasks SET title=? WHERE id=?", s, id)
		case "description":
			s := toStr(v)
			if len([]rune(s)) > 20000 {
				return nil, bad("description", "That description is too long")
			}
			cx.exec("UPDATE tasks SET description=? WHERE id=?", s, id)
		case "start_date":
			start = toStr(v)
			if err := validDateOrEmpty("start_date", start); err != nil {
				return nil, err
			}
		case "due_date":
			due = toStr(v)
			if err := validDateOrEmpty("due_date", due); err != nil {
				return nil, err
			}
			dueChanged = due != t.Str("due_date")
		case "is_milestone":
			b, _ := v.(bool)
			cx.exec("UPDATE tasks SET is_milestone=? WHERE id=?", btoi(b), id)
		case "recurrence":
			if v == nil {
				cx.exec("UPDATE tasks SET recurrence=NULL WHERE id=?", id)
				break
			}
			rec, err := normaliseRecurrence(v)
			if err != nil {
				return nil, err
			}
			cx.exec("UPDATE tasks SET recurrence=? WHERE id=?", rec, id)
		default:
			return nil, bad(k, "Unknown field")
		}
		changed = append(changed, k)
	}
	if err := cx.checkDates(start, due); err != nil {
		return nil, err
	}
	cx.exec("UPDATE tasks SET start_date=?,due_date=? WHERE id=?", nullStr(start), nullStr(due), id)
	cx.bump(id)
	sort.Strings(changed)
	cx.activity(id, cx.anyProject(id), "task.updated", map[string]any{"fields": changed})
	if dueChanged {
		cx.emit(Event{Type: "task.due_changed", TaskID: id, ProjectID: cx.anyProject(id), Data: map[string]any{"from": t.Str("due_date"), "to": due}})
		cx.notifyFollowers(id, "task.due_changed", cx.userName(cx.actor)+" changed the due date on "+cx.taskTitle(id))
	}
	return nil, nil
}

// notifyFollowers tells every Follower of a Task except the actor.
func (cx *Cx) notifyFollowers(id int64, kind, title string) {
	rows, _ := cx.c.Query("SELECT user_id FROM followers WHERE task_id=?", id)
	to := []string{}
	for _, r := range rows {
		if u := r.Str("user_id"); u != cx.actor {
			to = append(to, u)
		}
	}
	if len(to) == 0 {
		return
	}
	cx.notify(Note{Kind: kind, To: to, TaskID: id, ProjectID: cx.anyProject(id), Title: title, Link: "/?task=" + sk(id),
		RefKind: "task", RefID: sk(id), RefLabel: cx.taskTitle(id), Private: !cx.noteDetails(id)})
}

// ---------- status ----------

func cmdTaskSetStatus(cx *Cx, a Args) (any, error) {
	t, err := cx.taskFor(a.Int("id"), true)
	if err != nil {
		return nil, err
	}
	return nil, cx.setStatus(t, a.Int("status_id"), a.Bool("complete_subtasks"))
}

func (cx *Cx) openBlockers(id int64) []map[string]any {
	rows, _ := cx.c.Query(`SELECT t.id,t.title,s.name AS status FROM deps d JOIN tasks t ON t.id=d.blocker_id JOIN statuses s ON s.id=t.status_id
		WHERE d.dependent_id=? AND t.deleted_at IS NULL AND s.type<>'done'`, id)
	out := []map[string]any{}
	for _, r := range rows {
		out = append(out, map[string]any{"id": r.Int("id"), "title": r.Str("title"), "status": r.Str("status")})
	}
	return out
}

func (cx *Cx) setStatus(t Row, statusID int64, completeSubs bool) error {
	id := t.Int("id")
	st, err := cx.statusRow(statusID)
	if err != nil {
		return err
	}
	old := cx.q1("SELECT * FROM statuses WHERE id=?", t.Int("status_id"))
	wasDone := old != nil && old.Str("type") == "done"
	isDone := st.Str("type") == "done"
	if t.Int("status_id") == statusID && !completeSubs {
		return nil
	}
	if isDone && !wasDone {
		if bl := cx.openBlockers(id); len(bl) > 0 {
			return &CmdErr{409, "blocked", "This task is blocked by " + strconv.Itoa(len(bl)) + " open task(s)", map[string]any{"blockers": bl}}
		}
	}
	var completed any
	if isDone {
		completed = t.Str("completed_at")
		if wasDone && t.Str("completed_at") != "" {
			completed = t.Str("completed_at")
		} else {
			completed = cx.now
		}
	}
	cx.exec("UPDATE tasks SET status_id=?,completed_at=? WHERE id=?", statusID, completed, id)
	cx.bump(id)
	project := cx.anyProject(id)
	if t.Int("status_id") != statusID {
		cx.activity(id, project, "task.status", map[string]any{"from": old.Str("name"), "to": st.Str("name")})
		cx.emit(Event{Type: "task.status_changed", TaskID: id, ProjectID: project, Data: map[string]any{
			"from": t.Int("status_id"), "to": statusID, "to_type": st.Str("type")}})
	}
	if isDone && !wasDone {
		cx.emit(Event{Type: "task.completed", TaskID: id, ProjectID: project})
		if t.Int("is_milestone") == 1 {
			cx.emit(Event{Type: "task.milestone_reached", TaskID: id, ProjectID: project})
		}
		cx.notifyFollowers(id, "task.completed_by_other", cx.userName(cx.actor)+" completed "+t.Str("title"))
		cx.afterDone(t)
	}
	if !isDone && wasDone {
		cx.emit(Event{Type: "task.reopened", TaskID: id, ProjectID: project})
	}
	if completeSubs && isDone {
		rows, _ := cx.c.Query("SELECT * FROM tasks WHERE parent_id=? AND deleted_at IS NULL", id)
		for _, r := range rows {
			if s := cx.q1("SELECT type FROM statuses WHERE id=?", r.Int("status_id")); s != nil && s.Str("type") != "done" {
				if err := cx.setStatus(r, statusID, true); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// afterDone handles the consequences of a Task becoming done: recurrence and unblocking dependents.
func (cx *Cx) afterDone(t Row) {
	cx.spawnRecurrence(t.Int("id"))
	rows, _ := cx.c.Query("SELECT dependent_id FROM deps WHERE blocker_id=?", t.Int("id"))
	for _, r := range rows {
		d := r.Int("dependent_id")
		if len(cx.openBlockers(d)) == 0 {
			cx.touch("tasks", d)
			cx.emit(Event{Type: "task.unblocked", TaskID: d, ProjectID: cx.anyProject(d)})
			if dt := cx.q1("SELECT assignee_id FROM tasks WHERE id=? AND deleted_at IS NULL", d); dt != nil && dt.Str("assignee_id") != "" && dt.Str("assignee_id") != cx.actor {
				cx.notify(Note{Kind: "task.unblocked", To: []string{dt.Str("assignee_id")}, TaskID: d, ProjectID: cx.anyProject(d),
					Title: cx.taskTitle(d) + " is no longer blocked", Link: "/?task=" + sk(d), RefKind: "task", RefID: sk(d), RefLabel: cx.taskTitle(d), Private: !cx.noteDetails(d)})
			}
		}
	}
}

// ---------- assign ----------

func cmdTaskAssign(cx *Cx, a Args) (any, error) {
	id := a.Int("id")
	t, err := cx.taskFor(id, true)
	if err != nil {
		return nil, err
	}
	return nil, cx.assign(t, a.Str("user_id"))
}

func (cx *Cx) assign(t Row, uid string) error {
	id := t.Int("id")
	if t.Str("assignee_id") == uid {
		return nil
	}
	project := cx.anyProject(id)
	if uid == "" {
		cx.exec("UPDATE tasks SET assignee_id=NULL,assigned_by=NULL WHERE id=?", id)
		cx.bump(id)
		cx.activity(id, project, "task.assigned", map[string]any{"to": ""})
		cx.emit(Event{Type: "task.assigned", TaskID: id, ProjectID: project, Data: map[string]any{"unassigned": true, "from": t.Str("assignee_id")}})
		return nil
	}
	if err := cx.editorUser(uid, "user_id"); err != nil {
		return err
	}
	personal := t.Str("owner_id") != "" && t.Int("parent_id") == 0
	if personal {
		// a personal Task follows its Assignee: keep the previous Owner as a Collaborator so it doesn't vanish on them
		if old := t.Str("owner_id"); old != uid {
			cx.exec("INSERT OR IGNORE INTO task_collaborators(task_id,user_id,added_by,added_at) VALUES(?,?,?,?)", id, old, cx.actor, cx.now)
		}
		cx.exec("DELETE FROM task_collaborators WHERE task_id=? AND user_id=?", id, uid)
		cx.exec("UPDATE tasks SET owner_id=? WHERE id=?", uid, id)
		cx.pruneFollowers(id)
		fanTask(cx.c, id)
	} else if err := cx.assigneeCheck(id, uid); err != nil {
		return err
	}
	cx.exec("UPDATE tasks SET assignee_id=?,assigned_by=? WHERE id=?", uid, cx.actor, id)
	cx.autoFollow(id, uid)
	cx.bump(id)
	cx.activity(id, project, "task.assigned", map[string]any{"to": uid})
	cx.emit(Event{Type: "task.assigned", TaskID: id, ProjectID: project, Data: map[string]any{"user": uid, "from": t.Str("assignee_id")}})
	cx.noteAssigned(id, uid)
	return nil
}

// ---------- custom fields ----------

func cmdTaskSetField(cx *Cx, a Args) (any, error) {
	id := a.Int("id")
	if _, err := cx.taskFor(id, true); err != nil {
		return nil, err
	}
	return nil, cx.setField(id, a.Int("field_id"), a["value"])
}

func (cx *Cx) setField(id, fid int64, v any) error {
	f := cx.q1("SELECT * FROM fields WHERE id=?", fid)
	if f == nil || f.Int("retired") == 1 {
		return bad("field_id", "That field isn't available")
	}
	project := cx.anyProject(id)
	if v == nil || v == "" {
		cx.exec("DELETE FROM field_values WHERE task_id=? AND field_id=?", id, fid)
		cx.bump(id)
		cx.emit(Event{Type: "task.field_changed", TaskID: id, ProjectID: project, Data: map[string]any{"field": fid, "to": nil}})
		return nil
	}
	var opts []struct {
		ID string `json:"id"`
	}
	json.Unmarshal([]byte(f.Str("options")), &opts)
	has := func(s string) bool {
		for _, o := range opts {
			if o.ID == s {
				return true
			}
		}
		return false
	}
	var store any
	switch f.Str("type") {
	case "text":
		s := toStr(v)
		if len([]rune(s)) > 2000 {
			return bad("value", "Keep it under 2,000 characters")
		}
		store = s
	case "number":
		n, ok := v.(float64)
		if !ok {
			return bad("value", "Enter a number")
		}
		store = n
	case "date":
		s := toStr(v)
		if !validDate(s) {
			return bad("value", "Use a real date")
		}
		store = s
	case "dropdown":
		s := toStr(v)
		if !has(s) {
			return bad("value", "Choose one of the options")
		}
		store = s
	case "multi":
		l, _ := v.([]any)
		out := []string{}
		for _, x := range l {
			s := toStr(x)
			if !has(s) {
				return bad("value", "Choose from the options")
			}
			out = append(out, s)
		}
		store = out
	case "person":
		s := toStr(v)
		if err := cx.editorUser(s, "value"); err != nil {
			return err
		}
		store = s
	}
	b, _ := json.Marshal(store)
	cx.exec("INSERT INTO field_values(task_id,field_id,value) VALUES(?,?,?) ON CONFLICT(task_id,field_id) DO UPDATE SET value=excluded.value", id, fid, string(b))
	cx.bump(id)
	cx.activity(id, project, "task.field", map[string]any{"field": f.Str("name")})
	cx.emit(Event{Type: "task.field_changed", TaskID: id, ProjectID: project, Data: map[string]any{"field": fid, "to": store}})
	return nil
}

// ---------- placement ----------

func (cx *Cx) placementFor(id, pid int64) Row {
	return cx.q1("SELECT * FROM placements WHERE task_id=? AND project_id=?", id, pid)
}

func (cx *Cx) placePos(pid, sec, self int64, before, after int64) float64 {
	return positionIn(func() []sib {
		rows, _ := cx.c.Query("SELECT task_id AS id,pos FROM placements WHERE project_id=? AND section_id=? AND task_id<>? ORDER BY pos", pid, sec, self)
		return sibsFrom(rows, "id")
	}, func(i int64, p float64) {
		cx.exec("UPDATE placements SET pos=? WHERE task_id=? AND project_id=?", p, i, pid)
		cx.touchS("placements", sk(i)+":"+sk(pid))
	}, before, after)
}

func cmdTaskMove(cx *Cx, a Args) (any, error) {
	id, pid, sec := a.Int("id"), a.Int("project_id"), a.Int("section_id")
	if _, err := cx.taskFor(id, true); err != nil {
		return nil, err
	}
	if _, err := cx.workProject(pid); err != nil {
		return nil, err
	}
	pl := cx.placementFor(id, pid)
	if pl == nil {
		return nil, bad("project_id", "This task isn't in that project")
	}
	if sec == 0 {
		sec = pl.Int("section_id")
	}
	if cx.q1("SELECT 1 AS x FROM sections WHERE id=? AND project_id=?", sec, pid) == nil {
		return nil, bad("section_id", "That section isn't in this project")
	}
	pos := cx.placePos(pid, sec, id, a.Int("before"), a.Int("after"))
	cx.exec("UPDATE placements SET section_id=?,pos=? WHERE task_id=? AND project_id=?", sec, pos, id, pid)
	cx.touchS("placements", sk(id)+":"+sk(pid))
	if pl.Int("section_id") != sec {
		cx.activity(id, pid, "task.moved", map[string]any{"section": cx.q1("SELECT name FROM sections WHERE id=?", sec).Str("name")})
		cx.emit(Event{Type: "task.moved_to_section", TaskID: id, ProjectID: pid, Data: map[string]any{"section_id": sec, "from": pl.Int("section_id")}})
	}
	return nil, nil
}

func cmdTaskPlace(cx *Cx, a Args) (any, error) {
	id, pid := a.Int("id"), a.Int("project_id")
	t, err := cx.taskFor(id, true)
	if err != nil {
		return nil, err
	}
	if t.Int("parent_id") != 0 {
		return nil, conflict("Subtasks can't be placed in a project on their own")
	}
	if _, err := cx.workProject(pid); err != nil {
		return nil, err
	}
	return nil, cx.place(id, pid, a.Int("section_id"))
}

func (cx *Cx) place(id, pid, sec int64) error {
	if cx.placementFor(id, pid) != nil {
		return nil
	}
	if sec == 0 {
		if s := cx.q1("SELECT id FROM sections WHERE project_id=? ORDER BY pos LIMIT 1", pid); s != nil {
			sec = s.Int("id")
		}
	} else if cx.q1("SELECT 1 AS x FROM sections WHERE id=? AND project_id=?", sec, pid) == nil {
		return bad("section_id", "That section isn't in this project")
	}
	if sec == 0 {
		return conflict("That project has no sections")
	}
	pos := cx.q1("SELECT COALESCE(MAX(pos),0)+1000 AS p FROM placements WHERE project_id=? AND section_id=?", pid, sec).Num("p")
	cx.exec("INSERT INTO placements(task_id,project_id,section_id,pos) VALUES(?,?,?,?)", id, pid, sec, pos)
	cx.exec("UPDATE tasks SET owner_id=NULL WHERE id=?", id)
	fanTask(cx.c, id)
	cx.activity(id, pid, "task.placed", nil)
	cx.emit(Event{Type: "task.added_to_project", TaskID: id, ProjectID: pid, Data: map[string]any{"section_id": sec}})
	return nil
}

func cmdTaskUnplace(cx *Cx, a Args) (any, error) {
	id, pid := a.Int("id"), a.Int("project_id")
	t, err := cx.taskFor(id, true)
	if err != nil {
		return nil, err
	}
	if _, err := cx.workProject(pid); err != nil {
		return nil, err
	}
	return nil, cx.unplace(t, pid)
}

func (cx *Cx) unplace(t Row, pid int64) error {
	id := t.Int("id")
	if cx.placementFor(id, pid) == nil {
		return nil
	}
	cx.exec("DELETE FROM placements WHERE task_id=? AND project_id=?", id, pid)
	if cx.q1("SELECT 1 AS x FROM placements WHERE task_id=?", id) == nil && t.Int("parent_id") == 0 {
		o := t.Str("assignee_id")
		if o == "" {
			o = cx.actor
		}
		if strings.HasPrefix(o, "automation:") {
			o = t.Str("creator_id")
		}
		cx.exec("UPDATE tasks SET owner_id=? WHERE id=?", o, id)
	}
	cx.pruneFollowers(id) // anyone who could only see it through that project stops following it
	cx.exec("UPDATE tasks SET updated_at=? WHERE id=?", cx.now, id)
	fanTask(cx.c, id)
	cx.touchS("placements", sk(id)+":"+sk(pid))
	cx.activity(id, pid, "task.unplaced", nil)
	return nil
}

func cmdTaskReparent(cx *Cx, a Args) (any, error) {
	id := a.Int("id")
	t, err := cx.taskFor(id, true)
	if err != nil {
		return nil, err
	}
	np := a.Int("parent_id")
	if np == t.Int("parent_id") && np != 0 {
		// plain reorder among siblings
		pos := positionIn(func() []sib {
			rows, _ := cx.c.Query("SELECT id,pos FROM tasks WHERE parent_id=? AND id<>? AND deleted_at IS NULL ORDER BY pos", np, id)
			return sibsFrom(rows, "id")
		}, func(i int64, p float64) { cx.exec("UPDATE tasks SET pos=? WHERE id=?", p, i); cx.touch("tasks", i) }, a.Int("before"), a.Int("after"))
		cx.exec("UPDATE tasks SET pos=? WHERE id=?", pos, id)
		cx.touch("tasks", id)
		return nil, nil
	}
	oldProjects := cx.taskProjects(id)
	if np != 0 {
		if _, err := cx.taskFor(np, true); err != nil {
			return nil, err
		}
		for _, n := range cx.chainOf(np) {
			if n == id {
				return nil, &CmdErr{409, "cycle", "A task can't become a subtask of itself or its own subtasks", nil}
			}
		}
		if cx.depthOf(np)+cx.height(id) > maxSubtaskDepth {
			return nil, limitErr("Subtasks can only go " + strconv.Itoa(maxSubtaskDepth) + " levels deep")
		}
		pos := positionIn(func() []sib {
			rows, _ := cx.c.Query("SELECT id,pos FROM tasks WHERE parent_id=? AND deleted_at IS NULL ORDER BY pos", np)
			return sibsFrom(rows, "id")
		}, func(i int64, p float64) { cx.exec("UPDATE tasks SET pos=? WHERE id=?", p, i); cx.touch("tasks", i) }, a.Int("before"), a.Int("after"))
		cx.exec("UPDATE tasks SET parent_id=?,pos=?,owner_id=NULL WHERE id=?", np, pos, id)
		cx.exec("DELETE FROM placements WHERE task_id=?", id)
	} else {
		// becomes top-level: stay in the Projects its parent chain lives in
		placed := false
		for _, p := range cx.taskProjects(t.Int("parent_id")) {
			if cx.isMember(p, cx.actor) || cx.sys || cx.q1("SELECT 1 AS x FROM projects WHERE id=? AND visibility='team'", p) != nil {
				var sec int64
				if pl := cx.placementFor(t.Int("parent_id"), p); pl != nil {
					sec = pl.Int("section_id")
				} else if s := cx.q1("SELECT id FROM sections WHERE project_id=? ORDER BY pos LIMIT 1", p); s != nil {
					sec = s.Int("id")
				}
				if sec != 0 {
					pos := cx.q1("SELECT COALESCE(MAX(pos),0)+1000 AS p FROM placements WHERE project_id=? AND section_id=?", p, sec).Num("p")
					cx.exec("INSERT OR IGNORE INTO placements(task_id,project_id,section_id,pos) VALUES(?,?,?,?)", id, p, sec, pos)
					placed = true
				}
			}
		}
		o := any(nil)
		if !placed {
			ow := t.Str("assignee_id")
			if ow == "" {
				ow = cx.actor
			}
			o = ow
		}
		cx.exec("UPDATE tasks SET parent_id=NULL,owner_id=? WHERE id=?", o, id)
	}
	_ = oldProjects
	cx.bump(id)
	fanTask(cx.c, id)
	cx.activity(id, cx.anyProject(id), "task.reparented", nil)
	return nil, nil
}

// ---------- duplicate, delete, restore ----------

func cmdTaskDuplicate(cx *Cx, a Args) (any, error) {
	t, err := cx.taskFor(a.Int("id"), true)
	if err != nil {
		return nil, err
	}
	nid := cx.cloneTree(t.Int("id"), t.Int("parent_id"), 0, cloneOpts{subtasks: a.Bool("with_subtasks"), keepStatus: true, suffix: " (copy)", placeAfter: true})
	cx.activity(nid, cx.anyProject(nid), "task.created", map[string]any{"title": cx.taskTitle(nid), "copy_of": t.Int("id")})
	cx.emit(Event{Type: "task.created", TaskID: nid, ProjectID: cx.anyProject(nid)})
	return map[string]any{"id": nid}, nil
}

func cmdTaskDelete(cx *Cx, a Args) (any, error) {
	id := a.Int("id")
	t, err := cx.taskFor(id, true)
	if err != nil {
		return nil, err
	}
	return nil, cx.deleteTask(t)
}

func (cx *Cx) deleteTask(t Row) error {
	id := t.Int("id")
	project := cx.anyProject(id)
	cx.exec("UPDATE tasks SET deleted_at=?,updated_at=? WHERE id=?", cx.now, cx.now, id)
	fanTask(cx.c, id)
	cx.activity(id, project, "task.deleted", map[string]any{"title": t.Str("title")})
	return nil
}

func (cx *Cx) deletedAccess(t Row) bool {
	if cx.sys || cx.u.Admin {
		return true
	}
	uid := cx.actor
	if t.Str("creator_id") == uid || t.Str("assignee_id") == uid || t.Str("owner_id") == uid {
		return true
	}
	for _, p := range cx.taskProjects(t.Int("id")) {
		if cx.isMember(p, uid) {
			return true
		}
	}
	return false
}

func cmdTaskRestore(cx *Cx, a Args) (any, error) {
	id := a.Int("id")
	t := cx.q1("SELECT * FROM tasks WHERE id=? AND deleted_at IS NOT NULL", id)
	if t == nil || !cx.deletedAccess(t) {
		return nil, notFound("Task")
	}
	if p := t.Int("parent_id"); p != 0 {
		if cx.q1("SELECT 1 AS x FROM tasks WHERE id=? AND deleted_at IS NULL", p) == nil {
			return nil, conflict("Restore the parent task first")
		}
	}
	cx.exec("UPDATE tasks SET deleted_at=NULL,updated_at=? WHERE id=?", cx.now, id)
	fanTask(cx.c, id)
	return nil, nil
}

// ---------- dependencies ----------

func cmdDep(cx *Cx, a Args, add bool) (any, error) {
	b, d := a.Int("blocker_id"), a.Int("dependent_id")
	if b == d {
		return nil, &CmdErr{409, "cycle", "A task can't block itself", nil}
	}
	if _, err := cx.taskFor(d, true); err != nil {
		return nil, err
	}
	if _, err := cx.taskFor(b, false); err != nil {
		return nil, err
	}
	if !add {
		cx.exec("DELETE FROM deps WHERE blocker_id=? AND dependent_id=?", b, d)
		cx.touch("tasks", d)
		return nil, nil
	}
	if cx.q1("SELECT 1 AS x FROM deps WHERE blocker_id=? AND dependent_id=?", b, d) != nil {
		return nil, nil
	}
	// would d (transitively) block b already?
	seen := map[int64]bool{}
	var walk func(cur int64) bool
	walk = func(cur int64) bool {
		if cur == b {
			return true
		}
		if seen[cur] {
			return false
		}
		seen[cur] = true
		rows, _ := cx.c.Query("SELECT dependent_id FROM deps WHERE blocker_id=?", cur)
		for _, r := range rows {
			if walk(r.Int("dependent_id")) {
				return true
			}
		}
		return false
	}
	if walk(d) {
		return nil, &CmdErr{409, "cycle", "That would make these tasks wait on each other", nil}
	}
	cx.exec("INSERT INTO deps(blocker_id,dependent_id) VALUES(?,?)", b, d)
	cx.touch("tasks", d)
	cx.activity(d, cx.anyProject(d), "task.dep_added", map[string]any{"blocker": cx.taskTitle(b)})
	return nil, nil
}

// ---------- followers and collaborators ----------

func cmdFollow(cx *Cx, a Args, on bool) (any, error) {
	id := a.Int("id")
	uid := a.Str("user_id")
	if uid == "" {
		uid = cx.actor
	}
	if uid == cx.actor {
		if view, _ := cx.taskPerm(id); !view {
			return nil, notFound("Task")
		}
	} else {
		if _, err := cx.taskFor(id, true); err != nil {
			return nil, err
		}
		if on && !cx.canSeeTaskAs(id, uid) {
			return nil, bad("user_id", cx.userName(uid)+" can't see this task")
		}
	}
	if on {
		cx.exec("INSERT OR REPLACE INTO followers(task_id,user_id,auto) VALUES(?,?,0)", id, uid)
	} else {
		cx.exec("DELETE FROM followers WHERE task_id=? AND user_id=?", id, uid)
	}
	cx.touch("tasks", id)
	return nil, nil
}

func (cx *Cx) mayManageCollabs(t Row) bool {
	if cx.sys || cx.u.Admin && false {
		return true
	}
	if t.Str("owner_id") == cx.actor || t.Str("assignee_id") == cx.actor || t.Str("creator_id") == cx.actor {
		return true // the creator can always manage who's on their task
	}
	for _, p := range cx.taskProjects(t.Int("id")) {
		if cx.isMember(p, cx.actor) {
			return true
		}
	}
	return false
}

func cmdCollab(cx *Cx, a Args, add bool) (any, error) {
	id, uid := a.Int("id"), a.Str("user_id")
	t, err := cx.taskFor(id, true)
	if err != nil {
		return nil, err
	}
	if !cx.mayManageCollabs(t) {
		return nil, forbid("Only the creator, assignee, owner or a project collaborator can change task collaborators")
	}
	if add {
		if err := cx.editorUser(uid, "user_id"); err != nil {
			return nil, err
		}
		cx.exec("INSERT OR IGNORE INTO task_collaborators(task_id,user_id,added_by,added_at) VALUES(?,?,?,?)", id, uid, cx.actor, cx.now)
		cx.autoFollow(id, uid)
		cx.activity(id, cx.anyProject(id), "task.collab_added", map[string]any{"user": uid})
		if uid != cx.actor {
			cx.notify(Note{Kind: "task.collaborator_added", To: []string{uid}, TaskID: id, ProjectID: cx.anyProject(id),
				Title: cx.userName(cx.actor) + " added you to " + t.Str("title"), Link: "/?task=" + sk(id),
				RefKind: "task", RefID: sk(id), RefLabel: t.Str("title"), Private: !cx.noteDetails(id)})
		}
	} else {
		cx.exec("DELETE FROM task_collaborators WHERE task_id=? AND user_id=?", id, uid)
		cx.activity(id, cx.anyProject(id), "task.collab_removed", map[string]any{"user": uid})
		cx.pruneFollowers(id)
	}
	fanTask(cx.c, id)
	return nil, nil
}

// ---------- bulk ----------

var bulkOps = map[string]bool{"task.update": true, "task.set_status": true, "task.assign": true, "task.set_field": true, "task.move": true,
	"task.place": true, "task.unplace": true, "task.delete": true, "task.follow": true, "task.unfollow": true, "task.add_collab": true, "task.remove_collab": true}

func cmdTaskBulk(cx *Cx, a Args) (any, error) {
	ids := a.Ints("ids")
	op := a.Str("op")
	if len(ids) == 0 {
		return nil, bad("ids", "Select at least one task")
	}
	if len(ids) > 200 {
		return nil, limitErr("Change up to 200 tasks at a time")
	}
	def, ok := cmds[op]
	if !ok || !bulkOps[op] {
		return nil, bad("op", "That can't be done to many tasks at once")
	}
	for _, id := range ids {
		args := Args{}
		for k, v := range a.Map("args") {
			args[k] = v
		}
		args["id"] = float64(id)
		ref := cx.auditPre(op, args)
		res, err := def.fn(cx, args)
		if err == nil {
			cx.auditPost(op, args, ref, res)
		}
		if err != nil {
			if ce, ok := err.(*CmdErr); ok {
				d := map[string]any{"task_id": id}
				if dm, ok := ce.Detail.(map[string]any); ok {
					for k, v := range dm {
						d[k] = v
					}
				}
				return nil, &CmdErr{ce.Status, ce.Code, ce.Msg, d}
			}
			return nil, err
		}
	}
	return map[string]any{"n": len(ids)}, nil
}

// ---------- comments ----------

var mentionRe = regexp.MustCompile(`@\[user:([^\]\s]+)\]`)

func mentionsIn(body string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, m := range mentionRe.FindAllStringSubmatch(body, -1) {
		if !seen[m[1]] {
			seen[m[1]] = true
			out = append(out, m[1])
		}
	}
	return out
}

func (cx *Cx) checkMentions(taskID int64, ms []string) error {
	var cannot []map[string]any
	for _, u := range ms {
		ur := cx.userRow(u)
		if ur == nil || ur.Int("active") != 1 {
			return bad("body", "Someone you mentioned isn't a Remeberall user")
		}
		if !cx.canSeeTaskAs(taskID, u) {
			cannot = append(cannot, map[string]any{"id": u, "name": ur.Str("name")})
		}
	}
	if len(cannot) > 0 {
		names := []string{}
		for _, c := range cannot {
			names = append(names, c["name"].(string))
		}
		return &CmdErr{400, "invalid", strings.Join(names, ", ") + " can't see this task. Add them as a Collaborator or remove the mention.", map[string]any{"field": "body", "cannot_see": cannot}}
	}
	return nil
}

func cmdCommentAdd(cx *Cx, a Args) (any, error) {
	id := a.Int("task_id")
	t, err := cx.taskFor(id, true)
	if err != nil {
		return nil, err
	}
	body := strings.TrimSpace(a.Raw("body"))
	if err := cx.requireLen("body", body, 1, 10000); err != nil {
		return nil, err
	}
	ms := mentionsIn(body)
	if err := cx.checkMentions(id, ms); err != nil {
		return nil, err
	}
	cid := cx.addComment(t, body, ms)
	return map[string]any{"id": cid}, nil
}

// addComment is shared with the Automation engine (as "comment.add" action).
func (cx *Cx) addComment(t Row, body string, ms []string) int64 {
	id := t.Int("id")
	cid := cx.exec("INSERT INTO comments(task_id,user_id,body,at) VALUES(?,?,?,?)", id, cx.actor, body, cx.now)
	for _, m := range ms {
		cx.exec("INSERT OR IGNORE INTO comment_mentions(comment_id,user_id) VALUES(?,?)", cid, m)
	}
	cx.touch("comments", cid)
	cx.autoFollow(id, cx.actor)
	cx.touch("tasks", id)
	project := cx.anyProject(id)
	cx.emit(Event{Type: "comment.added", TaskID: id, ProjectID: project, Data: map[string]any{"comment_id": cid, "mentions": ms}})
	mset := map[string]bool{}
	for _, m := range ms {
		mset[m] = true
		cx.emit(Event{Type: "comment.mention", TaskID: id, ProjectID: project, Data: map[string]any{"comment_id": cid, "user": m}})
		if m != cx.actor {
			cx.notify(Note{Kind: "comment.mentioned", To: []string{m}, TaskID: id, ProjectID: project,
				Title: cx.userName(cx.actor) + " mentioned you on " + t.Str("title"), Message: trunc(plainMentions(cx, body), 200), Link: "/?task=" + sk(id) + "&comment=" + sk(cid),
				RefKind: "comment", RefID: sk(cid), RefLabel: t.Str("title"), Private: !cx.noteDetails(id)})
		}
	}
	rows, _ := cx.c.Query("SELECT user_id FROM followers WHERE task_id=?", id)
	to := []string{}
	for _, r := range rows {
		if u := r.Str("user_id"); u != cx.actor && !mset[u] {
			to = append(to, u)
		}
	}
	if len(to) > 0 {
		cx.notify(Note{Kind: "comment.followed", To: to, TaskID: id, ProjectID: project,
			Title: cx.userName(cx.actor) + " commented on " + t.Str("title"), Message: trunc(plainMentions(cx, body), 200), Link: "/?task=" + sk(id) + "&comment=" + sk(cid),
			RefKind: "comment", RefID: sk(cid), RefLabel: t.Str("title"), Private: !cx.noteDetails(id)})
	}
	cx.activity(id, project, "comment", map[string]any{"comment_id": cid})
	return cid
}

func plainMentions(cx *Cx, s string) string {
	return mentionRe.ReplaceAllStringFunc(s, func(m string) string {
		id := mentionRe.FindStringSubmatch(m)[1]
		return "@" + cx.userName(id)
	})
}

func (cx *Cx) commentFor(id int64) (Row, error) {
	c := cx.q1("SELECT * FROM comments WHERE id=? AND deleted_at IS NULL", id)
	if c == nil {
		return nil, notFound("Comment")
	}
	if view, _ := cx.taskPerm(c.Int("task_id")); !view {
		return nil, notFound("Comment")
	}
	return c, nil
}

func cmdCommentEdit(cx *Cx, a Args) (any, error) {
	c, err := cx.commentFor(a.Int("id"))
	if err != nil {
		return nil, err
	}
	if c.Str("user_id") != cx.actor {
		return nil, forbid("You can only edit your own comments")
	}
	body := strings.TrimSpace(a.Raw("body"))
	if err := cx.requireLen("body", body, 1, 10000); err != nil {
		return nil, err
	}
	tid := c.Int("task_id")
	ms := mentionsIn(body)
	if err := cx.checkMentions(tid, ms); err != nil {
		return nil, err
	}
	old := map[string]bool{}
	rows, _ := cx.c.Query("SELECT user_id FROM comment_mentions WHERE comment_id=?", c.Int("id"))
	for _, r := range rows {
		old[r.Str("user_id")] = true
	}
	cx.exec("UPDATE comments SET body=?,edited_at=? WHERE id=?", body, cx.now, c.Int("id"))
	cx.exec("DELETE FROM comment_mentions WHERE comment_id=?", c.Int("id"))
	for _, m := range ms {
		cx.exec("INSERT OR IGNORE INTO comment_mentions(comment_id,user_id) VALUES(?,?)", c.Int("id"), m)
		if !old[m] && m != cx.actor {
			cx.notify(Note{Kind: "comment.mentioned", To: []string{m}, TaskID: tid, ProjectID: cx.anyProject(tid),
				Title: cx.userName(cx.actor) + " mentioned you on " + cx.taskTitle(tid), Message: trunc(plainMentions(cx, body), 200), Link: "/?task=" + sk(tid) + "&comment=" + sk(c.Int("id")),
				RefKind: "comment", RefID: sk(c.Int("id")), RefLabel: cx.taskTitle(tid), Private: !cx.noteDetails(tid)})
		}
	}
	cx.touch("comments", c.Int("id"))
	return nil, nil
}

func cmdCommentDelete(cx *Cx, a Args) (any, error) {
	c, err := cx.commentFor(a.Int("id"))
	if err != nil {
		return nil, err
	}
	ok := c.Str("user_id") == cx.actor || cx.u.Admin
	if !ok {
		for _, p := range cx.taskProjects(c.Int("task_id")) {
			if cx.isMember(p, cx.actor) {
				ok = true
			}
		}
	}
	if !ok {
		return nil, forbid("You can only delete your own comments")
	}
	cx.exec("UPDATE comments SET deleted_at=? WHERE id=?", cx.now, c.Int("id"))
	cx.touch("comments", c.Int("id"))
	return nil, nil
}

// pruneFollowers removes followers (and the task's subtasks' followers) who can no longer see the task, for example
// after it was taken out of the Team project they could see it through and became personal. Following never grants
// access, so a follower who can't see a task would only keep getting notifications about something private.
func (cx *Cx) pruneFollowers(id int64) {
	ids := []int64{id}
	for i := 0; i < len(ids) && len(ids) < 500; i++ {
		if kids, _ := cx.c.Query("SELECT id FROM tasks WHERE parent_id=?", ids[i]); kids != nil {
			for _, k := range kids {
				ids = append(ids, k.Int("id"))
			}
		}
	}
	for _, tid := range ids {
		fs, _ := cx.c.Query("SELECT user_id FROM followers WHERE task_id=?", tid)
		for _, f := range fs {
			if u := f.Str("user_id"); !cx.canSeeTaskAs(tid, u) {
				cx.exec("DELETE FROM followers WHERE task_id=? AND user_id=?", tid, u)
				cx.touch("tasks", tid)
			}
		}
	}
}

// pruneAllFollowers tidies existing data once at start-up (followers left behind before pruneFollowers existed).
func (a *App) pruneAllFollowers() {
	a.db.Tx(func(c *Conn) error {
		cx := a.sysCx(c)
		rows, _ := c.Query("SELECT DISTINCT f.task_id AS id FROM followers f JOIN tasks t ON t.id=f.task_id WHERE COALESCE(t.parent_id,0)=0 AND t.deleted_at IS NULL")
		for _, r := range rows {
			cx.pruneFollowers(r.Int("id"))
		}
		return nil
	})
}
