package main

// Per-User, Admin, link and attachment commands (docs/05 sections 3.5, 3.7, 3.8).

import (
	"encoding/json"
	"regexp"
	"strings"
)

var prefKeyRe = regexp.MustCompile(`^[a-z0-9_.]{1,40}$`)

func init() {
	reg("mysection.create", cmdMySecCreate)
	reg("mysection.rename", cmdMySecRename)
	reg("mysection.move", cmdMySecMove)
	reg("mysection.delete", cmdMySecDelete)
	reg("myslot.set", cmdMySlotSet)
	reg("filter.save", cmdFilterSave)
	reg("filter.delete", cmdFilterDelete)
	regPersonal("pref.set", cmdPrefSet)
	regPersonal("dashboard.save", cmdDashSave)
	reg("dashboard.copy_from", cmdDashCopy)

	reg("link.add_file", cmdLinkAdd)
	reg("link.remove_file", cmdLinkRemove)
	reg("attachment.delete", cmdAttachDelete)
	reg("attachment.admin_remove", cmdAttachAdminRemove)

	reg("admin.add", func(cx *Cx, a Args) (any, error) { return cmdAdmin(cx, a, true) })
	reg("admin.remove_local_user", cmdRemoveLocalUser)
	reg("admin.remove", func(cx *Cx, a Args) (any, error) { return cmdAdmin(cx, a, false) })
	reg("status.create", cmdStatusCreate)
	reg("status.update", cmdStatusUpdate)
	reg("status.move", cmdStatusMove)
	reg("status.retire", cmdStatusRetire)
	reg("status.set_default", cmdStatusDefault)
	reg("field.create", cmdFieldCreate)
	reg("field.update", cmdFieldUpdate)
	reg("field.move", cmdFieldMove)
	reg("field.retire", cmdFieldRetire)
	reg("template.update", cmdTemplateUpdate)
	reg("template.delete", cmdTemplateDelete)
	reg("settings.set", cmdSettingsSet)
	reg("user.set_active", cmdUserActive)
	reg("trash.purge", cmdTrashPurge)
}

// ---------- My Tasks ----------

func (cx *Cx) mySection(id int64) (Row, error) {
	s := cx.q1("SELECT * FROM my_sections WHERE id=? AND user_id=?", id, cx.actor)
	if s == nil {
		return nil, notFound("Section")
	}
	return s, nil
}

func (cx *Cx) mySecPos(before, after, self int64) float64 {
	return positionIn(func() []sib {
		rows, _ := cx.c.Query("SELECT id,pos FROM my_sections WHERE user_id=? AND id<>? ORDER BY pos", cx.actor, self)
		return sibsFrom(rows, "id")
	}, func(i int64, p float64) {
		cx.exec("UPDATE my_sections SET pos=? WHERE id=?", p, i)
		cx.touchU("my_sections", sk(i), cx.actor)
	}, before, after)
}

func cmdMySecCreate(cx *Cx, a Args) (any, error) {
	name := a.Str("name")
	if err := cx.requireLen("name", name, 1, 60); err != nil {
		return nil, err
	}
	if cx.q1("SELECT 1 AS x FROM my_sections WHERE user_id=? AND lower(name)=lower(?)", cx.actor, name) != nil {
		return nil, bad("name", "You already have a section with that name")
	}
	pos := cx.mySecPos(a.Int("before"), a.Int("after"), 0)
	id := cx.exec("INSERT INTO my_sections(user_id,name,pos,is_inbox) VALUES(?,?,?,0)", cx.actor, name, pos)
	cx.touchU("my_sections", sk(id), cx.actor)
	return map[string]any{"id": id}, nil
}

func cmdMySecRename(cx *Cx, a Args) (any, error) {
	s, err := cx.mySection(a.Int("id"))
	if err != nil {
		return nil, err
	}
	name := a.Str("name")
	if err := cx.requireLen("name", name, 1, 60); err != nil {
		return nil, err
	}
	if cx.q1("SELECT 1 AS x FROM my_sections WHERE user_id=? AND lower(name)=lower(?) AND id<>?", cx.actor, name, s.Int("id")) != nil {
		return nil, bad("name", "You already have a section with that name")
	}
	cx.exec("UPDATE my_sections SET name=? WHERE id=?", name, s.Int("id"))
	cx.touchU("my_sections", sk(s.Int("id")), cx.actor)
	return nil, nil
}

