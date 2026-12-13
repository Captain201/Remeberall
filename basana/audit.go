package main

// The Activity log: one row for every change anyone makes, shown to everyone on the Activity page.
// Rows are written by the command layer (runOps and task.bulk), by Automations, and by file uploads, so the log
// can't miss a change that a command made. Nothing private is ever copied out of this table: each row stores the
// title or name as it was, but handleAudit only returns it to people who could open that task or project right
// now. Everyone else sees that the event happened ("added a private task") and nothing about what it was.

import (
	"net/http"
	"strconv"
	"strings"
	"time"
)

const auditKeepDays = 400

func init() {
	migrations = append(migrations, `
CREATE TABLE audit(id INTEGER PRIMARY KEY, at TEXT NOT NULL, actor TEXT NOT NULL, op TEXT NOT NULL, cat TEXT NOT NULL,
  task_id INTEGER, project_id INTEGER, label TEXT NOT NULL DEFAULT '', detail TEXT NOT NULL DEFAULT '', priv INTEGER NOT NULL DEFAULT 0);
CREATE INDEX audit_at ON audit(at);
CREATE INDEX audit_actor ON audit(actor,id);
CREATE INDEX audit_cat ON audit(cat,id);
`)
}

// auditCats maps each logged command to the group shown in the Activity filter. Commands that are only a person's own
// screen settings (preferences, saved filters, Home layout, stars, My Tasks sections, following) are left out.
var auditCats = map[string]string{
	"task.create": "Tasks", "task.update": "Tasks", "task.set_status": "Tasks", "task.assign": "Tasks", "task.set_field": "Tasks", "task.move": "Tasks",
	"task.reparent": "Tasks", "task.place": "Tasks", "task.unplace": "Tasks", "task.duplicate": "Tasks", "task.delete": "Tasks", "task.restore": "Tasks",
	"task.add_dep": "Tasks", "task.remove_dep": "Tasks", "task.add_collab": "Tasks", "task.remove_collab": "Tasks",
	"comment.add": "Comments", "comment.edit": "Comments", "comment.delete": "Comments",
	"link.add_file": "Files and email", "link.remove_file": "Files and email", "attachment.delete": "Files and email", "attachment.admin_remove": "Files and email",
	"link.attach_thread": "Files and email", "link.detach_thread": "Files and email", "file.uploaded": "Files and email", "email.reply": "Files and email",
	"project.create": "Projects", "project.update": "Projects", "project.set_visibility": "Projects", "project.add_collaborator": "Projects", "project.remove_collaborator": "Projects",
	"project.transfer_owner": "Projects", "project.reassign_owner": "Projects", "project.archive": "Projects", "project.unarchive": "Projects", "project.delete": "Projects",
	"project.restore": "Projects", "project.link_folder": "Projects", "project.unlink_folder": "Projects", "project.set_fields": "Projects", "project.set_notify_details": "Projects",
	"note.create": "Projects", "note.update": "Projects", "note.delete": "Projects", "note.restore": "Projects",
	"project.save_as_template": "Projects", "section.create": "Projects", "section.rename": "Projects", "section.move": "Projects", "section.delete": "Projects",
	"automation.create": "Automations", "automation.update": "Automations", "automation.set_enabled": "Automations", "automation.delete": "Automations", "automation.import": "Automations",
	"status.create": "Settings", "status.update": "Settings", "status.move": "Settings", "status.retire": "Settings", "status.set_default": "Settings",
	"field.create": "Settings", "field.update": "Settings", "field.move": "Settings", "field.retire": "Settings", "template.update": "Settings", "template.delete": "Settings",
	"settings.set": "Settings", "library.publish": "Settings", "library.update": "Settings", "library.delete": "Settings",
	"admin.add": "People and admin", "admin.remove": "People and admin", "admin.remove_local_user": "People and admin", "user.set_active": "People and admin",
	"trash.purge": "People and admin", "backup.restore": "People and admin",
}

// activityKinds turns the Timeline kinds that Automations write into the same names the commands use.
var activityKinds = map[string]string{
	"task.created": "task.create", "task.status": "task.set_status", "task.field": "task.set_field", "task.assigned": "task.assign", "task.moved": "task.move",
	"task.placed": "task.place", "task.unplaced": "task.unplace", "task.deleted": "task.delete", "task.updated": "task.update", "comment": "comment.add",
	"file.uploaded": "file.uploaded", "email.reply": "email.reply",
}

type auditRef struct {
	task, project int64
	label, detail string
	priv          bool
	skip          bool
}

