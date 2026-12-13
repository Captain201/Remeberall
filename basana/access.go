package main

// Permission checks (docs/06-permissions.md). Every command handler goes through these;
// handlers never test roles inline. The sync layer uses the same rules in vis (sync.go).

import "time"

func (cx *Cx) isMember(pid int64, uid string) bool {
	r := cx.q1(`SELECT 1 AS x FROM projects p WHERE p.id=? AND (p.owner_id=? OR EXISTS(SELECT 1 FROM project_collaborators c WHERE c.project_id=p.id AND c.user_id=?))`, pid, uid, uid)
	return r != nil
}

// visibleProject returns the Project row if it exists and the actor may see it; otherwise "not found"
// (the same answer as for a Project that does not exist, so nothing leaks).
func (cx *Cx) visibleProject(pid int64) (Row, error) {
	p := cx.q1("SELECT * FROM projects WHERE id=? AND deleted_at IS NULL", pid)
	if p == nil {
		return nil, notFound("Project")
	}
	if cx.sys || (p.Str("visibility") == "team" && cx.isEditor()) || cx.isMember(pid, cx.actor) {
		return p, nil
	}
	return nil, notFound("Project")
}

// isEditor: the actor has Captain's Tools editor access. Viewers see no Team projects by default;
// they see only the projects they have been added to as a Collaborator, read-only.
func (cx *Cx) isEditor() bool { return cx.sys || (cx.u != nil && cx.u.Editor()) }

// adminOverTeam: an Admin may change the structure and settings of any Team Project, member or not.
// Private Projects stay closed to Admins (docs/06 section 2); visibleProject already enforces that.
func (cx *Cx) adminOverTeam(p Row) bool {
	return cx.u != nil && cx.u.Admin && p.Str("visibility") == "team"
}

// memberProject: Project structure (name, Sections, fields, Automations) needs membership, or an Admin on a Team Project.
func (cx *Cx) memberProject(pid int64) (Row, error) {
	p, err := cx.visibleProject(pid)
	if err != nil {
		return nil, err
	}
	if !cx.sys && !cx.isMember(pid, cx.actor) && !cx.adminOverTeam(p) {
		return nil, forbid("Only the Owner, a Collaborator or an Admin can do this")
	}
	return p, nil
}

func (cx *Cx) ownerProject(pid int64) (Row, error) {
	p, err := cx.visibleProject(pid)
	if err != nil {
		return nil, err
	}
	if !cx.sys && p.Str("owner_id") != cx.actor && !cx.adminOverTeam(p) {
		return nil, forbid("Only the Owner or an Admin can do this")
	}
	return p, nil
}

// workProject: working on Tasks in a Project. Team projects are open to every editor; Private ones need membership.
func (cx *Cx) workProject(pid int64) (Row, error) {
	p, err := cx.visibleProject(pid)
	if err != nil {
		return nil, err
	}
	if cx.sys || (p.Str("visibility") == "team" && cx.isEditor()) || cx.isMember(pid, cx.actor) {
		return p, nil
	}
	return nil, notFound("Project")
}

// chainOf lists a Task and its ancestors, child first.
func (cx *Cx) chainOf(id int64) []int64 {
	var out []int64
	for cur, i := id, 0; cur != 0 && i < 200; i++ {
		r := cx.q1("SELECT id,parent_id FROM tasks WHERE id=?", cur)
		if r == nil {
			break
		}
		out = append(out, cur)
		cur = r.Int("parent_id")
	}
	return out
}

// taskPerm says whether the actor can see and edit a Task. Subtasks follow their ancestors.
func (cx *Cx) taskPerm(id int64) (view, edit bool) {
	t := cx.q1("SELECT id FROM tasks WHERE id=? AND deleted_at IS NULL", id)
	if t == nil {
		return false, false
	}
	if cx.sys {
		return true, true
	}
	chain := cx.chainOf(id)
	for _, n := range chain {
		if cx.q1("SELECT 1 AS x FROM tasks WHERE id=? AND deleted_at IS NOT NULL", n) != nil {
			return false, false
		}
	}
	uid := cx.actor
	for _, n := range chain {
		// The creator of a personal (no-project) task keeps access even after it is handed to someone else.
		if cx.q1("SELECT 1 AS x FROM tasks WHERE id=? AND (owner_id=? OR (creator_id=? AND COALESCE(owner_id,'')<>''))", n, uid, uid) != nil ||
			cx.q1("SELECT 1 AS x FROM task_collaborators WHERE task_id=? AND user_id=?", n, uid) != nil {
			return true, cx.u.Editor()
		}
		rows, _ := cx.c.Query(`SELECT p.id,p.visibility FROM placements pl JOIN projects p ON p.id=pl.project_id WHERE pl.task_id=? AND p.deleted_at IS NULL`, n)
		for _, p := range rows {
			if (p.Str("visibility") == "team" && cx.u != nil && cx.u.Editor()) || cx.isMember(p.Int("id"), uid) {
				view, edit = true, cx.u.Editor()
			}
		}
		if view {
			return
		}
	}
	return
}