func cmdMySecMove(cx *Cx, a Args) (any, error) {
	s, err := cx.mySection(a.Int("id"))
	if err != nil {
		return nil, err
	}
	pos := cx.mySecPos(a.Int("before"), a.Int("after"), s.Int("id"))
	cx.exec("UPDATE my_sections SET pos=? WHERE id=?", pos, s.Int("id"))
	cx.touchU("my_sections", sk(s.Int("id")), cx.actor)
	return nil, nil
}

func cmdMySecDelete(cx *Cx, a Args) (any, error) {
	s, err := cx.mySection(a.Int("id"))
	if err != nil {
		return nil, err
	}
	if s.Int("is_inbox") == 1 {
		return nil, conflict("'Recently assigned' can't be deleted")
	}
	// tasks fall back to the inbox section (they simply lose their slot)
	rows, _ := cx.c.Query("SELECT task_id FROM my_slots WHERE user_id=? AND my_section_id=?", cx.actor, s.Int("id"))
	for _, r := range rows {
		cx.exec("DELETE FROM my_slots WHERE user_id=? AND task_id=?", cx.actor, r.Int("task_id"))
		cx.touchU("my_slots", sk(r.Int("task_id")), cx.actor)
	}
	cx.exec("DELETE FROM my_sections WHERE id=?", s.Int("id"))
	cx.touchU("my_sections", sk(s.Int("id")), cx.actor)
	return nil, nil
}

func cmdMySlotSet(cx *Cx, a Args) (any, error) {
	tid := a.Int("task_id")
	if view, _ := cx.taskPerm(tid); !view {
		return nil, notFound("Task")
	}
	s, err := cx.mySection(a.Int("my_section_id"))
	if err != nil {
		return nil, err
	}
	cx.putMySlot(cx.actor, tid, s.Int("id"), a.Int("before"), a.Int("after"))
	return nil, nil
}

// mySectionOf is the My Tasks section a person has a task in; a task with no slot sits in their inbox ("Recently assigned").
func (cx *Cx) mySectionOf(uid string, tid int64) int64 {
	if r := cx.q1("SELECT my_section_id FROM my_slots WHERE user_id=? AND task_id=?", uid, tid); r != nil {
		if cx.q1("SELECT 1 AS x FROM my_sections WHERE id=? AND user_id=?", r.Int("my_section_id"), uid) != nil {
			return r.Int("my_section_id")
		}
	}
	if r := cx.q1("SELECT id FROM my_sections WHERE user_id=? AND is_inbox=1 ORDER BY pos LIMIT 1", uid); r != nil {
		return r.Int("id")
	}
	if r := cx.q1("SELECT id FROM my_sections WHERE user_id=? ORDER BY pos LIMIT 1", uid); r != nil {
		return r.Int("id")
	}
	return 0
}

// putMySlot places a task in one of a person's My Tasks sections (the caller has checked the section is theirs and that they
// can see the task) and announces the move to automations. Used by dragging on My Tasks and by the "Move to my section" action.
func (cx *Cx) putMySlot(uid string, tid, sid, before, after int64) {
	from := cx.mySectionOf(uid, tid)
	pos := positionIn(func() []sib {
		rows, _ := cx.c.Query("SELECT task_id AS id,pos FROM my_slots WHERE user_id=? AND my_section_id=? AND task_id<>? ORDER BY pos", uid, sid, tid)
		return sibsFrom(rows, "id")
	}, func(i int64, p float64) {
		cx.exec("UPDATE my_slots SET pos=? WHERE user_id=? AND task_id=?", p, uid, i)
		cx.touchU("my_slots", sk(i), uid)
	}, before, after)
	cx.exec("INSERT INTO my_slots(user_id,task_id,my_section_id,pos) VALUES(?,?,?,?) ON CONFLICT(user_id,task_id) DO UPDATE SET my_section_id=excluded.my_section_id,pos=excluded.pos",
		uid, tid, sid, pos)
	cx.touchU("my_slots", sk(tid), uid)
	if from != sid { // ProjectID 0 + slot_user mark this as a My Tasks move: only that person's My automations hear it
		cx.emit(Event{Type: "task.moved_to_section", TaskID: tid, ProjectID: 0, Data: map[string]any{"section_id": sid, "from": from, "slot_user": uid}})
	}
}

