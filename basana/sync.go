package main

// Sync layer: revisions, visibility, bootstrap, delta and stream (docs/04-sync-protocol.md).
// The server decides per User what each changed row means: put (visible now) or del (not visible).

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

// touch records "entity/key changed" in the revision log. Call it in the same transaction as the change.
func touch(c *Conn, entity, key, scope string) {
	c.Exec("INSERT INTO changes(entity,key,scope,at) VALUES(?,?,?,?)", entity, key, scope, time.Now().Unix())
}

func touchID(c *Conn, entity string, id int64) { touch(c, entity, strconv.FormatInt(id, 10), "") }

func maxRev(c *Conn) int64 {
	r, _ := c.One("SELECT COALESCE(MAX(rev),0) AS m FROM changes")
	return r.Int("m")
}

// ---------- visibility ----------

// vis answers "what can this User see" from a snapshot of the tables, evaluated at one moment.
type vis struct {
	u        *User
	projects map[int64]bool  // visible Projects
	parent   map[int64]int64 // Task -> parent Task (0 = none)
	deleted  map[int64]bool  // trashed Tasks
	plc      map[int64][]int64
	owner    map[int64]bool // Tasks whose owner_id is the User
	collab   map[int64]bool // Tasks the User collaborates on
	memo     map[int64]bool
}

func newVis(c *Conn, u *User) (*vis, error) {
	v := &vis{u: u, projects: map[int64]bool{}, parent: map[int64]int64{}, deleted: map[int64]bool{}, plc: map[int64][]int64{},
		owner: map[int64]bool{}, collab: map[int64]bool{}, memo: map[int64]bool{}}
	teamOpen := 0 // viewers see no Team projects by default: only ones they were added to
	if u.Editor() {
		teamOpen = 1
	}
	rows, err := c.Query(`SELECT id FROM projects p WHERE p.deleted_at IS NULL AND ((p.visibility='team' AND ?=1) OR p.owner_id=? OR
		EXISTS(SELECT 1 FROM project_collaborators pc WHERE pc.project_id=p.id AND pc.user_id=?))`, teamOpen, u.ID, u.ID)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		v.projects[r.Int("id")] = true
	}
	if rows, err = c.Query("SELECT id,parent_id,owner_id,deleted_at FROM tasks"); err != nil {
		return nil, err
	}
	for _, r := range rows {
		id := r.Int("id")
		v.parent[id] = r.Int("parent_id")
		if !r.Null("deleted_at") {
			v.deleted[id] = true
		}
		if r.Str("owner_id") == u.ID {
			v.owner[id] = true
		}
	}
	if rows, err = c.Query("SELECT task_id,project_id FROM placements"); err != nil {
		return nil, err
	}
	for _, r := range rows {
		v.plc[r.Int("task_id")] = append(v.plc[r.Int("task_id")], r.Int("project_id"))
	}
	if rows, err = c.Query("SELECT task_id FROM task_collaborators WHERE user_id=?", u.ID); err != nil {
		return nil, err
	}
	for _, r := range rows {
		v.collab[r.Int("task_id")] = true
	}
	return v, nil
}

// task: visible if not trashed and, along its parent chain, some Task is placed in a visible Project,
// owned by the User, or has the User as a Task Collaborator.
func (v *vis) task(id int64) bool {
	if ok, seen := v.memo[id]; seen {
		return ok
	}
	ok := false
	cur := id
	for i := 0; i < 200 && cur != 0; i++ {
		if v.deleted[cur] {
			ok = false
			break
		}
		if v.owner[cur] || v.collab[cur] {
			ok = true
		}
		for _, p := range v.plc[cur] {
			if v.projects[p] {
				ok = true
			}
		}
		par, exists := v.parent[cur]
		if !exists {
			ok = false
			break
		}
		cur = par
	}
	// a trashed ancestor hides everything below it
	for cur, i := id, 0; cur != 0 && i < 200; i++ {
		if v.deleted[cur] {
			ok = false
		}
		cur = v.parent[cur]
	}
	v.memo[id] = ok
	return ok
}

// ---------- loaders ----------