// taskPrivate says a Task is private: it is in no Project, or only in private ones.
func (cx *Cx) taskPrivate(id int64) bool {
	ps := cx.taskProjects(id)
	if len(ps) == 0 {
		return true
	}
	for _, p := range ps {
		if r := cx.q1("SELECT visibility FROM projects WHERE id=?", p); r != nil && r.Str("visibility") == "team" {
			return false
		}
	}
	return true
}

// auditPre gathers what a command is about before it runs, because some commands remove the thing they are about.
func (cx *Cx) auditPre(op string, a Args) (ref auditRef) {
	if _, ok := auditCats[op]; !ok {
		ref.skip = true
		return
	}
	id := a.Int("id")
	switch {
	case op == "task.create" || op == "task.duplicate":
	case strings.HasPrefix(op, "task."):
		ref.task = id
	case op == "comment.add":
		ref.task = a.Int("task_id")
	case strings.HasPrefix(op, "comment."):
		if r := cx.q1("SELECT task_id FROM comments WHERE id=?", id); r != nil {
			ref.task = r.Int("task_id")
		}
	// links and files on a project note are recorded against the note's Project
	case (op == "link.add_file" || op == "link.attach_thread") && a.Int("note_id") != 0:
		ref.project, ref.detail = cx.noteRef(a.Int("note_id"))
	case (op == "link.detach_thread" || op == "link.refresh_thread") && cx.q1("SELECT 1 AS x FROM linked_threads WHERE id=? AND task_id=0", id) != nil:
		ref.project, ref.detail = cx.noteRef(cx.q1("SELECT note_id FROM linked_threads WHERE id=?", id).Int("note_id"))
	case op == "link.remove_file" && cx.q1("SELECT 1 AS x FROM linked_files WHERE id=? AND task_id=0", id) != nil:
		ref.project, ref.detail = cx.noteRef(cx.q1("SELECT note_id FROM linked_files WHERE id=?", id).Int("note_id"))
	case (op == "attachment.delete" || op == "attachment.admin_remove") && cx.q1("SELECT 1 AS x FROM attachments WHERE id=? AND task_id=0", id) != nil:
		ref.project, ref.detail = cx.noteRef(cx.q1("SELECT note_id FROM attachments WHERE id=?", id).Int("note_id"))
	case op == "link.add_file" || op == "link.attach_thread" || op == "link.detach_thread":
		ref.task = a.Int("task_id")
		if ref.task == 0 && id != 0 {
			if r := cx.q1("SELECT task_id FROM linked_threads WHERE id=?", id); r != nil {
				ref.task = r.Int("task_id")
			}
		}
	case op == "link.remove_file":
		if r := cx.q1("SELECT task_id,name FROM linked_files WHERE id=?", id); r != nil {
			ref.task, ref.detail = r.Int("task_id"), r.Str("name")
		}
	case op == "attachment.delete" || op == "attachment.admin_remove":
		if r := cx.q1("SELECT task_id,filename FROM attachments WHERE id=?", id); r != nil {
			ref.task, ref.detail = r.Int("task_id"), r.Str("filename")
		}
	case op == "note.create":
		ref.project, ref.detail = a.Int("project_id"), a.Str("title")
	case strings.HasPrefix(op, "note."):
		if r := cx.q1("SELECT project_id,title FROM project_notes WHERE id=?", id); r != nil {
			ref.project, ref.detail = r.Int("project_id"), r.Str("title")
		}
	case op == "section.create":
		ref.project = a.Int("project_id")
	case strings.HasPrefix(op, "section."):
		if r := cx.q1("SELECT project_id,name FROM sections WHERE id=?", id); r != nil {
			ref.project, ref.detail = r.Int("project_id"), r.Str("name")
		}
	case op == "project.create":
	case strings.HasPrefix(op, "project."):
		ref.project = id
	case op == "automation.create" || op == "automation.import":
		ref.project = a.Int("project_id")
	case strings.HasPrefix(op, "automation."):
		if r := cx.q1("SELECT project_id,name FROM automations WHERE id=?", id); r != nil {
			ref.project, ref.label = r.Int("project_id"), r.Str("name")
			ref.priv = ref.project == 0
		}
	}
	return
}

func resID(res any) int64 {
	if m, ok := res.(map[string]any); ok {
		switch v := m["id"].(type) {
		case int64:
			return v
		case int:
			return int64(v)
		case float64:
			return int64(v)
		}
	}
	return 0
}