func cmdFilterSave(cx *Cx, a Args) (any, error) {
	pid := a.Int("project_id") // 0 = saved from My Tasks
	if pid != 0 {
		if _, err := cx.visibleProject(pid); err != nil {
			return nil, err
		}
	}
	name := a.Str("name")
	if err := cx.requireLen("name", name, 1, 60); err != nil {
		return nil, err
	}
	b, _ := json.Marshal(a["spec"])
	if len(b) > 10000 || len(b) < 2 {
		return nil, bad("spec", "That filter is empty or too large")
	}
	if id := a.Int("id"); id != 0 {
		if cx.q1("SELECT 1 AS x FROM saved_filters WHERE id=? AND user_id=?", id, cx.actor) == nil {
			return nil, notFound("Filter")
		}
		cx.exec("UPDATE saved_filters SET name=?,spec=? WHERE id=?", name, string(b), id)
		cx.touchU("saved_filters", sk(id), cx.actor)
		return map[string]any{"id": id}, nil
	}
	id := cx.exec("INSERT INTO saved_filters(user_id,project_id,name,spec) VALUES(?,?,?,?)", cx.actor, pid, name, string(b))
	cx.touchU("saved_filters", sk(id), cx.actor)
	return map[string]any{"id": id}, nil
}

func cmdFilterDelete(cx *Cx, a Args) (any, error) {
	id := a.Int("id")
	if cx.q1("SELECT 1 AS x FROM saved_filters WHERE id=? AND user_id=?", id, cx.actor) == nil {
		return nil, notFound("Filter")
	}
	cx.exec("DELETE FROM saved_filters WHERE id=?", id)
	cx.touchU("saved_filters", sk(id), cx.actor)
	return nil, nil
}

func cmdPrefSet(cx *Cx, a Args) (any, error) {
	k := a.Str("key")
	if !prefKeyRe.MatchString(k) || k == "notif_levels" {
		return nil, bad("key", "Unknown preference")
	}
	if a["value"] == nil {
		cx.exec("DELETE FROM prefs WHERE user_id=? AND key=?", cx.actor, k)
	} else {
		b, _ := json.Marshal(a["value"])
		if len(b) > 10000 {
			return nil, bad("value", "That setting is too large")
		}
		cx.exec("INSERT INTO prefs(user_id,key,value) VALUES(?,?,?) ON CONFLICT(user_id,key) DO UPDATE SET value=excluded.value", cx.actor, k, string(b))
	}
	cx.touchU("prefs", k, cx.actor)
	return nil, nil
}

func cmdDashSave(cx *Cx, a Args) (any, error) {
	b, _ := json.Marshal(a["layout"])
	if len(b) > 50000 || len(b) < 2 {
		return nil, bad("layout", "That dashboard layout is empty or too large")
	}
	cx.exec("INSERT INTO dashboard_layouts(user_id,json) VALUES(?,?) ON CONFLICT(user_id) DO UPDATE SET json=excluded.json", cx.actor, string(b))
	cx.touchU("dashboard", "dashboard", cx.actor)
	return nil, nil
}

func cmdDashCopy(cx *Cx, a Args) (any, error) {
	from := a.Str("user_id")
	if cx.userRow(from) == nil || from == cx.actor {
		return nil, bad("user_id", "Choose someone else")
	}
	if r := cx.q1("SELECT json FROM dashboard_layouts WHERE user_id=?", from); r != nil {
		cx.exec("INSERT INTO dashboard_layouts(user_id,json) VALUES(?,?) ON CONFLICT(user_id) DO UPDATE SET json=excluded.json", cx.actor, r.Str("json"))
		cx.touchU("dashboard", "dashboard", cx.actor)
	}
	secs, _ := cx.c.Query("SELECT * FROM my_sections WHERE user_id=? AND is_inbox=0 ORDER BY pos", from)
	for _, s := range secs {
		if cx.q1("SELECT 1 AS x FROM my_sections WHERE user_id=? AND lower(name)=lower(?)", cx.actor, s.Str("name")) != nil {
			continue
		}
		pos := cx.q1("SELECT COALESCE(MAX(pos),0)+1000 AS p FROM my_sections WHERE user_id=?", cx.actor).Num("p")
		id := cx.exec("INSERT INTO my_sections(user_id,name,pos,is_inbox) VALUES(?,?,?,0)", cx.actor, s.Str("name"), pos)
		cx.touchU("my_sections", sk(id), cx.actor)
	}
	fl, _ := cx.c.Query("SELECT * FROM saved_filters WHERE user_id=?", from)
	for _, f := range fl {
		if _, err := cx.visibleProject(f.Int("project_id")); err != nil {
			continue
		}
		id := cx.exec("INSERT INTO saved_filters(user_id,project_id,name,spec) VALUES(?,?,?,?)", cx.actor, f.Int("project_id"), f.Str("name"), f.Str("spec"))
		cx.touchU("saved_filters", sk(id), cx.actor)
	}
	return nil, nil
}

// ---------- links and attachments ----------