// taskFor loads a Task the actor may see (and edit, when needEdit).
func (cx *Cx) taskFor(id int64, needEdit bool) (Row, error) {
	view, edit := cx.taskPerm(id)
	if !view {
		return nil, notFound("Task")
	}
	if needEdit && !edit {
		return nil, forbid("You can't change this task")
	}
	return cx.q1("SELECT * FROM tasks WHERE id=?", id), nil
}

// taskProjects lists the Projects (ids) a Task or its nearest placed ancestor is in.
func (cx *Cx) taskProjects(id int64) []int64 {
	for _, n := range cx.chainOf(id) {
		rows, _ := cx.c.Query("SELECT project_id FROM placements WHERE task_id=?", n)
		if len(rows) > 0 {
			out := []int64{}
			for _, r := range rows {
				out = append(out, r.Int("project_id"))
			}
			return out
		}
	}
	return nil
}

// editorUser checks a User may be an Assignee, Owner or Collaborator: active and editor access.
func (cx *Cx) editorUser(id, field string) error {
	u := cx.userRow(id)
	if u == nil {
		return bad(field, "That person hasn't signed in to Remeberall yet")
	}
	if u.Int("active") != 1 {
		return bad(field, "That person is inactive")
	}
	if u.Str("access") != "editor" {
		return bad(field, "That person has view-only access")
	}
	return nil
}

// activeUser checks a User exists and is active (any access level). Used for Collaborators, because a
// view-only User may be added to a Project to read it.
func (cx *Cx) activeUser(id, field string) error {
	u := cx.userRow(id)
	if u == nil {
		return bad(field, "That person hasn't signed in to Remeberall yet")
	}
	if u.Int("active") != 1 {
		return bad(field, "That person is inactive")
	}
	return nil
}

// canSeeTaskAs: can another User see this Task (used for assignment and mentions).
func (cx *Cx) canSeeTaskAs(taskID int64, uid string) bool {
	saved := cx.actor
	savedU, savedSys := cx.u, cx.sys
	cx.actor, cx.sys = uid, false
	ur := cx.userRow(uid)
	cx.u = &User{ID: uid, Access: "viewer"}
	if ur != nil {
		cx.u.Access = ur.Str("access")
	}
	view, _ := cx.taskPerm(taskID)
	cx.actor, cx.u, cx.sys = saved, savedU, savedSys
	return view
}

func (cx *Cx) requireAdmin() error {
	if cx.sys || (cx.u != nil && cx.u.Admin) {
		return nil
	}
	return forbid("Admins only")
}

func (cx *Cx) adminLog(action, detail string) {
	cx.exec("INSERT INTO admin_log(at,actor,action,detail) VALUES(?,?,?,?)", cx.now, cx.actor, action, detail)
}

// ---------- fan-out (docs/04 section 6) ----------

// fanTasks writes revision-log rows for a set of Tasks (given by a seed query returning ids), all their Subtasks,
// and their comments, files, links and Placements. Use it whenever who-can-see-what changes.
func fanTasks(c *Conn, seedSQL string, args ...any) {
	cte := "WITH RECURSIVE d(id) AS (" + seedSQL + " UNION SELECT t.id FROM tasks t JOIN d ON t.parent_id=d.id) "
	now := time.Now().Unix()
	a := append(append([]any{}, args...), now)
	c.Exec(cte+"INSERT INTO changes(entity,key,scope,at) SELECT 'tasks',CAST(id AS TEXT),'',? FROM d", a...)
	for _, e := range [][2]string{{"comments", "comments"}, {"attachments", "attachments"}, {"linked_files", "linked_files"}, {"linked_threads", "linked_threads"}} {
		c.Exec(cte+"INSERT INTO changes(entity,key,scope,at) SELECT '"+e[0]+"',CAST(x.id AS TEXT),'',? FROM "+e[1]+" x WHERE x.task_id IN (SELECT id FROM d)", a...)
	}
	c.Exec(cte+"INSERT INTO changes(entity,key,scope,at) SELECT 'placements',CAST(x.task_id AS TEXT)||':'||CAST(x.project_id AS TEXT),'',? FROM placements x WHERE x.task_id IN (SELECT id FROM d)", a...)
}

func fanTask(c *Conn, id int64) { fanTasks(c, "SELECT ?", id) }

// fanProject re-announces a Project and everything inside it.
func fanProject(c *Conn, pid int64) {
	now := time.Now().Unix()
	touchID(c, "projects", pid)
	c.Exec("INSERT INTO changes(entity,key,scope,at) SELECT 'sections',CAST(id AS TEXT),'',? FROM sections WHERE project_id=?", now, pid)
	c.Exec("INSERT INTO changes(entity,key,scope,at) SELECT 'automations',CAST(id AS TEXT),'',? FROM automations WHERE project_id=?", now, pid)
	c.Exec("INSERT INTO changes(entity,key,scope,at) SELECT 'project_notes',CAST(id AS TEXT),'',? FROM project_notes WHERE project_id=?", now, pid)
	for _, t := range noteChildren {
		c.Exec("INSERT INTO changes(entity,key,scope,at) SELECT '"+t+"',CAST(a.id AS TEXT),'',? FROM "+t+" a JOIN project_notes n ON n.id=a.note_id WHERE n.project_id=?", now, pid)
	}
	fanTasks(c, "SELECT task_id FROM placements WHERE project_id=?", pid)
}