// auditPost finishes the row once the command has succeeded and writes it.
func (cx *Cx) auditPost(op string, a Args, ref auditRef, res any) {
	if ref.skip {
		return
	}
	switch op {
	case "task.create", "task.duplicate":
		ref.task = resID(res)
	case "project.create":
		ref.project = resID(res)
	case "automation.create", "automation.import":
		if id := resID(res); id != 0 {
			if r := cx.q1("SELECT name FROM automations WHERE id=?", id); r != nil {
				ref.label = r.Str("name")
			}
		}
		ref.priv = ref.project == 0
	}
	if ref.task != 0 {
		ref.label = cx.taskTitle(ref.task)
		ref.priv = cx.taskPrivate(ref.task)
		ref.project = 0
	} else if ref.project != 0 {
		if r := cx.q1("SELECT name,visibility FROM projects WHERE id=?", ref.project); r != nil {
			if !strings.HasPrefix(op, "automation.") {
				ref.label = r.Str("name") // project and section events are labelled with the project; automations keep their own name
			}
			ref.priv = ref.priv || r.Str("visibility") == "private"
		}
	}
	d := ref.detail
	name := func(q string, args ...any) string {
		if r := cx.q1(q, args...); r != nil {
			return r.Str("name")
		}
		return ""
	}
	switch op {
	case "task.set_status":
		d = name("SELECT name FROM statuses WHERE id=?", a.Int("status_id"))
	case "task.set_field":
		d = name("SELECT name FROM fields WHERE id=?", a.Int("field_id"))
	case "task.assign":
		d = "nobody"
		if u := a.Str("user_id"); u != "" {
			d = cx.userName(u)
		}
	case "task.move", "task.place":
		d = name("SELECT name FROM projects WHERE id=?", a.Int("project_id"))
	case "task.add_collab", "task.remove_collab", "project.add_collaborator", "project.remove_collaborator", "project.transfer_owner", "project.reassign_owner", "admin.add", "admin.remove":
		if u := a.Str("user_id"); u != "" {
			d = cx.userName(u)
		}
	case "user.set_active":
		d = cx.userName(a.Str("user_id"))
		if a.Has("active") {
			d += map[bool]string{true: " (turned on)", false: " (turned off)"}[a.Bool("active")]
		}
	case "project.set_visibility":
		d = a.Str("visibility")
	case "section.create", "section.rename":
		d = a.Str("name")
	case "link.add_file":
		d = a.Str("name")
	case "status.create", "status.update", "field.create", "field.update":
		d = a.Str("name")
	case "settings.set":
		d = a.Str("key")
	case "task.update":
		var ks []string
		for k := range a {
			if k != "id" && k != "description" {
				ks = append(ks, strings.ReplaceAll(k, "_", " "))
			} else if k == "description" {
				ks = append(ks, "description")
			}
		}
		d = strings.Join(sortStrings(ks), ", ")
	}
	cx.auditRow(op, ref, d)
}

func sortStrings(s []string) []string {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
	return s
}

func (cx *Cx) auditRow(op string, ref auditRef, detail string) {
	cat := auditCats[op]
	if cat == "" {
		return
	}
	var t, p any
	if ref.task != 0 {
		t = ref.task
	}
	if ref.project != 0 {
		p = ref.project
	}
	pv := 0
	if ref.priv {
		pv = 1
	}
	if len([]rune(ref.label)) > 200 {
		ref.label = string([]rune(ref.label)[:200])
	}
	if len([]rune(detail)) > 200 {
		detail = string([]rune(detail)[:200])
	}
	cx.c.Exec("INSERT INTO audit(at,actor,op,cat,task_id,project_id,label,detail,priv) VALUES(?,?,?,?,?,?,?,?,?)", cx.now, cx.actor, op, cat, t, p, ref.label, detail, pv)
}

// auditActivity records the changes that don't arrive as a command: Automations (actor "automation:N") and file uploads.
func (cx *Cx) auditActivity(taskID int64, kind string) {
	op, ok := activityKinds[kind]
	if !ok || taskID == 0 {
		return
	}
	if !strings.HasPrefix(cx.actor, "automation:") && kind != "file.uploaded" && kind != "email.reply" {
		return
	}
	ref := auditRef{task: taskID, label: cx.taskTitle(taskID), priv: cx.taskPrivate(taskID)}
	cx.auditRow(op, ref, "")
}

func (a *App) pruneAudit() {
	a.db.Do(func(c *Conn) error {
		cut := time.Now().UTC().AddDate(0, 0, -auditKeepDays).Format(time.RFC3339)
		c.Exec("DELETE FROM audit WHERE at<?", cut)
		return nil
	})
}