func cmdLinkAdd(cx *Cx, a Args) (any, error) {
	tid, nid := a.Int("task_id"), a.Int("note_id") // on a task, or on a project note (note_id wins)
	if nid != 0 {
		tid = 0
	}
	if err := cx.mayAttach(tid, nid); err != nil {
		return nil, err
	}
	did, name, url := a.Str("drive_id"), a.Str("name"), a.Str("url")
	if did == "" || name == "" || !strings.HasPrefix(url, "https://") {
		return nil, bad("drive_id", "That doesn't look like a Drive file")
	}
	if r := cx.q1("SELECT id FROM linked_files WHERE task_id=? AND note_id=? AND drive_id=?", tid, nid, did); r != nil {
		return map[string]any{"id": r.Int("id")}, nil
	}
	var icon any
	if s := a.Str("icon_url"); strings.HasPrefix(s, "https://") {
		icon = s
	}
	id := cx.exec("INSERT INTO linked_files(task_id,note_id,drive_id,name,mime,url,icon_url,added_by,added_at) VALUES(?,?,?,?,?,?,?,?,?)", tid, nid, did, trunc(name, 200), trunc(a.Str("mime"), 100), url, icon, cx.actor, cx.now)
	cx.touch("linked_files", id)
	if tid != 0 {
		cx.activity(tid, cx.anyProject(tid), "file.linked", map[string]any{"name": name})
		cx.emit(Event{Type: "file.linked", TaskID: tid, ProjectID: cx.anyProject(tid)})
	}
	return map[string]any{"id": id}, nil
}

func cmdLinkRemove(cx *Cx, a Args) (any, error) {
	l := cx.q1("SELECT * FROM linked_files WHERE id=?", a.Int("id"))
	if l == nil {
		return nil, notFound("File")
	}
	if err := cx.mayAttach(l.Int("task_id"), l.Int("note_id")); err != nil {
		return nil, err
	}
	cx.exec("DELETE FROM linked_files WHERE id=?", l.Int("id"))
	cx.touch("linked_files", l.Int("id"))
	return nil, nil
}

func (cx *Cx) mayRemoveAttachment(at Row) bool {
	if at.Int("task_id") == 0 { // a project note's file: whoever may edit notes in that Project
		n := cx.q1("SELECT project_id FROM project_notes WHERE id=?", at.Int("note_id"))
		if n == nil {
			return false
		}
		_, err := cx.memberProject(n.Int("project_id"))
		return err == nil
	}
	if at.Str("user_id") == cx.actor || cx.u.Admin {
		return true
	}
	for _, p := range cx.taskProjects(at.Int("task_id")) {
		if cx.isMember(p, cx.actor) {
			return true
		}
	}
	return false
}

func cmdAttachDelete(cx *Cx, a Args) (any, error) {
	at := cx.q1("SELECT * FROM attachments WHERE id=? AND removed_at IS NULL", a.Int("id"))
	if at == nil {
		return nil, notFound("File")
	}
	if at.Int("task_id") == 0 {
		if !cx.noteFileVisible(at.Int("note_id")) {
			return nil, notFound("File")
		}
	} else if view, _ := cx.taskPerm(at.Int("task_id")); !view {
		return nil, notFound("File")
	}
	if !cx.mayRemoveAttachment(at) {
		return nil, forbid("Only the uploader, a project collaborator or an Admin can remove this file")
	}
	cx.rmFiles = append(cx.rmFiles, at.Str("stored"))
	cx.exec("DELETE FROM attachments WHERE id=?", at.Int("id"))
	cx.touch("attachments", at.Int("id"))
	if at.Int("task_id") != 0 {
		cx.activity(at.Int("task_id"), cx.anyProject(at.Int("task_id")), "file.removed", map[string]any{"name": at.Str("filename")})
	}
	return nil, nil
}

func cmdAttachAdminRemove(cx *Cx, a Args) (any, error) {
	if err := cx.requireAdmin(); err != nil {
		return nil, err
	}
	at := cx.q1("SELECT * FROM attachments WHERE id=? AND removed_at IS NULL", a.Int("id"))
	if at == nil {
		return nil, notFound("File")
	}
	cx.rmFiles = append(cx.rmFiles, at.Str("stored"))
	cx.exec("UPDATE attachments SET removed_at=?,removed_by=?,removed_note=? WHERE id=?", cx.now, cx.actor, trunc(a.Raw("note"), 300), at.Int("id"))
	cx.touch("attachments", at.Int("id"))
	cx.adminLog("attachment.admin_remove", at.Str("filename"))
	return nil, nil
}

// ---------- Admin ----------