// entities in bootstrap order. Per-User entities carry scope = user id in `changes`.
var entityOrder = []string{"me", "users", "statuses", "fields", "settings", "projects", "sections", "tasks", "placements", "project_notes",
	"comments", "attachments", "linked_files", "linked_threads", "automations", "snippets", "library", "templates",
	"my_sections", "my_slots", "stars", "saved_filters", "prefs", "dashboard", "notifications", "google", "gcal"}

// lazyEntities are never in the bootstrap; they only travel in deltas.
var lazyEntities = map[string]bool{"activity": true}

type loadFn func(a *App, c *Conn, v *vis, ids []string) ([]Row, error)

var loaders map[string]loadFn

func init() {
	loaders = map[string]loadFn{
		"me": loadMe, "users": loadUsers, "statuses": loadStatuses, "fields": loadFields, "settings": loadSettings,
		"projects": loadProjects, "sections": loadSections, "tasks": loadTasks, "placements": loadPlacements, "project_notes": loadNotes,
		"comments": loadComments, "attachments": loadAttachments, "linked_files": loadLinkedFiles, "linked_threads": loadLinkedThreads,
		"automations": loadAutomations, "snippets": loadSnippets, "library": loadLibrary, "templates": loadTemplates,
		"my_sections": loadMySections, "my_slots": loadMySlots, "stars": loadStars, "saved_filters": loadSavedFilters,
		"prefs": loadPrefs, "dashboard": loadDashboard, "notifications": loadNotifications, "google": loadGoogle, "gcal": loadGcal,
		"activity": loadActivity,
	}
}

// idFilter builds " AND col IN (?,?,...)" for a subset of ids (empty ids = everything).
func idFilter(col string, ids []string, numeric bool) (string, []any) {
	if ids == nil {
		return "", nil
	}
	if len(ids) == 0 {
		return " AND 0", nil
	}
	ph := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		ph[i] = "?"
		if numeric {
			n, _ := strconv.ParseInt(id, 10, 64)
			args[i] = n
		} else {
			args[i] = id
		}
	}
	return " AND " + col + " IN (" + strings.Join(ph, ",") + ")", args
}

func raw(s string) json.RawMessage {
	if s != "" && json.Valid([]byte(s)) {
		return json.RawMessage(s)
	}
	return json.RawMessage("null")
}

func loadMe(a *App, c *Conn, v *vis, ids []string) ([]Row, error) {
	u := v.u
	return []Row{{"id": "me", "uid": u.ID, "name": u.Name, "email": u.Email, "access": u.Access, "admin": u.Admin, "readonly": !u.Editor(), "open_mode": a.cfg.SSOSecret == ""}}, nil
}

func loadUsers(a *App, c *Conn, v *vis, ids []string) ([]Row, error) {
	f, args := idFilter("u.id", ids, false)
	rows, err := c.Query("SELECT u.id,u.name,u.email,u.role,u.access,u.active,EXISTS(SELECT 1 FROM admins a WHERE a.user_id=u.id) AS admin FROM users u WHERE 1=1"+f+" ORDER BY u.name", args...)
	for _, r := range rows {
		r["env_admin"] = a.cfg.AdminIDs[r.Str("id")] // fixed by the server settings: can't be switched off in the app
		r["admin"] = r.Int("admin") == 1 || a.cfg.AdminIDs[r.Str("id")]
	}
	return rows, err
}

func loadStatuses(a *App, c *Conn, v *vis, ids []string) ([]Row, error) {
	f, args := idFilter("id", ids, true)
	return c.Query("SELECT id,name,colour,type,pos,is_default,retired FROM statuses WHERE 1=1"+f+" ORDER BY pos", args...)
}

func loadFields(a *App, c *Conn, v *vis, ids []string) ([]Row, error) {
	f, args := idFilter("id", ids, true)
	rows, err := c.Query("SELECT id,name,type,options,pos,retired FROM fields WHERE 1=1"+f+" ORDER BY pos", args...)
	for _, r := range rows {
		r["options"] = raw(r.Str("options"))
	}
	return rows, err
}

