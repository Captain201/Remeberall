package main

// Project and Section commands (docs/05 sections 3.1 and 3.2).

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
)

var hexColour = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func validColour(s string) bool {
	switch s {
	case "green", "blue", "amber", "red", "violet", "grey", "teal", "pink":
		return true
	}
	return hexColour.MatchString(s)
}

func init() {
	reg("project.create", cmdProjectCreate)
	reg("project.update", cmdProjectUpdate)
	reg("project.set_visibility", cmdProjectVisibility)
	reg("project.add_collaborator", cmdProjectAddCollab)
	reg("project.remove_collaborator", cmdProjectRemoveCollab)
	reg("project.transfer_owner", cmdProjectTransfer)
	reg("project.reassign_owner", cmdProjectReassign)
	reg("project.archive", func(cx *Cx, a Args) (any, error) { return cmdProjectArchive(cx, a, true) })
	reg("project.unarchive", func(cx *Cx, a Args) (any, error) { return cmdProjectArchive(cx, a, false) })
	reg("project.delete", cmdProjectDelete)
	reg("project.restore", cmdProjectRestore)
	regPersonal("project.star", func(cx *Cx, a Args) (any, error) { return cmdStar(cx, a, true) })
	regPersonal("project.unstar", func(cx *Cx, a Args) (any, error) { return cmdStar(cx, a, false) })
	reg("project.link_folder", cmdProjectLinkFolder)
	reg("project.unlink_folder", cmdProjectUnlinkFolder)
	reg("project.set_fields", cmdProjectSetFields)
	reg("project.set_notify_details", cmdProjectNotifyDetails)
	reg("project.save_as_template", cmdProjectSaveTemplate)
	reg("section.create", cmdSectionCreate)
	reg("section.rename", cmdSectionRename)
	reg("section.move", cmdSectionMove)
	reg("section.delete", cmdSectionDelete)
}