func cmdAdmin(cx *Cx, a Args, add bool) (any, error) {
	if err := cx.requireAdmin(); err != nil {
		return nil, err
	}
	uid := a.Str("user_id")
	if cx.userRow(uid) == nil {
		return nil, bad("user_id", "That person hasn't signed in yet")
	}
	if add {
		cx.exec("INSERT OR IGNORE INTO admins(user_id) VALUES(?)", uid)
		cx.adminLog("admin.add", uid)
	} else {
		if cx.app.cfg.AdminIDs[uid] {
			return nil, conflict("This Admin is set in the server settings and can't be removed here")
		}
		n := cx.q1("SELECT COUNT(*) AS n FROM admins").Int("n") + int64(len(cx.app.cfg.AdminIDs))
		if n <= 1 {
			return nil, conflict("There must be at least one Admin")
		}
		cx.exec("DELETE FROM admins WHERE user_id=?", uid)
		cx.adminLog("admin.remove", uid)
	}
	touch(cx.c, "users", uid, "")
	cx.touchU("me", "me", uid)
	cx.touch("users", 0)
	cx.touchS("users", uid)
	return nil, nil
}

func (cx *Cx) statusPos(before, after, self int64) float64 {
	return positionIn(func() []sib {
		rows, _ := cx.c.Query("SELECT id,pos FROM statuses WHERE id<>? ORDER BY pos", self)
		return sibsFrom(rows, "id")
	}, func(i int64, p float64) {
		cx.exec("UPDATE statuses SET pos=? WHERE id=?", p, i)
		cx.touch("statuses", i)
	}, before, after)
}

func cmdStatusCreate(cx *Cx, a Args) (any, error) {
	if err := cx.requireAdmin(); err != nil {
		return nil, err
	}
	name, col, typ := a.Str("name"), a.Str("colour"), a.Str("type")
	if err := cx.requireLen("name", name, 1, 40); err != nil {
		return nil, err
	}
	if !validColour(col) {
		return nil, bad("colour", "Unknown colour")
	}
	if typ != "open" && typ != "waiting" && typ != "done" {
		return nil, bad("type", "Choose open, waiting or done")
	}
	if cx.q1("SELECT 1 AS x FROM statuses WHERE lower(name)=lower(?)", name) != nil {
		return nil, bad("name", "There's already a status with that name")
	}
	pos := cx.statusPos(0, 0, 0)
	id := cx.exec("INSERT INTO statuses(name,colour,type,pos) VALUES(?,?,?,?)", name, col, typ, pos)
	cx.touch("statuses", id)
	cx.adminLog("status.create", name)
	return map[string]any{"id": id}, nil
}

func cmdStatusUpdate(cx *Cx, a Args) (any, error) {
	if err := cx.requireAdmin(); err != nil {
		return nil, err
	}
	id := a.Int("id")
	s := cx.q1("SELECT * FROM statuses WHERE id=?", id)
	if s == nil {
		return nil, notFound("Status")
	}
	if a.Has("name") {
		n := a.Str("name")
		if err := cx.requireLen("name", n, 1, 40); err != nil {
			return nil, err
		}
		if cx.q1("SELECT 1 AS x FROM statuses WHERE lower(name)=lower(?) AND id<>?", n, id) != nil {
			return nil, bad("name", "There's already a status with that name")
		}
		cx.exec("UPDATE statuses SET name=? WHERE id=?", n, id)
	}
	if a.Has("colour") {
		if !validColour(a.Str("colour")) {
			return nil, bad("colour", "Unknown colour")
		}
		cx.exec("UPDATE statuses SET colour=? WHERE id=?", a.Str("colour"), id)
	}
	if a.Has("type") && a.Str("type") != s.Str("type") {
		t := a.Str("type")
		if t != "open" && t != "waiting" && t != "done" {
			return nil, bad("type", "Choose open, waiting or done")
		}
		if s.Int("is_default") == 1 && t != "open" {
			return nil, conflict("The default status must be an open one")
		}
		if (s.Str("type") == "done" || s.Str("type") == "open") &&
			cx.q1("SELECT COUNT(*) AS n FROM statuses WHERE type=? AND retired=0 AND id<>?", s.Str("type"), id).Int("n") == 0 {
			return nil, conflict("There must be at least one " + s.Str("type") + " status")
		}
		cx.exec("UPDATE statuses SET type=? WHERE id=?", t, id)
		fanTasks(cx.c, "SELECT id FROM tasks WHERE status_id=?", id)
	}
	cx.touch("statuses", id)
	cx.adminLog("status.update", s.Str("name"))
	return nil, nil
}