func loadSettings(a *App, c *Conn, v *vis, ids []string) ([]Row, error) {
	lv := notifLevelsDefaults()
	return []Row{{"id": "settings", "version": Version, "google_enabled": a.cfg.GoogleEnabled(), "trash_days": a.cfg.TrashDays,
		"max_upload_mb": a.cfg.MaxUploadMB, "notif_types": notifTypeList(), "notif_defaults": lv, "registry": autoRegistryJSON(),
		"max_depth": a.cfg.MaxDepth, "rate_per_min": a.cfg.RatePerMin}}, nil
}

func loadProjects(a *App, c *Conn, v *vis, ids []string) ([]Row, error) {
	f, args := idFilter("id", ids, true)
	rows, err := c.Query("SELECT * FROM projects WHERE deleted_at IS NULL"+f+" ORDER BY name", args...)
	if err != nil {
		return nil, err
	}
	collab := map[int64][]string{}
	cr, _ := c.Query("SELECT project_id,user_id FROM project_collaborators")
	for _, r := range cr {
		collab[r.Int("project_id")] = append(collab[r.Int("project_id")], r.Str("user_id"))
	}
	pf := map[int64][]Row{}
	fr, _ := c.Query("SELECT project_id,field_id,pos,in_list FROM project_fields ORDER BY pos")
	for _, r := range fr {
		pf[r.Int("project_id")] = append(pf[r.Int("project_id")], Row{"field_id": r.Int("field_id"), "in_list": r.Int("in_list") == 1})
	}
	out := []Row{}
	for _, r := range rows {
		id := r.Int("id")
		if !v.projects[id] {
			continue
		}
		role := "none"
		if r.Str("owner_id") == v.u.ID {
			role = "owner"
		} else if inStrs(collab[id], v.u.ID) {
			role = "collab"
		}
		o := Row{"id": id, "name": r["name"], "description": r["description"], "visibility": r["visibility"], "owner_id": r["owner_id"],
			"colour": r["colour"], "start_date": r["start_date"], "archived": r.Int("archived") == 1, "notify_details": r.Int("notify_details") == 1,
			"created_by": r["created_by"], "created_at": r["created_at"], "role": role, "collab": nonNil(collab[id]),
			"fields": nilRows(pf[id])}
		if !r.Null("folder_drive_id") {
			o["folder"] = Row{"id": r["folder_drive_id"], "name": r["folder_name"], "url": r["folder_url"]}
		}
		out = append(out, o)
	}
	return out, nil
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
func nilRows(r []Row) []Row {
	if r == nil {
		return []Row{}
	}
	return r
}

func loadSections(a *App, c *Conn, v *vis, ids []string) ([]Row, error) {
	f, args := idFilter("id", ids, true)
	rows, err := c.Query("SELECT id,project_id,name,pos FROM sections WHERE 1=1"+f, args...)
	out := rows[:0]
	for _, r := range rows {
		if v.projects[r.Int("project_id")] {
			out = append(out, r)
		}
	}
	return out, err
}

func loadPlacements(a *App, c *Conn, v *vis, ids []string) ([]Row, error) {
	var f string
	var args []any
	if ids != nil {
		if len(ids) == 0 {
			return nil, nil
		}
		parts := []string{}
		for _, id := range ids {
			t, p, ok := strings.Cut(id, ":")
			if !ok {
				continue
			}
			parts = append(parts, "(task_id=? AND project_id=?)")
			tn, _ := strconv.ParseInt(t, 10, 64)
			pn, _ := strconv.ParseInt(p, 10, 64)
			args = append(args, tn, pn)
		}
		if len(parts) == 0 {
			return nil, nil
		}
		f = " AND (" + strings.Join(parts, " OR ") + ")"
	}
	rows, err := c.Query("SELECT task_id,project_id,section_id,pos FROM placements WHERE 1=1"+f, args...)
	out := []Row{}
	for _, r := range rows {
		if v.projects[r.Int("project_id")] && v.task(r.Int("task_id")) {
			r["id"] = fmt.Sprintf("%d:%d", r.Int("task_id"), r.Int("project_id"))
			out = append(out, r)
		}
	}
	return out, err
}

func loadTasks(a *App, c *Conn, v *vis, ids []string) ([]Row, error) {
	f, args := idFilter("id", ids, true)
	rows, err := c.Query(`SELECT id,title,description,status_id,assignee_id,owner_id,creator_id,start_date,due_date,is_milestone,parent_id,pos,
		recurrence,completed_at,created_at,updated_at FROM tasks WHERE deleted_at IS NULL`+f, args...)
	if err != nil {
		return nil, err
	}
	vals := map[int64]Row{}
	fl := map[int64]map[string]json.RawMessage{}
	frs, _ := c.Query("SELECT task_id,field_id,value FROM field_values")
	for _, r := range frs {
		t := r.Int("task_id")
		if fl[t] == nil {
			fl[t] = map[string]json.RawMessage{}
		}
		fl[t][strconv.FormatInt(r.Int("field_id"), 10)] = raw(r.Str("value"))
	}
	fo, co, bl := map[int64][]string{}, map[int64][]string{}, map[int64][]int64{}
	r1, _ := c.Query("SELECT task_id,user_id FROM followers")
	for _, r := range r1 {
		fo[r.Int("task_id")] = append(fo[r.Int("task_id")], r.Str("user_id"))
	}
	r2, _ := c.Query("SELECT task_id,user_id FROM task_collaborators")
	for _, r := range r2 {
		co[r.Int("task_id")] = append(co[r.Int("task_id")], r.Str("user_id"))
	}
	r3, _ := c.Query("SELECT blocker_id,dependent_id FROM deps")
	hidden := map[int64]int{}
	for _, r := range r3 {
		if v.task(r.Int("blocker_id")) {
			bl[r.Int("dependent_id")] = append(bl[r.Int("dependent_id")], r.Int("blocker_id"))
		} else {
			hidden[r.Int("dependent_id")]++
		}
	}
	_ = vals
	out := make([]Row, 0, len(rows))
	for _, r := range rows {
		id := r.Int("id")
		if !v.task(id) {
			continue
		}
		r["is_milestone"] = r.Int("is_milestone") == 1
		r["recurrence"] = raw(r.Str("recurrence"))
		r["fields"] = orEmptyMap(fl[id])
		r["followers"] = nonNil(fo[id])
		r["collabs"] = nonNil(co[id])
		b := bl[id]
		if b == nil {
			b = []int64{}
		}
		r["blocked_by"] = b
		r["blocked_by_hidden"] = hidden[id]
		out = append(out, r)
	}
	return out, nil
}

func orEmptyMap(m map[string]json.RawMessage) map[string]json.RawMessage {
	if m == nil {
		return map[string]json.RawMessage{}
	}
	return m
}

func taskFiltered(rows []Row, v *vis, col string) []Row {
	out := rows[:0]
	for _, r := range rows {
		if v.task(r.Int(col)) {
			out = append(out, r)
		}
	}
	return out
}

func loadComments(a *App, c *Conn, v *vis, ids []string) ([]Row, error) {
	f, args := idFilter("id", ids, true)
	rows, err := c.Query("SELECT id,task_id,user_id,body,at,edited_at FROM comments WHERE deleted_at IS NULL"+f, args...)
	return taskFiltered(rows, v, "task_id"), err
}

func loadNotes(a *App, c *Conn, v *vis, ids []string) ([]Row, error) {
	f, args := idFilter("id", ids, true)
	rows, err := c.Query("SELECT id,project_id,title,body,category,pinned,author_id,created_at,updated_at,updated_by FROM project_notes WHERE deleted_at IS NULL"+f, args...)
	out := rows[:0]
	for _, r := range rows {
		if v.projects[r.Int("project_id")] {
			r["pinned"] = r.Int("pinned") == 1
			out = append(out, r)
		}
	}
	return out, err
}

func loadAttachments(a *App, c *Conn, v *vis, ids []string) ([]Row, error) {
	f, args := idFilter("id", ids, true)
	rows, err := c.Query("SELECT id,task_id,note_id,filename,size,mime,user_id,at,removed_at,removed_note FROM attachments WHERE 1=1"+f, args...)
	for _, r := range rows {
		r["removed"] = !r.Null("removed_at")
	}
	return taskOrNoteFiltered(c, rows, v), err
}

// taskOrNoteFiltered keeps rows the viewer may see: on a visible task, or (task_id 0) on a live note in a visible Project.
func taskOrNoteFiltered(c *Conn, rows []Row, v *vis) []Row {
	live := map[int64]bool{}
	if nr, e := c.Query("SELECT id,project_id FROM project_notes WHERE deleted_at IS NULL"); e == nil {
		for _, n := range nr {
			live[n.Int("id")] = v.projects[n.Int("project_id")]
		}
	}
	out := rows[:0]
	for _, r := range rows {
		if r.Int("task_id") == 0 {
			if live[r.Int("note_id")] {
				out = append(out, r)
			}
		} else if v.task(r.Int("task_id")) {
			out = append(out, r)
		}
	}
	return out
}

func loadLinkedFiles(a *App, c *Conn, v *vis, ids []string) ([]Row, error) {
	f, args := idFilter("id", ids, true)
	rows, err := c.Query("SELECT id,task_id,note_id,drive_id,name,mime,url,icon_url,added_by,added_at FROM linked_files WHERE 1=1"+f, args...)
	return taskOrNoteFiltered(c, rows, v), err
}

func loadLinkedThreads(a *App, c *Conn, v *vis, ids []string) ([]Row, error) {
	f, args := idFilter("id", ids, true)
	rows, err := c.Query(`SELECT id,task_id,note_id,thread_id,attached_by,subject,participants,message_count,last_message_at,snippets,url,state,state_detail,added_at,synced_at
		FROM linked_threads WHERE 1=1`+f, args...)
	for _, r := range rows {
		r["participants"] = raw(r.Str("participants"))
		r["snippets"] = raw(r.Str("snippets"))
	}
	return taskOrNoteFiltered(c, rows, v), err
}

func loadAutomations(a *App, c *Conn, v *vis, ids []string) ([]Row, error) {
	f, args := idFilter("id", ids, true)
	rows, err := c.Query("SELECT id,project_id,name,enabled,triggers,conditions,actions,created_by,paused_reason,paused_at FROM automations WHERE 1=1"+f, args...)
	out := rows[:0]
	for _, r := range rows {
		if r.Int("project_id") == 0 { // My automations: only the owner sees them
			if r.Str("created_by") != v.u.ID {
				continue
			}
		} else if !v.projects[r.Int("project_id")] {
			continue
		}
		r["enabled"] = r.Int("enabled") == 1
		r["triggers"], r["conditions"], r["actions"] = raw(r.Str("triggers")), raw(r.Str("conditions")), raw(r.Str("actions"))
		lr, _ := c.One("SELECT at,result,detail FROM automation_runs WHERE automation_id=? ORDER BY id DESC LIMIT 1", r.Int("id"))
		if lr != nil {
			r["last_run"] = Row{"at": lr["at"], "result": lr["result"], "detail": lr["detail"]}
		}
		out = append(out, r)
	}
	return out, err
}

func loadSnippets(a *App, c *Conn, v *vis, ids []string) ([]Row, error) {
	f, args := idFilter("id", ids, true)
	rows, err := c.Query("SELECT id,kind,name,body,created_by,created_at FROM snippets WHERE 1=1"+f, args...)
	for _, r := range rows {
		r["body"] = raw(r.Str("body"))
	}
	return rows, err
}

func loadLibrary(a *App, c *Conn, v *vis, ids []string) ([]Row, error) {
	f, args := idFilter("id", ids, true)
	rows, err := c.Query("SELECT id,name,description,body,created_by,created_at FROM library_automations WHERE 1=1"+f, args...)
	for _, r := range rows {
		r["body"] = raw(r.Str("body"))
	}
	return rows, err
}

func loadTemplates(a *App, c *Conn, v *vis, ids []string) ([]Row, error) {
	f, args := idFilter("id", ids, true)
	rows, err := c.Query("SELECT id,name,description,spec,created_by,created_at FROM templates WHERE 1=1"+f, args...)
	for _, r := range rows {
		if v.u != nil && v.u.Admin { // only Admins edit templates, so only they need the body
			r["spec"] = raw(r.Str("spec"))
		} else {
			delete(r, "spec")
		}
	}
	return rows, err
}

// ---- per-User entities ----

func loadMySections(a *App, c *Conn, v *vis, ids []string) ([]Row, error) {
	f, args := idFilter("id", ids, true)
	rows, err := c.Query("SELECT id,name,pos,is_inbox FROM my_sections WHERE user_id=?"+f+" ORDER BY pos", append([]any{v.u.ID}, args...)...)
	for _, r := range rows {
		r["is_inbox"] = r.Int("is_inbox") == 1
	}
	return rows, err
}

func loadMySlots(a *App, c *Conn, v *vis, ids []string) ([]Row, error) {
	f, args := idFilter("task_id", ids, true)
	rows, err := c.Query("SELECT task_id,my_section_id,pos FROM my_slots WHERE user_id=?"+f, append([]any{v.u.ID}, args...)...)
	for _, r := range rows {
		r["id"] = r.Int("task_id")
	}
	return rows, err
}

func loadStars(a *App, c *Conn, v *vis, ids []string) ([]Row, error) {
	f, args := idFilter("project_id", ids, true)
	rows, err := c.Query("SELECT project_id FROM stars WHERE user_id=?"+f, append([]any{v.u.ID}, args...)...)
	for _, r := range rows {
		r["id"] = r.Int("project_id")
	}
	return rows, err
}

func loadSavedFilters(a *App, c *Conn, v *vis, ids []string) ([]Row, error) {
	f, args := idFilter("id", ids, true)
	rows, err := c.Query("SELECT id,project_id,name,spec FROM saved_filters WHERE user_id=?"+f, append([]any{v.u.ID}, args...)...)
	for _, r := range rows {
		r["spec"] = raw(r.Str("spec"))
	}
	return rows, err
}

func loadPrefs(a *App, c *Conn, v *vis, ids []string) ([]Row, error) {
	f, args := idFilter("key", ids, false)
	rows, err := c.Query("SELECT key,value FROM prefs WHERE user_id=?"+f, append([]any{v.u.ID}, args...)...)
	for _, r := range rows {
		r["id"] = r["key"]
		r["value"] = raw(r.Str("value"))
	}
	return rows, err
}

func loadDashboard(a *App, c *Conn, v *vis, ids []string) ([]Row, error) {
	r, err := c.One("SELECT json FROM dashboard_layouts WHERE user_id=?", v.u.ID)
	if r == nil {
		r, _ = c.One("SELECT json FROM dashboard_layouts WHERE user_id=''")
	}
	if r == nil {
		return nil, err
	}
	return []Row{{"id": "dashboard", "layout": raw(r.Str("json"))}}, err
}

func loadNotifications(a *App, c *Conn, v *vis, ids []string) ([]Row, error) {
	f, args := idFilter("id", ids, true)
	q := "SELECT id,task_id,project_id,kind,message,priority,at,read_at,link,event_id,ref FROM notifications WHERE user_id=?" + f + " ORDER BY id DESC"
	if ids == nil {
		q += " LIMIT 200"
	}
	return c.Query(q, append([]any{v.u.ID}, args...)...)
}

func loadGoogle(a *App, c *Conn, v *vis, ids []string) ([]Row, error) {
	row := Row{"id": "google", "enabled": a.cfg.GoogleEnabled(), "connected": false}
	acc, _ := c.One("SELECT google_email,state,state_detail,last_sync_at FROM google_accounts WHERE user_id=?", v.u.ID)
	if acc != nil {
		row["connected"], row["email"], row["state"], row["detail"], row["last_sync_at"] = true, acc["google_email"], acc["state"], acc["state_detail"], acc["last_sync_at"]
		cals, _ := c.Query("SELECT cal_id AS id,summary,colour,selected FROM gcal_calendars WHERE user_id=? ORDER BY summary", v.u.ID)
		for _, cl := range cals {
			cl["selected"] = cl.Int("selected") == 1
		}
		row["calendars"] = nilRows(cals)
	}
	return []Row{row}, nil
}

func loadGcal(a *App, c *Conn, v *vis, ids []string) ([]Row, error) {
	if ids != nil && len(ids) == 0 {
		return nil, nil
	}
	rows, err := c.Query(`SELECT e.cal_id,e.event_id,e.summary,e.start,e.end,e.all_day,e.location,e.url FROM gcal_events e
		JOIN gcal_calendars c ON c.user_id=e.user_id AND c.cal_id=e.cal_id AND c.selected=1 WHERE e.user_id=?`, v.u.ID)
	out := []Row{}
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	for _, r := range rows {
		id := r.Str("cal_id") + "|" + r.Str("event_id")
		if ids != nil && !want[id] {
			continue
		}
		r["id"] = id
		r["all_day"] = r.Int("all_day") == 1
		out = append(out, r)
	}
	return out, err
}

func loadActivity(a *App, c *Conn, v *vis, ids []string) ([]Row, error) {
	f, args := idFilter("id", ids, true)
	rows, err := c.Query("SELECT id,at,actor,task_id,project_id,kind,data FROM activity WHERE 1=1"+f, args...)
	out := rows[:0]
	for _, r := range rows {
		ok := false
		if !r.Null("task_id") {
			ok = v.task(r.Int("task_id"))
		} else {
			ok = v.projects[r.Int("project_id")]
		}
		if ok {
			r["data"] = raw(r.Str("data"))
			out = append(out, r)
		}
	}
	return out, err
}

// ---------- bootstrap ----------

func ndjson(w *bufio.Writer, v any) {
	b, _ := json.Marshal(v)
	w.Write(b)
	w.WriteByte('\n')
}

// bootstrap returns the NDJSON snapshot for a User as bytes (built under one read lock, so it is consistent).
func (a *App) bootstrapBytes(u *User) ([]byte, int64, error) {
	var buf strings.Builder
	var rev int64
	err := a.db.Do(func(c *Conn) error {
		rev = maxRev(c)
		v, err := newVis(c, u)
		if err != nil {
			return err
		}
		all := map[string][]Row{}
		counts := map[string]int{}
		total := 0
		for _, e := range entityOrder {
			rows, err := loaders[e](a, c, v, nil)
			if err != nil {
				return err
			}
			all[e] = rows
			counts[e] = len(rows)
			total += len(rows)
		}
		w := bufio.NewWriter(stringWriter{&buf})
		minRev := int64(0)
		if r, _ := c.One("SELECT value FROM kv WHERE key='min_rev'"); r != nil {
			minRev, _ = strconv.ParseInt(r.Str("value"), 10, 64)
		}
		ndjson(w, map[string]any{"meta": map[string]any{"rev": rev, "min_rev": minRev, "schema": SchemaVersion, "server": Version, "counts": counts, "total": total}})
		for _, e := range entityOrder {
			rows := all[e]
			if len(rows) == 0 {
				ndjson(w, map[string]any{"e": e, "rows": []Row{}})
				continue
			}
			for i := 0; i < len(rows); i += 500 {
				j := i + 500
				if j > len(rows) {
					j = len(rows)
				}
				ndjson(w, map[string]any{"e": e, "rows": rows[i:j]})
			}
		}
		ndjson(w, map[string]any{"done": true, "rev": rev})
		return w.Flush()
	})
	return []byte(buf.String()), rev, err
}

type stringWriter struct{ b *strings.Builder }

func (s stringWriter) Write(p []byte) (int, error) { return s.b.Write(p) }

// SchemaVersion is the client/server protocol version; a change makes browsers discard their cache.
const SchemaVersion = 1

func (a *App) handleBootstrap(w http.ResponseWriter, r *http.Request, u *User) {
	extendDeadlines(w, longTransfer) // the whole dataset, possibly over a slow phone connection
	b, _, err := a.bootstrapBytes(u)
	if err != nil {
		jsonErr(w, 500, "internal", "Could not build the data set")
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-store")
	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		w.Header().Set("Content-Encoding", "gzip")
		zw, _ := gzip.NewWriterLevel(w, 5)
		zw.Write(b)
		zw.Close()
		return
	}
	w.Write(b)
}

// ---------- delta ----------

type Delta struct {
	Rev   int64               `json:"rev"`
	Put   map[string][]Row    `json:"put,omitempty"`
	Del   map[string][]string `json:"del,omitempty"`
	Reset bool                `json:"reset,omitempty"`
}

// deltaSince builds what changed after revision `since` for this User. Empty Put and Del means nothing for them.
func (a *App) deltaSince(u *User, since int64) (*Delta, error) {
	d := &Delta{}
	err := a.db.Do(func(c *Conn) error {
		now := maxRev(c)
		d.Rev = now
		if since >= now {
			if since > now { // a restore rewound revisions: browsers must start again
				d.Reset = true
			}
			return nil
		}
		if r, _ := c.One("SELECT value FROM kv WHERE key='min_rev'"); r != nil {
			if mr, _ := strconv.ParseInt(r.Str("value"), 10, 64); since < mr {
				d.Reset = true
				return nil
			}
		}
		rows, err := c.Query("SELECT DISTINCT entity,key FROM changes WHERE rev>? AND rev<=? AND (scope='' OR scope=?)", since, now, u.ID)
		if err != nil {
			return err
		}
		if len(rows) > 60000 {
			d.Reset = true
			return nil
		}
		byEnt := map[string][]string{}
		for _, r := range rows {
			byEnt[r.Str("entity")] = append(byEnt[r.Str("entity")], r.Str("key"))
		}
		if len(byEnt) == 0 {
			return nil
		}
		v, err := newVis(c, u)
		if err != nil {
			return err
		}
		d.Put, d.Del = map[string][]Row{}, map[string][]string{}
		ents := make([]string, 0, len(byEnt))
		for e := range byEnt {
			ents = append(ents, e)
		}
		sort.Strings(ents)
		for _, e := range ents {
			ld := loaders[e]
			if ld == nil {
				continue
			}
			keys := byEnt[e]
			got := []Row{}
			for i := 0; i < len(keys); i += 400 {
				j := i + 400
				if j > len(keys) {
					j = len(keys)
				}
				part, err := ld(a, c, v, keys[i:j])
				if err != nil {
					return err
				}
				got = append(got, part...)
			}
			have := map[string]bool{}
			for _, r := range got {
				have[fmt.Sprint(r["id"])] = true
			}
			if len(got) > 0 {
				d.Put[e] = got
			}
			for _, k := range keys {
				if !have[k] {
					d.Del[e] = append(d.Del[e], k)
				}
			}
			if e == "me" || e == "settings" || e == "dashboard" {
				delete(d.Del, e)
			}
		}
		return nil
	})
	return d, err
}

func (d *Delta) empty() bool { return len(d.Put) == 0 && len(d.Del) == 0 && !d.Reset }

func (a *App) handleDelta(w http.ResponseWriter, r *http.Request, u *User) {
	since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
	d, err := a.deltaSince(u, since)
	if err != nil {
		jsonErr(w, 500, "internal", "Could not build changes")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	jsonOK(w, d)
}

// ---------- stream (Server-Sent Events) ----------

func (a *App) handleStream(w http.ResponseWriter, r *http.Request, u *User) {
	extendDeadlines(w, 0) // the stream stays open; the 15-second ping notices a dead connection
	fl, ok := w.(http.Flusher)
	if !ok {
		jsonErr(w, 500, "internal", "Streaming not supported")
		return
	}
	since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
	if since == 0 {
		if le := r.Header.Get("Last-Event-ID"); le != "" {
			since, _ = strconv.ParseInt(le, 10, 64)
		}
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no")
	h.Set("Connection", "keep-alive")
	sub := a.hub.add(u)
	defer a.hub.remove(sub)
	fmt.Fprint(w, "retry: 3000\n\n")
	fl.Flush()

	send := func() bool {
		d, err := a.deltaSince(u, since)
		if err != nil {
			return false
		}
		if d.Reset {
			fmt.Fprint(w, "event: reset\ndata: {}\n\n")
			fl.Flush()
			return false
		}
		since = d.Rev
		if d.empty() {
			return true
		}
		b, _ := json.Marshal(d)
		fmt.Fprintf(w, "event: delta\nid: %d\ndata: %s\n\n", d.Rev, b)
		fl.Flush()
		return true
	}
	if !send() {
		return
	}
	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-sub.done:
			return
		case <-sub.wakeC:
			if !send() {
				return
			}
		case m := <-sub.msgC:
			w.Write(m)
			fl.Flush()
		case <-tick.C:
			if a.authenticate(r) == nil {
				return
			}
			// A named event (not a comment) so the browser can tell the server is alive and spot a new build.
			fmt.Fprintf(w, "event: ping\ndata: {\"build\":%q,\"started\":%d}\n\n", a.static.build, a.started.Unix())
			fl.Flush()
		}
	}
}