func cmdProjectCreate(cx *Cx, a Args) (any, error) {
	name := a.Str("name")
	if err := cx.requireLen("name", name, 1, 100); err != nil {
		return nil, err
	}
	desc := a.Raw("description")
	if len([]rune(desc)) > 2000 {
		return nil, bad("description", "Keep the description under 2,000 characters")
	}
	vis := a.Str("visibility")
	if vis == "" {
		vis = "private"
	}
	if vis != "team" && vis != "private" {
		return nil, bad("visibility", "Choose Team or Private")
	}
	col := a.Str("colour")
	if col == "" {
		col = "green"
	}
	if !validColour(col) {
		return nil, bad("colour", "Unknown colour")
	}
	start := a.Str("start_date")
	if start != "" && !validDate(start) {
		return nil, bad("start_date", "Use a real date")
	}
	pid := cx.exec(`INSERT INTO projects(name,description,visibility,owner_id,colour,start_date,created_by,created_at) VALUES(?,?,?,?,?,?,?,?)`,
		name, desc, vis, cx.actor, col, nullStr(start), cx.actor, cx.now)
	if tid := a.Int("template_id"); tid != 0 {
		t := cx.q1("SELECT spec FROM templates WHERE id=?", tid)
		if t == nil {
			return nil, notFound("Template")
		}
		if err := cx.instantiateTemplate(pid, t.Str("spec"), start); err != nil {
			return nil, err
		}
	} else {
		for i, s := range []string{"To do", "In progress", "Done"} {
			sid := cx.exec("INSERT INTO sections(project_id,name,pos) VALUES(?,?,?)", pid, s, float64((i+1)*1000))
			cx.touch("sections", sid)
		}
	}
	// the creator follows nothing by default; they land in the Project as Owner
	cx.touch("projects", pid)
	cx.activity(0, pid, "project.created", map[string]any{"name": name})
	return map[string]any{"id": pid}, nil
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func cmdProjectUpdate(cx *Cx, a Args) (any, error) {
	pid := a.Int("id")
	p, err := cx.memberProject(pid)
	if err != nil {
		return nil, err
	}
	patch := a.Map("patch")
	for k, v := range patch {
		switch k {
		case "name":
			s := strings.TrimSpace(toStr(v))
			if err := cx.requireLen("name", s, 1, 100); err != nil {
				return nil, err
			}
			cx.exec("UPDATE projects SET name=? WHERE id=?", s, pid)
		case "description":
			s := toStr(v)
			if len([]rune(s)) > 2000 {
				return nil, bad("description", "Keep the description under 2,000 characters")
			}
			cx.exec("UPDATE projects SET description=? WHERE id=?", s, pid)
		case "colour":
			s := toStr(v)
			if !validColour(s) {
				return nil, bad("colour", "Unknown colour")
			}
			cx.exec("UPDATE projects SET colour=? WHERE id=?", s, pid)
		case "start_date":
			s := toStr(v)
			if s != "" && !validDate(s) {
				return nil, bad("start_date", "Use a real date")
			}
			cx.exec("UPDATE projects SET start_date=? WHERE id=?", nullStr(s), pid)
		default:
			return nil, bad(k, "Unknown field")
		}
	}
	_ = p
	cx.touch("projects", pid)
	return nil, nil
}

func toStr(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return ""
}

func cmdProjectVisibility(cx *Cx, a Args) (any, error) {
	pid := a.Int("id")
	if _, err := cx.ownerProject(pid); err != nil {
		return nil, err
	}
	v := a.Str("visibility")
	if v != "team" && v != "private" {
		return nil, bad("visibility", "Choose Team or Private")
	}
	cx.exec("UPDATE projects SET visibility=?, notify_details=? WHERE id=?", v, btoi(v == "team"), pid)
	fanProject(cx.c, pid)
	cx.activity(0, pid, "project.visibility", map[string]any{"to": v})
	return nil, nil
}

func cmdProjectAddCollab(cx *Cx, a Args) (any, error) {
	pid, uid := a.Int("id"), a.Str("user_id")
	p, err := cx.ownerProject(pid)
	if err != nil {
		return nil, err
	}
	if uid == p.Str("owner_id") {
		return nil, bad("user_id", "They already own this project")
	}
	if err := cx.activeUser(uid, "user_id"); err != nil {
		return nil, err
	}
	if cx.q1("SELECT 1 AS x FROM project_collaborators WHERE project_id=? AND user_id=?", pid, uid) != nil {
		return nil, nil
	}
	cx.exec("INSERT INTO project_collaborators(project_id,user_id,added_by,added_at) VALUES(?,?,?,?)", pid, uid, cx.actor, cx.now)
	fanProject(cx.c, pid)
	cx.activity(0, pid, "project.collaborator_added", map[string]any{"user": uid})
	if p.Str("visibility") == "private" {
		cx.notify(Note{Kind: "project.added_private", To: []string{uid}, ProjectID: p.Int("id"),
			Title: cx.userName(cx.actor) + " added you to " + p.Str("name"), Message: "You can now see this private project.",
			Link: "/?project=" + strconv.FormatInt(pid, 10), RefKind: "project", RefID: strconv.FormatInt(pid, 10), RefLabel: p.Str("name"), Private: false})
	}
	return nil, nil
}

func cmdProjectRemoveCollab(cx *Cx, a Args) (any, error) {
	pid, uid := a.Int("id"), a.Str("user_id")
	if _, err := cx.ownerProject(pid); err != nil {
		return nil, err
	}
	cx.exec("DELETE FROM project_collaborators WHERE project_id=? AND user_id=?", pid, uid)
	fanProject(cx.c, pid)
	cx.activity(0, pid, "project.collaborator_removed", map[string]any{"user": uid})
	return nil, nil
}

func cmdProjectTransfer(cx *Cx, a Args) (any, error) {
	pid, uid := a.Int("id"), a.Str("user_id")
	p, err := cx.ownerProject(pid)
	if err != nil {
		return nil, err
	}
	if uid == p.Str("owner_id") {
		return nil, nil
	}
	if err := cx.editorUser(uid, "user_id"); err != nil {
		return nil, err
	}
	old := p.Str("owner_id")
	cx.exec("UPDATE projects SET owner_id=? WHERE id=?", uid, pid)
	cx.exec("DELETE FROM project_collaborators WHERE project_id=? AND user_id=?", pid, uid)
	cx.exec("INSERT OR IGNORE INTO project_collaborators(project_id,user_id,added_by,added_at) VALUES(?,?,?,?)", pid, old, cx.actor, cx.now)
	fanProject(cx.c, pid)
	cx.activity(0, pid, "project.owner_changed", map[string]any{"to": uid})
	cx.notify(Note{Kind: "project.ownership_received", To: []string{uid}, ProjectID: pid,
		Title: cx.userName(cx.actor) + " made you the Owner of " + p.Str("name"), Link: "/?project=" + strconv.FormatInt(pid, 10),
		RefKind: "project", RefID: strconv.FormatInt(pid, 10), RefLabel: p.Str("name")})
	return nil, nil
}

func cmdProjectReassign(cx *Cx, a Args) (any, error) {
	if err := cx.requireAdmin(); err != nil {
		return nil, err
	}
	pid, uid := a.Int("id"), a.Str("user_id")
	p := cx.q1("SELECT * FROM projects WHERE id=? AND deleted_at IS NULL", pid)
	if p == nil {
		return nil, notFound("Project")
	}
	owner := cx.userRow(p.Str("owner_id"))
	if owner != nil && owner.Int("active") == 1 && owner.Str("access") == "editor" {
		return nil, conflict("The Owner is still active, so only they can hand this project over")
	}
	if err := cx.editorUser(uid, "user_id"); err != nil {
		return nil, err
	}
	cx.exec("UPDATE projects SET owner_id=? WHERE id=?", uid, pid)
	cx.exec("DELETE FROM project_collaborators WHERE project_id=? AND user_id=?", pid, uid)
	fanProject(cx.c, pid)
	cx.adminLog("project.reassign_owner", "project "+strconv.FormatInt(pid, 10)+" to "+uid)
	cx.activity(0, pid, "project.owner_changed", map[string]any{"to": uid, "by_admin": true})
	link := "/?project=" + strconv.FormatInt(pid, 10)
	cx.notify(Note{Kind: "project.ownership_received", To: []string{uid}, ProjectID: pid, Title: "You are now the Owner of " + p.Str("name"), Link: link,
		RefKind: "project", RefID: strconv.FormatInt(pid, 10), RefLabel: p.Str("name")})
	var collab []string
	rows, _ := cx.c.Query("SELECT user_id FROM project_collaborators WHERE project_id=?", pid)
	for _, r := range rows {
		collab = append(collab, r.Str("user_id"))
	}
	if len(collab) > 0 {
		cx.notify(Note{Kind: "project.owner_reassigned", To: collab, ProjectID: pid, Title: p.Str("name") + " has a new Owner", Link: link,
			RefKind: "project", RefID: strconv.FormatInt(pid, 10), RefLabel: p.Str("name")})
	}
	return nil, nil
}

func cmdProjectArchive(cx *Cx, a Args, on bool) (any, error) {
	pid := a.Int("id")
	if _, err := cx.ownerProject(pid); err != nil {
		return nil, err
	}
	cx.exec("UPDATE projects SET archived=? WHERE id=?", btoi(on), pid)
	cx.touch("projects", pid)
	return nil, nil
}

func cmdProjectDelete(cx *Cx, a Args) (any, error) {
	pid := a.Int("id")
	if _, err := cx.ownerProject(pid); err != nil {
		return nil, err
	}
	cx.exec("UPDATE projects SET deleted_at=? WHERE id=?", cx.now, pid)
	fanProject(cx.c, pid)
	return nil, nil
}

func cmdProjectRestore(cx *Cx, a Args) (any, error) {
	pid := a.Int("id")
	p := cx.q1("SELECT * FROM projects WHERE id=? AND deleted_at IS NOT NULL", pid)
	if p == nil || (p.Str("owner_id") != cx.actor && !cx.u.Admin) {
		return nil, notFound("Project")
	}
	cx.exec("UPDATE projects SET deleted_at=NULL WHERE id=?", pid)
	fanProject(cx.c, pid)
	return nil, nil
}

func cmdStar(cx *Cx, a Args, on bool) (any, error) {
	pid := a.Int("id")
	if _, err := cx.visibleProject(pid); err != nil {
		return nil, err
	}
	if on {
		cx.exec("INSERT OR IGNORE INTO stars(user_id,project_id) VALUES(?,?)", cx.actor, pid)
	} else {
		cx.exec("DELETE FROM stars WHERE user_id=? AND project_id=?", cx.actor, pid)
	}
	cx.touchU("stars", strconv.FormatInt(pid, 10), cx.actor)
	return nil, nil
}

func cmdProjectLinkFolder(cx *Cx, a Args) (any, error) {
	pid := a.Int("id")
	if _, err := cx.memberProject(pid); err != nil {
		return nil, err
	}
	id, name, url := a.Str("drive_id"), a.Str("name"), a.Str("url")
	if id == "" || name == "" || !strings.HasPrefix(url, "https://") {
		return nil, bad("drive_id", "That doesn't look like a Drive folder")
	}
	cx.exec("UPDATE projects SET folder_drive_id=?,folder_name=?,folder_url=?,folder_by=? WHERE id=?", id, trunc(name, 200), url, cx.actor, pid)
	cx.touch("projects", pid)
	return nil, nil
}

func cmdProjectUnlinkFolder(cx *Cx, a Args) (any, error) {
	pid := a.Int("id")
	if _, err := cx.memberProject(pid); err != nil {
		return nil, err
	}
	cx.exec("UPDATE projects SET folder_drive_id=NULL,folder_name=NULL,folder_url=NULL,folder_by=NULL WHERE id=?", pid)
	cx.touch("projects", pid)
	return nil, nil
}

func cmdProjectSetFields(cx *Cx, a Args) (any, error) {
	pid := a.Int("id")
	if _, err := cx.memberProject(pid); err != nil {
		return nil, err
	}
	cx.exec("DELETE FROM project_fields WHERE project_id=?", pid)
	for i, f := range a.List("fields") {
		m, _ := f.(map[string]any)
		fid := Args(m).Int("field_id")
		if fid == 0 || cx.q1("SELECT 1 AS x FROM fields WHERE id=?", fid) == nil {
			continue
		}
		cx.exec("INSERT OR IGNORE INTO project_fields(project_id,field_id,pos,in_list) VALUES(?,?,?,?)", pid, fid, float64(i+1)*1000, btoi(Args(m).Bool("in_list")))
	}
	cx.touch("projects", pid)
	return nil, nil
}

func cmdProjectNotifyDetails(cx *Cx, a Args) (any, error) {
	pid := a.Int("id")
	if _, err := cx.ownerProject(pid); err != nil {
		return nil, err
	}
	cx.exec("UPDATE projects SET notify_details=? WHERE id=?", btoi(a.Bool("on")), pid)
	cx.touch("projects", pid)
	return nil, nil
}

// ---------- templates ----------

type tplTask struct {
	Title     string    `json:"title"`
	Desc      string    `json:"description,omitempty"`
	StartOff  *int      `json:"start_off,omitempty"`
	DueOff    *int      `json:"due_off,omitempty"`
	Milestone bool      `json:"milestone,omitempty"`
	Subtasks  []tplTask `json:"subtasks,omitempty"`
}
type tplSection struct {
	Name  string    `json:"name"`
	Tasks []tplTask `json:"tasks"`
}
type tplSpec struct {
	Sections    []tplSection      `json:"sections"`
	Fields      []int64           `json:"fields,omitempty"`
	Automations []json.RawMessage `json:"automations,omitempty"`
}

func cmdProjectSaveTemplate(cx *Cx, a Args) (any, error) {
	pid := a.Int("id")
	p, err := cx.ownerProject(pid)
	if err != nil {
		return nil, err
	}
	name := a.Str("name")
	if err := cx.requireLen("name", name, 1, 100); err != nil {
		return nil, err
	}
	ref := p.Str("start_date")
	if ref == "" {
		r := cx.q1(`SELECT MIN(MIN(COALESCE(t.start_date,'9999')),MIN(COALESCE(t.due_date,'9999'))) AS d FROM tasks t JOIN placements pl ON pl.task_id=t.id WHERE pl.project_id=? AND t.deleted_at IS NULL`, pid)
		if r != nil && r.Str("d") != "" && r.Str("d") != "9999" {
			ref = r.Str("d")
		} else {
			ref = today(cx.app.cfg.Loc)
		}
	}
	var build func(parent int64) []tplTask
	off := func(d string) *int {
		if d == "" {
			return nil
		}
		n := daysBetween(ref, d)
		return &n
	}
	var kids func(id int64) []tplTask
	kids = func(id int64) []tplTask {
		rows, _ := cx.c.Query("SELECT id,title,description,start_date,due_date,is_milestone FROM tasks WHERE parent_id=? AND deleted_at IS NULL ORDER BY pos", id)
		out := []tplTask{}
		for _, r := range rows {
			out = append(out, tplTask{Title: r.Str("title"), Desc: r.Str("description"), StartOff: off(r.Str("start_date")), DueOff: off(r.Str("due_date")),
				Milestone: r.Int("is_milestone") == 1, Subtasks: kids(r.Int("id"))})
		}
		return out
	}
	_ = build
	spec := tplSpec{}
	secs, _ := cx.c.Query("SELECT id,name FROM sections WHERE project_id=? ORDER BY pos", pid)
	for _, s := range secs {
		ts := tplSection{Name: s.Str("name"), Tasks: []tplTask{}}
		rows, _ := cx.c.Query(`SELECT t.id,t.title,t.description,t.start_date,t.due_date,t.is_milestone FROM placements pl JOIN tasks t ON t.id=pl.task_id
			WHERE pl.project_id=? AND pl.section_id=? AND t.deleted_at IS NULL ORDER BY pl.pos`, pid, s.Int("id"))
		for _, r := range rows {
			ts.Tasks = append(ts.Tasks, tplTask{Title: r.Str("title"), Desc: r.Str("description"), StartOff: off(r.Str("start_date")), DueOff: off(r.Str("due_date")),
				Milestone: r.Int("is_milestone") == 1, Subtasks: kids(r.Int("id"))})
		}
		spec.Sections = append(spec.Sections, ts)
	}
	fr, _ := cx.c.Query("SELECT field_id FROM project_fields WHERE project_id=? ORDER BY pos", pid)
	for _, f := range fr {
		spec.Fields = append(spec.Fields, f.Int("field_id"))
	}
	ar, _ := cx.c.Query("SELECT * FROM automations WHERE project_id=?", pid)
	for _, au := range ar {
		spec.Automations = append(spec.Automations, cx.exportAutomation(au))
	}
	b, _ := json.Marshal(spec)
	tid := cx.exec("INSERT INTO templates(name,description,spec,created_by,created_at) VALUES(?,?,?,?,?)", name, a.Raw("description"), string(b), cx.actor, cx.now)
	cx.touch("templates", tid)
	return map[string]any{"template_id": tid}, nil
}

func (cx *Cx) instantiateTemplate(pid int64, specJSON, start string) error {
	var spec tplSpec
	if err := json.Unmarshal([]byte(specJSON), &spec); err != nil {
		return conflict("That template is damaged")
	}
	if start == "" {
		start = today(cx.app.cfg.Loc)
		cx.exec("UPDATE projects SET start_date=? WHERE id=?", start, pid)
	}
	def := cx.q1("SELECT id FROM statuses WHERE is_default=1")
	var mk func(t tplTask, parent, sec int64, pos float64) int64
	mk = func(t tplTask, parent, sec int64, pos float64) int64 {
		var sd, dd any
		if t.StartOff != nil {
			sd = addDays(start, *t.StartOff)
		}
		if t.DueOff != nil {
			dd = addDays(start, *t.DueOff)
		}
		var par any
		if parent != 0 {
			par = parent
		}
		id := cx.exec(`INSERT INTO tasks(title,description,status_id,creator_id,start_date,due_date,is_milestone,parent_id,pos,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
			t.Title, t.Desc, def.Int("id"), cx.actor, sd, dd, btoi(t.Milestone), par, pos, cx.now, cx.now)
		cx.touch("tasks", id)
		if parent == 0 {
			cx.exec("INSERT INTO placements(task_id,project_id,section_id,pos) VALUES(?,?,?,?)", id, pid, sec, pos)
			cx.touchS("placements", strconv.FormatInt(id, 10)+":"+strconv.FormatInt(pid, 10))
		}
		for i, s := range t.Subtasks {
			mk(s, id, sec, float64(i+1)*1000)
		}
		return id
	}
	for i, s := range spec.Sections {
		sid := cx.exec("INSERT INTO sections(project_id,name,pos) VALUES(?,?,?)", pid, s.Name, float64((i+1)*1000))
		cx.touch("sections", sid)
		for j, t := range s.Tasks {
			mk(t, 0, sid, float64((j+1)*1000))
		}
	}
	if len(spec.Sections) == 0 {
		sid := cx.exec("INSERT INTO sections(project_id,name,pos) VALUES(?,?,?)", pid, "To do", 1000.0)
		cx.touch("sections", sid)
	}
	for i, f := range spec.Fields {
		if cx.q1("SELECT 1 AS x FROM fields WHERE id=?", f) != nil {
			cx.exec("INSERT OR IGNORE INTO project_fields(project_id,field_id,pos,in_list) VALUES(?,?,?,1)", pid, f, float64(i+1)*1000)
		}
	}
	for _, body := range spec.Automations {
		cx.importAutomationBody(pid, body, "")
	}
	return nil
}

// ---------- sections ----------

func cmdSectionCreate(cx *Cx, a Args) (any, error) {
	pid := a.Int("project_id")
	if _, err := cx.memberProject(pid); err != nil {
		return nil, err
	}
	name := a.Str("name")
	if err := cx.requireLen("name", name, 1, 60); err != nil {
		return nil, err
	}
	if cx.q1("SELECT 1 AS x FROM sections WHERE project_id=? AND lower(name)=lower(?)", pid, name) != nil {
		return nil, bad("name", "This project already has a section with that name")
	}
	pos := positionIn(func() []sib {
		rows, _ := cx.c.Query("SELECT id,pos FROM sections WHERE project_id=? ORDER BY pos", pid)
		return sibsFrom(rows, "id")
	}, func(id int64, p float64) {
		cx.exec("UPDATE sections SET pos=? WHERE id=?", p, id)
		cx.touch("sections", id)
	}, a.Int("before"), a.Int("after"))
	id := cx.exec("INSERT INTO sections(project_id,name,pos) VALUES(?,?,?)", pid, name, pos)
	cx.touch("sections", id)
	return map[string]any{"id": id}, nil
}

func (cx *Cx) sectionFor(id int64) (Row, error) {
	s := cx.q1("SELECT * FROM sections WHERE id=?", id)
	if s == nil {
		return nil, notFound("Section")
	}
	if _, err := cx.memberProject(s.Int("project_id")); err != nil {
		return nil, err
	}
	return s, nil
}

func cmdSectionRename(cx *Cx, a Args) (any, error) {
	s, err := cx.sectionFor(a.Int("id"))
	if err != nil {
		return nil, err
	}
	name := a.Str("name")
	if err := cx.requireLen("name", name, 1, 60); err != nil {
		return nil, err
	}
	if cx.q1("SELECT 1 AS x FROM sections WHERE project_id=? AND lower(name)=lower(?) AND id<>?", s.Int("project_id"), name, s.Int("id")) != nil {
		return nil, bad("name", "This project already has a section with that name")
	}
	cx.exec("UPDATE sections SET name=? WHERE id=?", name, s.Int("id"))
	cx.touch("sections", s.Int("id"))
	return nil, nil
}

func cmdSectionMove(cx *Cx, a Args) (any, error) {
	s, err := cx.sectionFor(a.Int("id"))
	if err != nil {
		return nil, err
	}
	pid, id := s.Int("project_id"), s.Int("id")
	pos := positionIn(func() []sib {
		rows, _ := cx.c.Query("SELECT id,pos FROM sections WHERE project_id=? AND id<>? ORDER BY pos", pid, id)
		return sibsFrom(rows, "id")
	}, func(i int64, p float64) {
		cx.exec("UPDATE sections SET pos=? WHERE id=?", p, i)
		cx.touch("sections", i)
	}, a.Int("before"), a.Int("after"))
	cx.exec("UPDATE sections SET pos=? WHERE id=?", pos, id)
	cx.touch("sections", id)
	return nil, nil
}

func cmdSectionDelete(cx *Cx, a Args) (any, error) {
	s, err := cx.sectionFor(a.Int("id"))
	if err != nil {
		return nil, err
	}
	pid, id := s.Int("project_id"), s.Int("id")
	if cx.q1("SELECT COUNT(*) AS n FROM sections WHERE project_id=?", pid).Int("n") <= 1 {
		return nil, conflict("A project needs at least one section")
	}
	n := cx.q1("SELECT COUNT(*) AS n FROM placements WHERE project_id=? AND section_id=?", pid, id).Int("n")
	if n > 0 {
		to := a.Int("move_to")
		if to == 0 || to == id || cx.q1("SELECT 1 AS x FROM sections WHERE id=? AND project_id=?", to, pid) == nil {
			return nil, &CmdErr{409, "conflict", "Choose a section to move its tasks into", map[string]any{"tasks": n}}
		}
		rows, _ := cx.c.Query("SELECT task_id FROM placements WHERE project_id=? AND section_id=? ORDER BY pos", pid, id)
		last := cx.q1("SELECT COALESCE(MAX(pos),0) AS m FROM placements WHERE project_id=? AND section_id=?", pid, to).Num("m")
		for i, r := range rows {
			cx.exec("UPDATE placements SET section_id=?,pos=? WHERE task_id=? AND project_id=?", to, last+float64(i+1)*1000, r.Int("task_id"), pid)
			cx.touchS("placements", strconv.FormatInt(r.Int("task_id"), 10)+":"+strconv.FormatInt(pid, 10))
		}
	}
	cx.exec("DELETE FROM sections WHERE id=?", id)
	cx.touch("sections", id)
	return nil, nil
}