func cmdStatusMove(cx *Cx, a Args) (any, error) {
	if err := cx.requireAdmin(); err != nil {
		return nil, err
	}
	id := a.Int("id")
	pos := cx.statusPos(a.Int("before"), a.Int("after"), id)
	cx.exec("UPDATE statuses SET pos=? WHERE id=?", pos, id)
	cx.touch("statuses", id)
	return nil, nil
}

func cmdStatusRetire(cx *Cx, a Args) (any, error) {
	if err := cx.requireAdmin(); err != nil {
		return nil, err
	}
	id := a.Int("id")
	s := cx.q1("SELECT * FROM statuses WHERE id=?", id)
	if s == nil {
		return nil, notFound("Status")
	}
	on := !a.Has("retired") || a.Bool("retired")
	if on {
		if s.Int("is_default") == 1 {
			return nil, conflict("Choose another default status first")
		}
		if (s.Str("type") == "done" || s.Str("type") == "open") &&
			cx.q1("SELECT COUNT(*) AS n FROM statuses WHERE type=? AND retired=0 AND id<>?", s.Str("type"), id).Int("n") == 0 {
			return nil, conflict("There must be at least one " + s.Str("type") + " status")
		}
	}
	cx.exec("UPDATE statuses SET retired=? WHERE id=?", btoi(on), id)
	cx.touch("statuses", id)
	cx.adminLog("status.retire", s.Str("name"))
	return nil, nil
}

func cmdStatusDefault(cx *Cx, a Args) (any, error) {
	if err := cx.requireAdmin(); err != nil {
		return nil, err
	}
	id := a.Int("id")
	s := cx.q1("SELECT * FROM statuses WHERE id=? AND retired=0", id)
	if s == nil || s.Str("type") != "open" {
		return nil, bad("id", "The default must be an open status")
	}
	old := cx.q1("SELECT id FROM statuses WHERE is_default=1")
	cx.exec("UPDATE statuses SET is_default=0")
	cx.exec("UPDATE statuses SET is_default=1 WHERE id=?", id)
	if old != nil {
		cx.touch("statuses", old.Int("id"))
	}
	cx.touch("statuses", id)
	return nil, nil
}

type fieldOpt struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Colour string `json:"colour,omitempty"`
}

func normaliseOptions(v any) (string, error) {
	l, _ := v.([]any)
	out := []fieldOpt{}
	seen := map[string]bool{}
	for _, x := range l {
		m, _ := x.(map[string]any)
		name := strings.TrimSpace(pStr(m, "name"))
		if name == "" || len([]rune(name)) > 40 {
			return "", bad("options", "Each option needs a name up to 40 characters")
		}
		id := pStr(m, "id")
		if id == "" || seen[id] {
			id = randHex(4)
		}
		seen[id] = true
		col := pStr(m, "colour")
		if col != "" && !validColour(col) {
			col = ""
		}
		out = append(out, fieldOpt{id, name, col})
	}
	if len(out) > 50 {
		return "", bad("options", "At most 50 options")
	}
	b, _ := json.Marshal(out)
	return string(b), nil
}

func cmdFieldCreate(cx *Cx, a Args) (any, error) {
	if err := cx.requireAdmin(); err != nil {
		return nil, err
	}
	name, typ := a.Str("name"), a.Str("type")
	if err := cx.requireLen("name", name, 1, 40); err != nil {
		return nil, err
	}
	if !inStrs([]string{"text", "number", "date", "dropdown", "multi", "person"}, typ) {
		return nil, bad("type", "Unknown field type")
	}
	if cx.q1("SELECT 1 AS x FROM fields WHERE lower(name)=lower(?)", name) != nil {
		return nil, bad("name", "There's already a field with that name")
	}
	opts := "[]"
	if typ == "dropdown" || typ == "multi" {
		var err error
		if opts, err = normaliseOptions(a["options"]); err != nil {
			return nil, err
		}
	}
	pos := cx.q1("SELECT COALESCE(MAX(pos),0)+1000 AS p FROM fields").Num("p")
	id := cx.exec("INSERT INTO fields(name,type,options,pos) VALUES(?,?,?,?)", name, typ, opts, pos)
	cx.touch("fields", id)
	cx.adminLog("field.create", name)
	return map[string]any{"id": id}, nil
}