// visibleTo says whether this person may see what an Activity row was about.
func (cx *Cx) auditVisible(r Row) bool {
	priv := r.Int("priv") == 1
	gone := func() bool { return !priv && cx.u != nil && cx.u.Editor() || r.Str("actor") == cx.actor }
	if tid := r.Int("task_id"); tid != 0 {
		t := cx.q1("SELECT deleted_at FROM tasks WHERE id=?", tid)
		if t == nil || !t.Null("deleted_at") {
			return gone() // the task is gone or in the Trash: fall back to how private it was
		}
		v, _ := cx.taskPerm(tid)
		return v
	}
	if pid := r.Int("project_id"); pid != 0 {
		if p := cx.q1("SELECT 1 AS x FROM projects WHERE id=? AND deleted_at IS NULL", pid); p == nil {
			return gone()
		}
		if r.Str("cat") == "Automations" && priv {
			return r.Str("actor") == cx.actor
		}
		_, err := cx.visibleProject(pid)
		return err == nil
	}
	if r.Str("cat") == "Automations" && priv {
		return r.Str("actor") == cx.actor
	}
	return true
}

// handleAuditLog: GET /api/audit?cat=&op=&user=&from=&to=&q=&before=ID&limit=
// from and to are instants (ISO), chosen by the browser from the person's own calendar days.
func (a *App) handleAuditLog(w http.ResponseWriter, r *http.Request, u *User) {
	qv := r.URL.Query()
	limit := int(atoi64(qv.Get("limit")))
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	where, args := "1=1", []any{}
	if b := atoi64(qv.Get("before")); b > 0 {
		where += " AND id<?"
		args = append(args, b)
	}
	if qv.Get("user") == "automation" {
		where += " AND actor LIKE 'automation:%'"
	}
	for _, f := range [][2]string{{"cat", "cat"}, {"op", "op"}, {"user", "actor"}} {
		if v := qv.Get(f[0]); v != "" && !(f[0] == "user" && v == "automation") {
			where += " AND " + f[1] + "=?"
			args = append(args, v)
		}
	}
	for _, f := range [][3]string{{"from", "at", ">="}, {"to", "at", "<"}} {
		if v := qv.Get(f[0]); v != "" {
			if t, err := time.Parse(time.RFC3339, v); err == nil {
				where += " AND at" + f[2] + "?"
				args = append(args, t.UTC().Format(time.RFC3339))
			}
		}
	}
	needle := strings.ToLower(strings.TrimSpace(qv.Get("q")))
	out := []map[string]any{}
	var next int64
	more := false
	a.db.Do(func(c *Conn) error {
		cx := a.newCx(c, u, false, nil)
		var last int64
		scanned := 0
		for len(out) < limit && scanned < 5000 {
			q := where
			qa := append([]any{}, args...)
			if last > 0 {
				q += " AND id<?"
				qa = append(qa, last)
			}
			rows, err := c.Query("SELECT id,at,actor,op,cat,task_id,project_id,label,detail,priv FROM audit WHERE "+q+" ORDER BY id DESC LIMIT 200", qa...)
			if err != nil || len(rows) == 0 {
				return nil
			}
			for _, x := range rows {
				scanned++
				last = x.Int("id")
				vis := cx.auditVisible(x)
				m := map[string]any{"id": x.Int("id"), "at": x.Str("at"), "actor": x.Str("actor"), "op": x.Str("op"), "cat": x.Str("cat"), "redacted": !vis}
				if vis {
					m["label"], m["detail"] = x.Str("label"), x.Str("detail")
					if !x.Null("task_id") {
						m["task_id"] = x.Int("task_id")
					}
					if !x.Null("project_id") {
						m["project_id"] = x.Int("project_id")
					}
					if needle != "" && !strings.Contains(strings.ToLower(x.Str("label")+" "+x.Str("detail")+" "+cx.userName(x.Str("actor"))), needle) {
						continue
					}
				} else if needle != "" {
					continue
				}
				if len(out) >= limit {
					more, next = true, out[len(out)-1]["id"].(int64)
					return nil
				}
				out = append(out, m)
			}
			if len(rows) < 200 {
				return nil
			}
		}
		if scanned >= 5000 {
			more = true
			if len(out) > 0 {
				next = out[len(out)-1]["id"].(int64)
			} else {
				next = last
			}
		}
		return nil
	})
	jsonOK(w, map[string]any{"rows": out, "more": more, "next": strconv.FormatInt(next, 10)})
}

// noteRef gives a note's Project and title for the activity log.
func (cx *Cx) noteRef(nid int64) (int64, string) {
	if r := cx.q1("SELECT project_id,title FROM project_notes WHERE id=?", nid); r != nil {
		return r.Int("project_id"), r.Str("title")
	}
	return 0, ""
}