func cmdFieldUpdate(cx *Cx, a Args) (any, error) {
	if err := cx.requireAdmin(); err != nil {
		return nil, err
	}
	id := a.Int("id")
	f := cx.q1("SELECT * FROM fields WHERE id=?", id)
	if f == nil {
		return nil, notFound("Field")
	}
	if a.Has("name") {
		n := a.Str("name")
		if err := cx.requireLen("name", n, 1, 40); err != nil {
			return nil, err
		}
		if cx.q1("SELECT 1 AS x FROM fields WHERE lower(name)=lower(?) AND id<>?", n, id) != nil {
			return nil, bad("name", "There's already a field with that name")
		}
		cx.exec("UPDATE fields SET name=? WHERE id=?", n, id)
	}
	if a.Has("options") && (f.Str("type") == "dropdown" || f.Str("type") == "multi") {
		o, err := normaliseOptions(a["options"])
		if err != nil {
			return nil, err
		}
		cx.exec("UPDATE fields SET options=? WHERE id=?", o, id)
	}
	cx.touch("fields", id)
	cx.adminLog("field.update", f.Str("name"))
	return nil, nil
}

func cmdFieldMove(cx *Cx, a Args) (any, error) {
	if err := cx.requireAdmin(); err != nil {
		return nil, err
	}
	id := a.Int("id")
	pos := positionIn(func() []sib {
		rows, _ := cx.c.Query("SELECT id,pos FROM fields WHERE id<>? ORDER BY pos", id)
		return sibsFrom(rows, "id")
	}, func(i int64, p float64) { cx.exec("UPDATE fields SET pos=? WHERE id=?", p, i); cx.touch("fields", i) }, a.Int("before"), a.Int("after"))
	cx.exec("UPDATE fields SET pos=? WHERE id=?", pos, id)
	cx.touch("fields", id)
	return nil, nil
}

func cmdFieldRetire(cx *Cx, a Args) (any, error) {
	if err := cx.requireAdmin(); err != nil {
		return nil, err
	}
	id := a.Int("id")
	f := cx.q1("SELECT * FROM fields WHERE id=?", id)
	if f == nil {
		return nil, notFound("Field")
	}
	on := !a.Has("retired") || a.Bool("retired")
	if f.Str("name") == "Priority" && on {
		return nil, conflict("Priority is a built-in field and can't be retired")
	}
	cx.exec("UPDATE fields SET retired=? WHERE id=?", btoi(on), id)
	cx.touch("fields", id)
	cx.adminLog("field.retire", f.Str("name"))
	return nil, nil
}

func cmdTemplateUpdate(cx *Cx, a Args) (any, error) {
	r, err := cx.ownedRow("templates", a.Int("id"), "Template")
	if err != nil {
		return nil, err
	}
	if a.Has("name") {
		if err := cx.requireLen("name", a.Str("name"), 1, 100); err != nil {
			return nil, err
		}
		cx.exec("UPDATE templates SET name=? WHERE id=?", a.Str("name"), r.Int("id"))
	}
	if a.Has("description") {
		cx.exec("UPDATE templates SET description=? WHERE id=?", a.Raw("description"), r.Int("id"))
	}
	if a.Has("spec") { // edit the sections, tasks and offsets a Project made from this template starts with
		b, _ := json.Marshal(a["spec"])
		var sp tplSpec
		if err := json.Unmarshal(b, &sp); err != nil {
			return nil, bad("spec", "That template isn't valid")
		}
		if len(sp.Sections) == 0 || len(sp.Sections) > 50 {
			return nil, bad("spec", "A template needs 1 to 50 sections")
		}
		total := 0
		var check func(ts []tplTask) error
		check = func(ts []tplTask) error {
			for _, t := range ts {
				total++
				if strings.TrimSpace(t.Title) == "" || len([]rune(t.Title)) > 300 {
					return bad("spec", "Every task needs a title (up to 300 characters)")
				}
				if err := check(t.Subtasks); err != nil {
					return err
				}
			}
			return nil
		}
		for _, s := range sp.Sections {
			if strings.TrimSpace(s.Name) == "" || len([]rune(s.Name)) > 100 {
				return nil, bad("spec", "Every section needs a name (up to 100 characters)")
			}
			if err := check(s.Tasks); err != nil {
				return nil, err
			}
		}
		if total > 500 {
			return nil, bad("spec", "At most 500 tasks in a template")
		}
		nb, _ := json.Marshal(sp)
		cx.exec("UPDATE templates SET spec=? WHERE id=?", string(nb), r.Int("id"))
	}
	cx.touch("templates", r.Int("id"))
	return nil, nil
}

func cmdTemplateDelete(cx *Cx, a Args) (any, error) {
	r, err := cx.ownedRow("templates", a.Int("id"), "Template")
	if err != nil {
		return nil, err
	}
	cx.exec("DELETE FROM templates WHERE id=?", r.Int("id"))
	cx.touch("templates", r.Int("id"))
	return nil, nil
}

func cmdSettingsSet(cx *Cx, a Args) (any, error) {
	if err := cx.requireAdmin(); err != nil {
		return nil, err
	}
	switch a.Str("key") {
	case "default_dashboard":
		b, _ := json.Marshal(a["value"])
		if len(b) > 50000 || len(b) < 2 {
			return nil, bad("value", "That layout is empty or too large")
		}
		cx.exec("INSERT INTO dashboard_layouts(user_id,json) VALUES('',?) ON CONFLICT(user_id) DO UPDATE SET json=excluded.json", string(b))
		cx.adminLog("settings.set", "default_dashboard")
		return nil, nil
	}
	return nil, bad("key", "Unknown setting")
}

func cmdUserActive(cx *Cx, a Args) (any, error) {
	if err := cx.requireAdmin(); err != nil {
		return nil, err
	}
	uid := a.Str("user_id")
	u := cx.userRow(uid)
	if u == nil {
		return nil, notFound("Person")
	}
	on := a.Bool("active")
	if !on && uid == cx.actor {
		return nil, conflict("You can't deactivate yourself")
	}
	cx.exec("UPDATE users SET active=? WHERE id=?", btoi(on), uid)
	cx.touchS("users", uid)
	cx.adminLog("user.set_active", uid+" "+map[bool]string{true: "on", false: "off"}[on])
	if !on {
		cx.exec("DELETE FROM sessions WHERE user_id=?", uid)
		cx.closeUser = append(cx.closeUser, uid)
	}
	return nil, nil
}

func cmdTrashPurge(cx *Cx, a Args) (any, error) {
	if err := cx.requireAdmin(); err != nil {
		return nil, err
	}
	kind, id := a.Str("kind"), a.Int("id")
	switch kind {
	case "task":
		if cx.q1("SELECT 1 AS x FROM tasks WHERE id=? AND deleted_at IS NOT NULL", id) == nil {
			return nil, notFound("Task")
		}
		purgeTask(cx, id)
	case "project":
		if cx.q1("SELECT 1 AS x FROM projects WHERE id=? AND deleted_at IS NOT NULL", id) == nil {
			return nil, notFound("Project")
		}
		purgeProject(cx, id)
	default:
		return nil, bad("kind", "Choose a task or project")
	}
	cx.adminLog("trash.purge", kind+" "+sk(id))
	return nil, nil
}

// cmdRemoveLocalUser deletes the built-in open-mode "Local user" once Captain's Tools sign-in is on.
// Everything it owned or created moves to the Admin running this; its personal settings are deleted.
func cmdRemoveLocalUser(cx *Cx, a Args) (any, error) {
	if err := cx.requireAdmin(); err != nil {
		return nil, err
	}
	const lu = "local"
	if cx.app.cfg.SSOSecret == "" {
		return nil, conflict("The Local user is the only account while sign-in through Captain's Tools is off")
	}
	if cx.userRow(lu) == nil {
		return nil, notFound("User")
	}
	if cx.actor == lu {
		return nil, conflict("You can't remove the account you are using")
	}
	personal := map[string]bool{"sessions": true, "admins": true, "google_accounts": true, "gcal_calendars": true, "gcal_events": true,
		"my_sections": true, "my_slots": true, "stars": true, "saved_filters": true, "dashboard_layouts": true, "prefs": true,
		"notifications": true, "followers": true, "task_collaborators": true, "project_collaborators": true,
		"comment_mentions": true, "ct_reads": true, "ct_ack_sent": true, "cmd_log": true}
	moved := map[string]bool{"owner_id": true, "creator_id": true, "assignee_id": true, "user_id": true, "actor": true, "actor_id": true}
	tabs, err := cx.c.Query("SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%'")
	if err != nil {
		return nil, err
	}
	for _, t := range tabs {
		tn := t.Str("name")
		cols, err := cx.c.Query("PRAGMA table_info(" + tn + ")")
		if err != nil {
			return nil, err
		}
		for _, col := range cols {
			cn := col.Str("name")
			if personal[tn] {
				if cn == "user_id" {
					cx.exec("DELETE FROM "+tn+" WHERE user_id=?", lu)
				}
				continue
			}
			if moved[cn] || strings.HasSuffix(cn, "_by") {
				cx.exec("UPDATE "+tn+" SET "+cn+"=? WHERE "+cn+"=?", cx.actor, lu)
			}
		}
	}
	cx.exec("DELETE FROM users WHERE id=?", lu)
	cx.adminLog("user.remove_local", lu)
	cx.touch("users", 0)
	cx.touchS("users", lu)
	return nil, nil
}
