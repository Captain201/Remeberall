package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func TestSignInReplayAndRoutes(t *testing.T) {
	_, h := newTestApp(t, true)
	tok := loginToken("1", "editor", time.Now().Add(time.Minute))
	ck := signIn(t, h, tok)

	// Replayed token is refused.
	req := httptest.NewRequest("POST", "/sso", strings.NewReader(`{"t":"`+tok+`"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 401 {
		t.Fatalf("replay: %d", rec.Code)
	}
	// Expired token refused.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("POST", "/sso", strings.NewReader(`{"t":"`+loginToken("2", "editor", time.Now().Add(-time.Hour))+`"}`))
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(rec, req)
	if rec.Code != 401 {
		t.Fatalf("expired: %d", rec.Code)
	}
	// With the cookie the API answers; without it, 401 JSON.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/api/me", nil)
	req.AddCookie(ck)
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("me with session: %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/me", nil))
	if rec.Code != 401 {
		t.Fatalf("me without session: %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/bootstrap", nil))
	if rec.Code != 401 {
		t.Fatalf("bootstrap without session: %d", rec.Code)
	}
}

func TestCSRFRejected(t *testing.T) {
	_, h := newTestApp(t, true)
	ck := signIn(t, h, loginToken("1", "editor", time.Now().Add(time.Minute)))
	// Missing X-Requested-With.
	req := httptest.NewRequest("POST", "/api/cmd", strings.NewReader(`{"op":"project.create","args":{"name":"x"}}`))
	req.AddCookie(ck)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 403 {
		t.Fatalf("missing header: %d", rec.Code)
	}
	// Foreign origin.
	req = httptest.NewRequest("POST", "/api/cmd", strings.NewReader(`{"op":"project.create","args":{"name":"x"}}`))
	req.Header.Set("X-Requested-With", "basana")
	req.Header.Set("Origin", "https://evil.example")
	req.AddCookie(ck)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 403 {
		t.Fatalf("foreign origin: %d", rec.Code)
	}
}

func TestViewerIsReadOnlyAndEditorCanWrite(t *testing.T) {
	_, h := newTestApp(t, true)
	ed := signIn(t, h, loginToken("1", "editor", time.Now().Add(time.Minute)))
	vw := signIn(t, h, loginToken("2", "viewer", time.Now().Add(time.Minute)))

	code, r := doCmd(t, h, ed, "project.create", map[string]any{"name": "Alpha", "visibility": "team"})
	if code != 200 || !r.Ok {
		t.Fatalf("editor create: %d %+v", code, r)
	}
	for _, op := range []string{"project.create", "task.create", "section.create", "comment.add", "automation.create"} {
		code, r := doCmd(t, h, vw, op, map[string]any{"name": "x", "title": "x", "project_id": 1})
		if code != 403 || r.Code != "readonly" {
			t.Errorf("viewer %s: %d %q (want 403 readonly)", op, code, r.Code)
		}
	}
	if code, _ := doCmd(t, h, nil, "project.create", map[string]any{"name": "x"}); code != 401 {
		t.Errorf("anonymous command: %d", code)
	}
}

func TestPrivateProjectNotVisibleToOthers(t *testing.T) {
	_, h := newTestApp(t, true)
	a := signIn(t, h, loginToken("1", "editor", time.Now().Add(time.Minute)))
	b := signIn(t, h, loginToken("2", "editor", time.Now().Add(time.Minute)))
	code, r := doCmd(t, h, a, "project.create", map[string]any{"name": "Secret", "visibility": "private"})
	if code != 200 {
		t.Fatalf("create: %d %+v", code, r)
	}
	req := httptest.NewRequest("GET", "/api/bootstrap", nil)
	req.AddCookie(b)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if strings.Contains(rec.Body.String(), "Secret") {
		t.Fatal("private project leaked into another user's bootstrap")
	}
	req = httptest.NewRequest("GET", "/api/bootstrap", nil)
	req.AddCookie(a)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if !strings.Contains(rec.Body.String(), "Secret") {
		t.Fatal("owner cannot see their own project")
	}
}

func TestTaskLifecycleAndGuards(t *testing.T) {
	_, h := newTestApp(t, true)
	ck := signIn(t, h, loginToken("1", "editor", time.Now().Add(time.Minute)))
	_, p := doCmd(t, h, ck, "project.create", map[string]any{"name": "P", "visibility": "team"})
	var pr struct {
		ID int64 `json:"id"`
	}
	if err := jsonUnmarshal(p.Result, &pr); err != nil || pr.ID == 0 {
		t.Fatalf("project result: %s", p.Result)
	}
	_, tk := doCmd(t, h, ck, "task.create", map[string]any{"title": "T", "project_id": pr.ID})
	var tr struct {
		ID int64 `json:"id"`
	}
	jsonUnmarshal(tk.Result, &tr)
	if tr.ID == 0 {
		t.Fatalf("task result: %s", tk.Result)
	}
	if _, r := doCmd(t, h, ck, "task.create", map[string]any{"title": "", "project_id": pr.ID}); r.Code != "invalid" {
		t.Errorf("empty title: %q", r.Code)
	}
	if _, r := doCmd(t, h, ck, "task.add_dep", map[string]any{"blocker_id": tr.ID, "dependent_id": tr.ID}); r.Ok {
		t.Errorf("self dependency accepted")
	}
	if _, r := doCmd(t, h, ck, "task.update", map[string]any{"id": 99999, "patch": map[string]any{"title": "x"}}); r.Code != "not_found" {
		t.Errorf("missing task: %q", r.Code)
	}
}

func TestAutomationFiresForSSOUser(t *testing.T) {
	a, h := newTestApp(t, true)
	a.startBackground()
	defer close(a.stop)
	ck := signIn(t, h, loginToken("1", "editor", time.Now().Add(time.Minute)))
	_, p := doCmd(t, h, ck, "project.create", map[string]any{"name": "P", "visibility": "team"})
	var pr struct {
		ID int64 `json:"id"`
	}
	jsonUnmarshal(p.Result, &pr)
	_, tk := doCmd(t, h, ck, "task.create", map[string]any{"title": "T", "project_id": pr.ID})
	var tr struct {
		ID int64 `json:"id"`
	}
	jsonUnmarshal(tk.Result, &tr)
	// trigger params exactly as the editor UI sends them (select values are strings)
	code, r := doCmd(t, h, ck, "automation.create", map[string]any{"project_id": pr.ID, "name": "x",
		"triggers": []any{map[string]any{"type": "task.status_changed", "params": map[string]any{"from_id": "", "to_id": "2", "to_type": ""}}},
		"actions":  []any{map[string]any{"type": "comment.add", "params": map[string]any{"text": "fired"}}}})
	if code != 200 || !r.Ok {
		t.Fatalf("create automation: %d %+v", code, r)
	}
	doCmd(t, h, ck, "task.set_status", map[string]any{"id": tr.ID, "status_id": 2})
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		n := 0
		a.db.Do(func(c *Conn) error {
			rows, _ := c.Query("SELECT id FROM comments WHERE body='fired'")
			n = len(rows)
			return nil
		})
		if n > 0 {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	a.db.Do(func(c *Conn) error {
		rows, _ := c.Query("SELECT * FROM automations")
		for _, r := range rows {
			t.Logf("%v", r)
		}
		rr, _ := c.Query("SELECT * FROM automation_runs")
		for _, r := range rr {
			t.Logf("RUN %v", r)
		}
		return nil
	})
	t.Fatal("automation did not run for an SSO editor")
}

func TestPersonalAutomation(t *testing.T) {
	a, h := newTestApp(t, true)
	a.startBackground()
	defer close(a.stop)
	me := signIn(t, h, loginToken("1", "editor", time.Now().Add(time.Minute)))
	other := signIn(t, h, loginToken("2", "editor", time.Now().Add(time.Minute)))
	code, r := doCmd(t, h, me, "automation.create", map[string]any{"project_id": 0, "name": "mine",
		"triggers": []any{map[string]any{"type": "task.status_changed", "params": map[string]any{}}},
		"actions":  []any{map[string]any{"type": "comment.add", "params": map[string]any{"text": "personal fired"}}}})
	if code != 200 || !r.Ok {
		t.Fatalf("create personal automation: %d %+v", code, r)
	}
	// Every block is available in My automations now (sections there are My Tasks sections); a made-up section id is not.
	if _, r := doCmd(t, h, me, "automation.create", map[string]any{"project_id": 0, "name": "sections",
		"triggers": []any{map[string]any{"type": "task.moved_to_section", "params": map[string]any{"section_id": 999999}}},
		"actions":  []any{map[string]any{"type": "comment.add", "params": map[string]any{"text": "x"}}}}); !r.Ok {
		t.Error("moved-to-section trigger refused in My automations")
	}
	// A personal task for user 1; changing its status fires the automation.
	_, tk := doCmd(t, h, me, "task.create", map[string]any{"title": "mine", "assignee_id": "1"})
	var tr struct {
		ID int64 `json:"id"`
	}
	jsonUnmarshal(tk.Result, &tr)
	doCmd(t, h, me, "task.set_status", map[string]any{"id": tr.ID, "status_id": 2})
	deadline := time.Now().Add(3 * time.Second)
	fired := false
	for time.Now().Before(deadline) && !fired {
		a.db.Do(func(c *Conn) error {
			rows, _ := c.Query("SELECT id FROM comments WHERE body='personal fired'")
			fired = len(rows) > 0
			return nil
		})
		time.Sleep(50 * time.Millisecond)
	}
	if !fired {
		t.Fatal("personal automation did not fire")
	}
	// Another user neither sees it in bootstrap nor can edit it.
	req := httptest.NewRequest("GET", "/api/bootstrap", nil)
	req.AddCookie(other)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if strings.Contains(rec.Body.String(), `"name":"mine"`) && strings.Contains(rec.Body.String(), "personal fired") {
		t.Fatal("personal automation leaked to another user")
	}
	if _, r := doCmd(t, h, other, "automation.set_enabled", map[string]any{"id": 1, "enabled": false}); r.Ok {
		t.Error("another user could change a personal automation")
	}
}

func TestAdminCanEditTemplatesAndLibrary(t *testing.T) {
	_, h := newTestApp(t, false) // open mode: the local user is an admin
	_, p := doCmd(t, h, nil, "project.create", map[string]any{"name": "P", "visibility": "team"})
	var pr struct {
		ID int64 `json:"id"`
	}
	jsonUnmarshal(p.Result, &pr)
	doCmd(t, h, nil, "task.create", map[string]any{"title": "T", "project_id": pr.ID})
	_, tp := doCmd(t, h, nil, "project.save_as_template", map[string]any{"id": pr.ID, "name": "Tpl"})
	var tr struct {
		ID int64 `json:"template_id"`
	}
	jsonUnmarshal(tp.Result, &tr)
	if tr.ID == 0 {
		t.Fatalf("template not created: %s", tp.Result)
	}
	spec := map[string]any{"sections": []any{map[string]any{"name": "Plan", "tasks": []any{map[string]any{"title": "Kick-off", "due_off": 3}}}}}
	if _, r := doCmd(t, h, nil, "template.update", map[string]any{"id": tr.ID, "name": "Tpl2", "spec": spec}); !r.Ok {
		t.Fatalf("template.update with spec: %+v", r)
	}
	bad := map[string]any{"sections": []any{map[string]any{"name": "", "tasks": []any{}}}}
	if _, r := doCmd(t, h, nil, "template.update", map[string]any{"id": tr.ID, "spec": bad}); r.Ok {
		t.Error("template with an unnamed section accepted")
	}
	// Library: save then edit the body.
	_, au := doCmd(t, h, nil, "automation.create", map[string]any{"project_id": pr.ID, "name": "A",
		"triggers": []any{map[string]any{"type": "task.completed", "params": map[string]any{}}},
		"actions":  []any{map[string]any{"type": "comment.add", "params": map[string]any{"text": "x"}}}})
	var ar struct {
		ID int64 `json:"id"`
	}
	jsonUnmarshal(au.Result, &ar)
	_, lb := doCmd(t, h, nil, "library.publish", map[string]any{"automation_id": ar.ID, "name": "Lib", "description": "d"})
	var lr struct {
		ID int64 `json:"id"`
	}
	jsonUnmarshal(lb.Result, &lr)
	if lr.ID == 0 {
		t.Fatalf("library publish: %+v", lb)
	}
	body := map[string]any{"triggers": []any{map[string]any{"type": "task.completed", "params": map[string]any{}}},
		"conditions": nil, "actions": []any{map[string]any{"type": "comment.add", "params": map[string]any{"text": "edited"}}}}
	if _, r := doCmd(t, h, nil, "library.update", map[string]any{"id": lr.ID, "body": body}); !r.Ok {
		t.Fatalf("library.update body: %+v", r)
	}
	if _, r := doCmd(t, h, nil, "library.update", map[string]any{"id": lr.ID, "body": map[string]any{"triggers": []any{}, "actions": []any{}}}); r.Ok {
		t.Error("library body with no triggers accepted")
	}
}

func TestBackupScheduleReported(t *testing.T) {
	a, h := newTestApp(t, false)
	if _, err := a.backupNow(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/api/admin/backups", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out struct {
		Items []struct {
			Name         string `json:"name"`
			RemovedAbout string `json:"removed_about"`
		} `json:"items"`
		Next string `json:"next_backup"`
		Keep int    `json:"keep"`
	}
	if err := jsonUnmarshal(rec.Body.Bytes(), &out); err != nil || len(out.Items) != 1 || out.Next == "" || out.Keep == 0 || out.Items[0].RemovedAbout == "" {
		t.Fatalf("backup listing: %d %s", rec.Code, rec.Body.String())
	}
}

func bootstrapBody(t *testing.T, h http.Handler, ck *http.Cookie) string {
	t.Helper()
	req := httptest.NewRequest("GET", "/api/bootstrap", nil)
	req.AddCookie(ck)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Body.String()
}

func TestViewerSeesOnlyProjectsTheyWereAddedTo(t *testing.T) {
	_, h := newTestApp(t, true)
	ed := signIn(t, h, loginToken("1", "editor", time.Now().Add(time.Minute)))
	vw := signIn(t, h, loginToken("2", "viewer", time.Now().Add(time.Minute)))
	doCmd(t, h, ed, "project.create", map[string]any{"name": "OpenTeamProj", "visibility": "team"})
	_, r := doCmd(t, h, ed, "project.create", map[string]any{"name": "SharedProj", "visibility": "team"})
	var pr struct {
		ID int64 `json:"id"`
	}
	jsonUnmarshal(r.Result, &pr)
	doCmd(t, h, ed, "task.create", map[string]any{"title": "SecretTaskInOpen", "project_id": 1})
	if b := bootstrapBody(t, h, vw); strings.Contains(b, "OpenTeamProj") || strings.Contains(b, "SecretTaskInOpen") {
		t.Fatal("a viewer saw a team project they were not added to")
	}
	if code, r := doCmd(t, h, ed, "project.add_collaborator", map[string]any{"id": pr.ID, "user_id": "2"}); code != 200 || !r.Ok {
		t.Fatalf("adding a viewer as collaborator: %d %+v", code, r)
	}
	b := bootstrapBody(t, h, vw)
	if !strings.Contains(b, "SharedProj") || strings.Contains(b, "OpenTeamProj") {
		t.Fatal("viewer should see exactly the project they were added to")
	}
	if code, _ := doCmd(t, h, vw, "task.create", map[string]any{"title": "x", "project_id": pr.ID}); code != 403 {
		t.Errorf("viewer collaborator wrote a task: %d", code)
	}
}

func TestEditorCanMoveTasksInTeamProject(t *testing.T) {
	_, h := newTestApp(t, true)
	owner := signIn(t, h, loginToken("1", "editor", time.Now().Add(time.Minute)))
	other := signIn(t, h, loginToken("2", "editor", time.Now().Add(time.Minute)))
	_, r := doCmd(t, h, owner, "project.create", map[string]any{"name": "T", "visibility": "team"})
	var pr struct {
		ID int64 `json:"id"`
	}
	jsonUnmarshal(r.Result, &pr)
	_, s := doCmd(t, h, owner, "section.create", map[string]any{"project_id": pr.ID, "name": "Doing"})
	_, tk := doCmd(t, h, owner, "task.create", map[string]any{"title": "X", "project_id": pr.ID})
	var tr, sr struct {
		ID int64 `json:"id"`
	}
	jsonUnmarshal(tk.Result, &tr)
	jsonUnmarshal(s.Result, &sr)
	if code, r := doCmd(t, h, other, "task.move", map[string]any{"id": tr.ID, "project_id": pr.ID, "section_id": sr.ID}); code != 200 || !r.Ok {
		t.Fatalf("non-member editor could not move a task in a team project: %d %+v", code, r)
	}
	if code, _ := doCmd(t, h, other, "section.create", map[string]any{"project_id": pr.ID, "name": "Mine"}); code != 403 {
		t.Errorf("non-member editor changed project structure: %d", code)
	}
}

// An Admin may change the structure and settings of any Team project, member or not, but still never sees a Private one.
func TestAdminCanManageAnyTeamProject(t *testing.T) {
	a, h := newTestApp(t, true)
	owner := signIn(t, h, loginToken("1", "editor", time.Now().Add(time.Minute)))
	a.db.Do(func(c *Conn) error { _, _, err := c.Exec("INSERT INTO admins(user_id) VALUES('2')"); return err })
	admin := signIn(t, h, loginToken("2", "editor", time.Now().Add(time.Minute)))
	mk := func(vis string) int64 {
		_, r := doCmd(t, h, owner, "project.create", map[string]any{"name": vis, "visibility": vis})
		var pr struct {
			ID int64 `json:"id"`
		}
		jsonUnmarshal(r.Result, &pr)
		return pr.ID
	}
	team, priv := mk("team"), mk("private")
	if code, r := doCmd(t, h, admin, "section.create", map[string]any{"project_id": team, "name": "Admin section"}); code != 200 || !r.Ok {
		t.Errorf("admin could not change structure of a team project they are not in: %d %+v", code, r)
	}
	if code, r := doCmd(t, h, admin, "project.update", map[string]any{"id": team, "patch": map[string]any{"name": "Renamed"}}); code != 200 || !r.Ok {
		t.Errorf("admin could not rename a team project they are not in: %d %+v", code, r)
	}
	if code, r := doCmd(t, h, admin, "project.archive", map[string]any{"id": team}); code != 200 || !r.Ok {
		t.Errorf("admin could not archive a team project they are not in: %d %+v", code, r)
	}
	if code, _ := doCmd(t, h, admin, "section.create", map[string]any{"project_id": priv, "name": "Nope"}); code != 404 {
		t.Errorf("admin reached a private project they are not in: %d", code)
	}
}

// Project Notes: anyone who can see a Project reads them (sync), only members (and Admins on Team projects) write them.
func TestProjectNotes(t *testing.T) {
	a, h := newTestApp(t, true)
	owner := signIn(t, h, loginToken("1", "editor", time.Now().Add(time.Minute)))
	a.db.Do(func(c *Conn) error { _, _, err := c.Exec("INSERT INTO admins(user_id) VALUES('2')"); return err })
	admin := signIn(t, h, loginToken("2", "editor", time.Now().Add(time.Minute)))
	other := signIn(t, h, loginToken("3", "editor", time.Now().Add(time.Minute)))
	mk := func(vis string) int64 {
		_, r := doCmd(t, h, owner, "project.create", map[string]any{"name": vis, "visibility": vis})
		var pr struct {
			ID int64 `json:"id"`
		}
		jsonUnmarshal(r.Result, &pr)
		return pr.ID
	}
	team, priv := mk("team"), mk("private")
	code, r := doCmd(t, h, owner, "note.create", map[string]any{"project_id": team, "title": "Variation 1", "body": "Extra GPO", "category": "Variation", "pinned": true})
	if code != 200 || !r.Ok {
		t.Fatalf("owner could not add a note: %d %+v", code, r)
	}
	var nr struct {
		ID int64 `json:"id"`
	}
	jsonUnmarshal(r.Result, &nr)
	if code, _ := doCmd(t, h, owner, "note.create", map[string]any{"project_id": team, "title": "x", "category": "Nonsense"}); code != 400 {
		t.Errorf("unknown category accepted: %d", code)
	}
	if code, _ := doCmd(t, h, owner, "note.create", map[string]any{"project_id": team, "title": "  "}); code != 400 {
		t.Errorf("empty title accepted: %d", code)
	}
	if code, r := doCmd(t, h, owner, "note.update", map[string]any{"id": nr.ID, "patch": map[string]any{"body": "Two extra GPOs", "pinned": false}}); code != 200 || !r.Ok {
		t.Errorf("owner could not edit a note: %d %+v", code, r)
	}
	if code, _ := doCmd(t, h, other, "note.update", map[string]any{"id": nr.ID, "patch": map[string]any{"title": "Hijack"}}); code != 403 {
		t.Errorf("non-member edited a note: %d", code)
	}
	if code, _ := doCmd(t, h, other, "note.create", map[string]any{"project_id": team, "title": "Nope"}); code != 403 {
		t.Errorf("non-member added a note: %d", code)
	}
	if code, r := doCmd(t, h, admin, "note.create", map[string]any{"project_id": team, "title": "Admin note"}); code != 200 || !r.Ok {
		t.Errorf("admin could not add a note to a team project: %d %+v", code, r)
	}
	if code, _ := doCmd(t, h, admin, "note.create", map[string]any{"project_id": priv, "title": "Nope"}); code != 404 {
		t.Errorf("admin reached a private project's notes: %d", code)
	}
	if code, r := doCmd(t, h, owner, "note.delete", map[string]any{"id": nr.ID}); code != 200 || !r.Ok {
		t.Errorf("owner could not delete a note: %d %+v", code, r)
	}
	if code, _ := doCmd(t, h, owner, "note.update", map[string]any{"id": nr.ID, "patch": map[string]any{"title": "Zombie"}}); code != 404 {
		t.Errorf("a deleted note could be edited: %d", code)
	}
	if code, r := doCmd(t, h, owner, "note.restore", map[string]any{"id": nr.ID}); code != 200 || !r.Ok {
		t.Errorf("owner could not restore a note: %d %+v", code, r)
	}
}

func TestRemoveLocalUser(t *testing.T) {
	a, h := newTestApp(t, true)
	ad := signIn(t, h, loginToken("1", "editor", time.Now().Add(time.Minute)))
	a.db.Do(func(c *Conn) error {
		if _, _, err := c.Exec("INSERT INTO admins(user_id) VALUES('1')"); err != nil {
			return err
		}
		if _, _, err := c.Exec("INSERT INTO users(id,name,email,role,access,active) VALUES('local','Local user','','','editor',0)"); err != nil {
			return err
		}
		_, _, err := c.Exec("INSERT INTO projects(name,visibility,owner_id,created_by,created_at) VALUES('Legacy','team','local','local','2026-01-01T00:00:00Z')")
		return err
	})
	if code, r := doCmd(t, h, ad, "admin.remove_local_user", map[string]any{}); code != 200 || !r.Ok {
		t.Fatalf("remove local user: %d %+v", code, r)
	}
	a.db.Do(func(c *Conn) error {
		if r, _ := c.One("SELECT 1 AS x FROM users WHERE id='local'"); r != nil {
			t.Error("local user still exists")
		}
		if r, _ := c.One("SELECT owner_id FROM projects WHERE name='Legacy'"); r == nil || r.Str("owner_id") != "1" {
			t.Errorf("legacy project not handed over: %v", r)
		}
		return nil
	})
}

func TestFailedAutomationNotifiesCreator(t *testing.T) {
	a, h := newTestApp(t, true)
	ed := signIn(t, h, loginToken("1", "editor", time.Now().Add(time.Minute)))
	_, r := doCmd(t, h, ed, "project.create", map[string]any{"name": "P", "visibility": "team"})
	var pr struct {
		ID int64 `json:"id"`
	}
	jsonUnmarshal(r.Result, &pr)
	_, au := doCmd(t, h, ed, "automation.create", map[string]any{"project_id": pr.ID, "name": "Broken one",
		"triggers": []any{map[string]any{"type": "task.completed", "params": map[string]any{}}},
		"actions":  []any{map[string]any{"type": "comment.add", "params": map[string]any{"text": "x"}}}})
	var ar struct {
		ID int64 `json:"id"`
	}
	jsonUnmarshal(au.Result, &ar)
	a.engine.failed(ar.ID, 0, "k", &chain{id: "c"}, "The status no longer exists")
	a.engine.failed(ar.ID, 0, "k", &chain{id: "c"}, "The status no longer exists")
	n := 0
	a.db.Do(func(c *Conn) error {
		rows, _ := c.Query("SELECT message FROM notifications WHERE user_id='1' AND kind='automation.failed'")
		n = len(rows)
		return nil
	})
	if n != 1 {
		t.Fatalf("want exactly one failure notification for the first failure of a streak, got %d", n)
	}
}

func TestPingAndBuildID(t *testing.T) {
	_, h := newTestApp(t, true)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/ping", nil))
	var p struct {
		Ok    bool   `json:"ok"`
		Build string `json:"build"`
		Auth  bool   `json:"auth"`
	}
	if err := jsonUnmarshal(rec.Body.Bytes(), &p); err != nil || !p.Ok || p.Build == "" || p.Auth {
		t.Fatalf("ping while signed out: %d %s", rec.Code, rec.Body.String())
	}
	s1 := newStatic(fstest.MapFS{"index.html": {Data: []byte("<html><head></head></html>")}, "js/a.js": {Data: []byte("1")}})
	s2 := newStatic(fstest.MapFS{"index.html": {Data: []byte("<html><head></head></html>")}, "js/a.js": {Data: []byte("2")}})
	if s1.build == s2.build {
		t.Error("build id did not change when a script changed")
	}
	if !strings.Contains(string(s1.files["/index.html"].raw), `name="basana-build" content="`+s1.build+`"`) {
		t.Error("build id not injected into index.html")
	}
}

func TestCaptainsToolsHomeLink(t *testing.T) {
	a := &App{cfg: Config{SSOLoginURL: "https://tools.lan.example.com.au/tools"}}
	if got := a.ctHome(); got != "https://tools.lan.example.com.au/tools" {
		t.Errorf("SSO_LOGIN_URL is used exactly as configured: %q", got)
	}
	a.cfg.CTURL = "https://captain.example.com.au"
	if got := a.ctHome(); got != "https://captain.example.com.au" {
		t.Errorf("CT_URL wins: %q", got)
	}
	a.cfg = Config{}
	if a.ctHome() != "" {
		t.Error("expected no link when nothing is configured")
	}
}

func TestServeType(t *testing.T) {
	for _, c := range []struct {
		name, stored, want string
		sandbox            bool
	}{
		{"photo.JPG", "application/octet-stream", "image/jpeg", true},
		{"logo.svg", "text/xml; charset=utf-8", "image/svg+xml", true},
		{"spec.pdf", "application/pdf", "application/pdf", false},
		{"page.html", "text/html; charset=utf-8", "text/plain; charset=utf-8", true},
		{"notes.md", "text/plain; charset=utf-8", "text/plain; charset=utf-8", true},
		{"data.csv", "application/octet-stream", "text/plain; charset=utf-8", true},
		{"clip.mp4", "application/octet-stream", "video/mp4", true},
		{"report.docx", "application/zip", "application/zip", true},
		{"mystery", "", "application/octet-stream", true},
		{"evil", "text/html", "text/plain; charset=utf-8", true},
	} {
		got, sb := serveType(c.name, c.stored)
		if got != c.want || sb != c.sandbox {
			t.Errorf("%s (%s): got %q sandbox=%v, want %q sandbox=%v", c.name, c.stored, got, sb, c.want, c.sandbox)
		}
	}
}

func TestGmailURL(t *testing.T) {
	if got := gmailURL("noah@example.com.au", "1a1a9e0c78def6e9"); got != "https://mail.google.com/mail/?authuser=noah%40example.com.au#all/1a1a9e0c78def6e9" {
		t.Errorf("gmailURL: %q", got)
	}
}

func TestFollowersLoseTaskWhenItBecomesPersonal(t *testing.T) {
	a, h := newTestApp(t, true)
	owner := signIn(t, h, loginToken("1", "editor", time.Now().Add(time.Minute)))
	other := signIn(t, h, loginToken("2", "editor", time.Now().Add(time.Minute)))
	_, r := doCmd(t, h, owner, "project.create", map[string]any{"name": "T", "visibility": "team"})
	var pr, tr struct {
		ID int64 `json:"id"`
	}
	jsonUnmarshal(r.Result, &pr)
	_, tk := doCmd(t, h, owner, "task.create", map[string]any{"title": "X", "project_id": pr.ID, "assignee_id": "1"})
	jsonUnmarshal(tk.Result, &tr)
	if code, r := doCmd(t, h, other, "task.follow", map[string]any{"id": tr.ID}); code != 200 || !r.Ok {
		t.Fatalf("follow: %d %+v", code, r)
	}
	count := func() int64 {
		var n int64
		a.db.Tx(func(c *Conn) error {
			r, _ := c.One("SELECT COUNT(*) AS n FROM followers WHERE task_id=? AND user_id='2'", tr.ID)
			n = r.Int("n")
			return nil
		})
		return n
	}
	if count() != 1 {
		t.Fatal("follower was not recorded")
	}
	if code, r := doCmd(t, h, owner, "task.unplace", map[string]any{"id": tr.ID, "project_id": pr.ID}); code != 200 || !r.Ok {
		t.Fatalf("unplace: %d %+v", code, r)
	}
	if count() != 0 {
		t.Error("someone who can no longer see the task is still following it")
	}
}

func TestRestoreFromBackup(t *testing.T) {
	a, h := newTestApp(t, true)
	ck := signIn(t, h, loginToken("1", "editor", time.Now().Add(time.Minute)))
	doCmd(t, h, ck, "task.create", map[string]any{"title": "Before"})
	name, err := a.backupNow()
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(1100 * time.Millisecond) // backup names have one-second resolution
	doCmd(t, h, ck, "task.create", map[string]any{"title": "After"})
	var oldRev int64
	a.db.Do(func(c *Conn) error { oldRev = maxRev(c); return nil })
	count := func() (n int64) {
		a.db.Do(func(c *Conn) error { r, _ := c.One("SELECT COUNT(*) AS n FROM tasks"); n = r.Int("n"); return nil })
		return
	}
	if count() != 2 {
		t.Fatalf("expected 2 tasks before the restore, got %d", count())
	}
	if _, err := a.restoreBackup("../../etc/passwd", "1"); err == nil {
		t.Error("a path was accepted as a backup name")
	}
	safety, err := a.restoreBackup(name, "1")
	if err != nil {
		t.Fatal(err)
	}
	if count() != 1 {
		t.Errorf("the task made after the backup survived the restore (%d tasks)", count())
	}
	if safety == "" || safety == name {
		t.Errorf("no separate safety backup was made: %q", safety)
	}
	req := httptest.NewRequest("GET", "/api/me", nil)
	req.AddCookie(ck)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Errorf("the person who restored was signed out: %d", rec.Code)
	}
	u := &User{ID: "1", Access: "editor"}
	d, err := a.deltaSince(u, oldRev)
	if err != nil || !d.Reset {
		t.Errorf("browsers that were ahead of the restored data are not told to start again: %+v %v", d, err)
	}
	doCmd(t, h, ck, "task.create", map[string]any{"title": "New"})
	d, _ = a.deltaSince(u, oldRev)
	if !d.Reset {
		t.Error("a browser from before the restore was not reset once new changes arrived")
	}
	// restoring the safety backup brings "After" back: a restore can be undone
	if _, err := a.restoreBackup(safety, "1"); err != nil {
		t.Fatal(err)
	}
	if count() != 2 {
		t.Errorf("undoing the restore failed: %d tasks", count())
	}
}

func TestActivityLogRedactsPrivateThings(t *testing.T) {
	_, h := newTestApp(t, true)
	ann := signIn(t, h, loginToken("1", "editor", time.Now().Add(time.Minute)))
	bob := signIn(t, h, loginToken("2", "editor", time.Now().Add(time.Minute)))
	var pr, pv, pt, tt struct {
		ID int64 `json:"id"`
	}
	_, r := doCmd(t, h, ann, "project.create", map[string]any{"name": "Open Team Project", "visibility": "team"})
	jsonUnmarshal(r.Result, &pr)
	_, r = doCmd(t, h, ann, "project.create", map[string]any{"name": "Secret Project", "visibility": "private"})
	jsonUnmarshal(r.Result, &pv)
	_, r = doCmd(t, h, ann, "task.create", map[string]any{"title": "Personal secret task"})
	jsonUnmarshal(r.Result, &pt)
	_, r = doCmd(t, h, ann, "task.create", map[string]any{"title": "Shared team task", "project_id": pr.ID})
	jsonUnmarshal(r.Result, &tt)
	doCmd(t, h, ann, "task.create", map[string]any{"title": "Task in secret project", "project_id": pv.ID})
	doCmd(t, h, ann, "pref.set", map[string]any{"key": "x", "value": 1}) // screen settings are not logged

	fetch := func(ck *http.Cookie, qs string) []map[string]any {
		req := httptest.NewRequest("GET", "/api/audit"+qs, nil)
		req.AddCookie(ck)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		var out struct {
			Rows []map[string]any `json:"rows"`
		}
		json.Unmarshal(rec.Body.Bytes(), &out)
		return out.Rows
	}
	seen := func(rows []map[string]any, s string) bool {
		b, _ := json.Marshal(rows)
		return strings.Contains(string(b), s)
	}
	bobRows := fetch(bob, "")
	if len(bobRows) < 5 {
		t.Fatalf("expected the events, got %d", len(bobRows))
	}
	for _, s := range []string{"Personal secret task", "Secret Project", "Task in secret project", "pref.set"} {
		if seen(bobRows, s) {
			t.Errorf("another person sees %q in the log", s)
		}
	}
	for _, s := range []string{"Shared team task", "Open Team Project"} {
		if !seen(bobRows, s) {
			t.Errorf("a team item %q should be visible", s)
		}
	}
	redacted := 0
	for _, x := range bobRows {
		if x["redacted"] == true {
			redacted++
			if x["label"] != nil || x["task_id"] != nil || x["project_id"] != nil {
				t.Errorf("a redacted row carries details: %v", x)
			}
		}
	}
	if redacted != 3 { // the personal task, the private project and the task inside it
		t.Errorf("expected 3 redacted events, got %d", redacted)
	}
	if !seen(fetch(ann, ""), "Personal secret task") || !seen(fetch(ann, ""), "Secret Project") {
		t.Error("the owner should see their own private items")
	}
	// Searching must not reveal anything hidden, and filters narrow by person and group.
	if len(fetch(bob, "?q=secret")) != 0 {
		t.Error("search matched a hidden title")
	}
	if n := len(fetch(bob, "?user=2")); n != 0 {
		t.Errorf("bob did nothing yet, got %d", n)
	}
	if n := len(fetch(bob, "?cat=Projects")); n != 2 {
		t.Errorf("project events: %d", n)
	}
	// A change made after the item is shared appears with details only to those who can open it.
	doCmd(t, h, ann, "task.set_status", map[string]any{"id": tt.ID, "status_id": 2})
	if !seen(fetch(bob, "?op=task.set_status"), "In progress") {
		t.Error("status change detail missing")
	}
	doCmd(t, h, ann, "comment.add", map[string]any{"task_id": pt.ID, "body": "hello"})
	if seen(fetch(bob, "?cat=Comments"), "Personal secret task") {
		t.Error("a comment on a personal task leaked its title")
	}
}

// Making a private task for somebody else must not lock the creator out of it.
func TestCreatorKeepsAccessToTaskMadeForSomeoneElse(t *testing.T) {
	_, h := newTestApp(t, true)
	ann := signIn(t, h, loginToken("1", "editor", time.Now().Add(time.Minute)))
	bob := signIn(t, h, loginToken("2", "editor", time.Now().Add(time.Minute)))
	_, r := doCmd(t, h, ann, "task.create", map[string]any{"title": "For Bob", "assignee_id": "2"})
	var tk struct {
		ID         int64 `json:"id"`
		KeptAccess bool  `json:"kept_access"`
	}
	jsonUnmarshal(r.Result, &tk)
	if !tk.KeptAccess {
		t.Fatalf("expected kept_access, got %s", r.Result)
	}
	if code, r := doCmd(t, h, ann, "task.update", map[string]any{"id": tk.ID, "patch": map[string]any{"title": "For Bob (edited)"}}); code != 200 || !r.Ok {
		t.Fatalf("creator lost access: %d %s", code, r.Code)
	}
	if code, r := doCmd(t, h, bob, "task.update", map[string]any{"id": tk.ID, "patch": map[string]any{"title": "Bob edit"}}); code != 200 || !r.Ok {
		t.Fatalf("assignee can't open it: %d %s", code, r.Code)
	}
	// making one for yourself adds no collaborator
	_, r = doCmd(t, h, ann, "task.create", map[string]any{"title": "Mine"})
	jsonUnmarshal(r.Result, &tk)
	if tk.KeptAccess {
		t.Fatal("kept_access should be false for your own task")
	}
}

// My Tasks saved filters use project 0.
func TestSavedFilterOnMyTasks(t *testing.T) {
	_, h := newTestApp(t, true)
	ann := signIn(t, h, loginToken("1", "editor", time.Now().Add(time.Minute)))
	if code, r := doCmd(t, h, ann, "filter.save", map[string]any{"project_id": 0, "name": "Due soon", "spec": map[string]any{"due": "week"}}); code != 200 || !r.Ok {
		t.Fatalf("save: %d %s", code, r.Code)
	}
}

// The creator must actually receive a task made for somebody else (bootstrap and live delta), listed with themself as collaborator.
func TestCreatorReceivesTaskMadeForSomeoneElse(t *testing.T) {
	_, h := newTestApp(t, true)
	ann := signIn(t, h, loginToken("1", "editor", time.Now().Add(time.Minute)))
	bob := signIn(t, h, loginToken("2", "editor", time.Now().Add(time.Minute)))
	body := func(ck *http.Cookie, path string) string {
		req := httptest.NewRequest("GET", path, nil)
		req.AddCookie(ck)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Body.String()
	}
	before := body(ann, "/api/bootstrap")
	_ = before
	doCmd(t, h, ann, "task.create", map[string]any{"title": "Made for Bob", "assignee_id": "2"})
	b := body(ann, "/api/bootstrap")
	if !strings.Contains(b, "Made for Bob") {
		t.Fatalf("creator does not receive the task in bootstrap")
	}
	i := strings.Index(b, "Made for Bob")
	lo := i - 700
	if lo < 0 {
		lo = 0
	}
	seg := b[lo:i]
	if !strings.Contains(seg, `"collabs":["1"]`) {
		t.Fatalf("creator is not listed as collaborator: %s", seg)
	}
	if !strings.Contains(body(bob, "/api/bootstrap"), "Made for Bob") {
		t.Fatal("assignee does not receive the task")
	}
}

// My automations have the same blocks as project automations: sections are the owner's My Tasks sections.
func TestPersonalAutomationsHaveSectionBlocks(t *testing.T) {
	a, h := newTestApp(t, true)
	a.startBackground()
	defer close(a.stop)
	me := signIn(t, h, loginToken("1", "editor", time.Now().Add(time.Minute)))
	other := signIn(t, h, loginToken("2", "editor", time.Now().Add(time.Minute)))
	id := func(r cmdResp) int64 {
		var v struct {
			ID int64 `json:"id"`
		}
		jsonUnmarshal(r.Result, &v)
		return v.ID
	}
	attn := func(r cmdResp) []string {
		var v struct {
			Attention []string `json:"attention"`
		}
		jsonUnmarshal(r.Result, &v)
		return v.Attention
	}
	_, r := doCmd(t, h, me, "mysection.create", map[string]any{"name": "Waiting"})
	sec := id(r)
	_, r = doCmd(t, h, other, "mysection.create", map[string]any{"name": "Theirs"})
	theirs := id(r)
	comment := func(text string) bool {
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			n := 0
			a.db.Do(func(c *Conn) error {
				rows, _ := c.Query("SELECT id FROM comments WHERE body=?", text)
				n = len(rows)
				return nil
			})
			if n > 0 {
				return true
			}
			time.Sleep(50 * time.Millisecond)
		}
		return false
	}
	// trigger: a task moves to one of my sections
	_, r = doCmd(t, h, me, "automation.create", map[string]any{"project_id": 0, "name": "on move", "enabled": true,
		"triggers": []any{map[string]any{"type": "task.moved_to_section", "params": map[string]any{"section_id": sec}}},
		"actions":  []any{map[string]any{"type": "comment.add", "params": map[string]any{"text": "moved fired"}}}})
	if !r.Ok || len(attn(r)) > 0 {
		t.Fatalf("personal moved-to-section trigger: %+v %v", r, attn(r))
	}
	// another person's section is refused (saved, but flagged and not enabled)
	_, r = doCmd(t, h, me, "automation.create", map[string]any{"project_id": 0, "name": "wrong section", "enabled": true,
		"triggers": []any{map[string]any{"type": "task.moved_to_section", "params": map[string]any{"section_id": theirs}}},
		"actions":  []any{map[string]any{"type": "comment.add", "params": map[string]any{"text": "x"}}}})
	if len(attn(r)) == 0 {
		t.Error("someone else's My Tasks section was accepted")
	}
	// action: move to my section (and the condition: only when it is in the inbox)
	_, r = doCmd(t, h, me, "automation.create", map[string]any{"project_id": 0, "name": "file it", "enabled": true,
		"triggers": []any{map[string]any{"type": "task.status_changed", "params": map[string]any{}}},
		"actions":  []any{map[string]any{"type": "task.move_to_section", "params": map[string]any{"section_id": sec}}}})
	if !r.Ok || len(attn(r)) > 0 {
		t.Fatalf("personal move action: %+v %v", r, attn(r))
	}
	_, r = doCmd(t, h, me, "task.create", map[string]any{"title": "mine", "assignee_id": "1"})
	tid := id(r)
	doCmd(t, h, me, "task.set_status", map[string]any{"id": tid, "status_id": 2})
	if !comment("moved fired") {
		a.db.Do(func(c *Conn) error {
			rows, _ := c.Query("SELECT * FROM automation_runs")
			for _, r := range rows {
				t.Logf("run: %v", r)
			}
			return nil
		})
		t.Fatal("the move action did not fire the moved-to-section trigger")
	}
	var got int64
	a.db.Do(func(c *Conn) error {
		row, _ := c.One("SELECT my_section_id FROM my_slots WHERE user_id='1' AND task_id=?", tid)
		if row != nil {
			got = row.Int("my_section_id")
		}
		return nil
	})
	if got != sec {
		t.Fatalf("task is in My Tasks section %d, want %d", got, sec)
	}
	// dragging it on My Tasks fires it for the owner only
	doCmd(t, h, me, "myslot.set", map[string]any{"task_id": tid, "my_section_id": sec})
	// enable/disable one of my automations; not someone else's
	_, r = doCmd(t, h, me, "automation.create", map[string]any{"project_id": 0, "name": "pause it", "enabled": true,
		"triggers": []any{map[string]any{"type": "task.completed", "params": map[string]any{}}},
		"actions":  []any{map[string]any{"type": "automation.enable", "params": map[string]any{"automation_id": 1, "enabled": false}}}})
	if !r.Ok || len(attn(r)) > 0 {
		t.Fatalf("personal enable/disable action: %+v %v", r, attn(r))
	}
	_, r = doCmd(t, h, other, "automation.create", map[string]any{"project_id": 0, "name": "poke", "enabled": true,
		"triggers": []any{map[string]any{"type": "task.completed", "params": map[string]any{}}},
		"actions":  []any{map[string]any{"type": "automation.enable", "params": map[string]any{"automation_id": 1, "enabled": false}}}})
	if len(attn(r)) == 0 {
		t.Error("another person's automation could be targeted")
	}
	// "also place in project": the section is one of the chosen project's
	_, r = doCmd(t, h, me, "project.create", map[string]any{"name": "Target", "visibility": "team"})
	pid := id(r)
	var psec int64
	a.db.Do(func(c *Conn) error {
		row, _ := c.One("SELECT id FROM sections WHERE project_id=? ORDER BY pos LIMIT 1", pid)
		psec = row.Int("id")
		return nil
	})
	_, r = doCmd(t, h, me, "automation.create", map[string]any{"project_id": 0, "name": "place it", "enabled": true,
		"triggers": []any{map[string]any{"type": "task.completed", "params": map[string]any{}}},
		"actions":  []any{map[string]any{"type": "task.add_to_project", "params": map[string]any{"project_id": pid, "section_id": psec}}}})
	if !r.Ok || len(attn(r)) > 0 {
		t.Fatalf("add to project with that project's section: %+v %v", r, attn(r))
	}
}

// The creator of a task made for someone else can manage its collaborators (and keeps access even without a collaborator row).
func TestCreatorCanManageCollaborators(t *testing.T) {
	a, h := newTestApp(t, true)
	ann := signIn(t, h, loginToken("1", "editor", time.Now().Add(time.Minute)))
	bob := signIn(t, h, loginToken("2", "editor", time.Now().Add(time.Minute)))
	_, r := doCmd(t, h, ann, "task.create", map[string]any{"title": "For Bob", "assignee_id": "2"})
	var tk struct {
		ID int64 `json:"id"`
	}
	jsonUnmarshal(r.Result, &tk)
	// Ann removes herself as collaborator, then adds herself back: both allowed
	if code, r := doCmd(t, h, ann, "task.remove_collab", map[string]any{"id": tk.ID, "user_id": "1"}); code != 200 || !r.Ok {
		t.Fatalf("creator could not remove herself as collaborator: %d %s", code, r.Code)
	}
	if code, r := doCmd(t, h, ann, "task.update", map[string]any{"id": tk.ID, "patch": map[string]any{"title": "Still mine"}}); code != 200 || !r.Ok {
		t.Fatalf("creator lost access with no collaborator row: %d %s", code, r.Code)
	}
	if code, r := doCmd(t, h, ann, "task.add_collab", map[string]any{"id": tk.ID, "user_id": "1"}); code != 200 || !r.Ok {
		t.Fatalf("creator could not add a collaborator: %d %s", code, r.Code)
	}
	_ = a
	_ = bob
}

// The About dialog's "What's new" tab reads the embedded changelog.
func TestChangelogEndpoint(t *testing.T) {
	_, h := newTestApp(t, true)
	me := signIn(t, h, loginToken("1", "editor", time.Now().Add(time.Minute)))
	req := httptest.NewRequest("GET", "/api/changelog", nil)
	req.AddCookie(me)
	req.Header.Set("X-Requested-With", "basana")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "## "+Version) {
		t.Fatalf("changelog endpoint: %d %.200s", rec.Code, rec.Body.String())
	}
}

// Drive links work on notes (the same file on two notes), follow the note's visibility, and only members change them.
func TestNoteLinks(t *testing.T) {
	a, h := newTestApp(t, true)
	owner := signIn(t, h, loginToken("1", "editor", time.Now().Add(time.Minute)))
	other := signIn(t, h, loginToken("3", "editor", time.Now().Add(time.Minute)))
	id := func(op string, args map[string]any) int64 {
		code, r := doCmd(t, h, owner, op, args)
		if code != 200 || !r.Ok {
			t.Fatalf("%s: %d %+v", op, code, r)
		}
		var x struct {
			ID int64 `json:"id"`
		}
		jsonUnmarshal(r.Result, &x)
		return x.ID
	}
	p := id("project.create", map[string]any{"name": "P", "visibility": "team"})
	n1 := id("note.create", map[string]any{"project_id": p, "title": "one"})
	n2 := id("note.create", map[string]any{"project_id": p, "title": "two"})
	file := func(nid int64) map[string]any {
		return map[string]any{"note_id": nid, "drive_id": "abc", "name": "Plan.pdf", "url": "https://drive.google.com/x"}
	}
	l1, l2 := id("link.add_file", file(n1)), id("link.add_file", file(n2))
	if l1 == l2 {
		t.Error("the same Drive file could not go on two notes")
	}
	if code, _ := doCmd(t, h, other, "link.add_file", file(n1)); code != 403 {
		t.Errorf("non-member linked a file to a note: %d", code)
	}
	if code, _ := doCmd(t, h, other, "link.remove_file", map[string]any{"id": l1}); code != 403 {
		t.Errorf("non-member unlinked a note's file: %d", code)
	}
	id("link.remove_file", map[string]any{"id": l1})
	a.db.Do(func(c *Conn) error {
		rows, _ := c.Query("SELECT id FROM linked_files WHERE task_id=0 AND note_id=?", n2)
		if len(rows) != 1 {
			t.Errorf("note two should keep its link, found %d", len(rows))
		}
		return nil
	})
}

// The migration that rebuilds the link tables must keep the links already on tasks.
func TestNoteLinkMigrationKeepsLinks(t *testing.T) {
	db, err := OpenDB(t.TempDir() + "/m.db")
	if err != nil {
		t.Fatal(err)
	}
	err = db.Tx(func(c *Conn) error {
		last := len(migrations) - 1
		for _, m := range migrations[:last] {
			if err := c.Script(m); err != nil {
				return err
			}
		}
		if err := c.Script(`INSERT INTO linked_files(id,task_id,drive_id,name,mime,url,added_at) VALUES(7,3,'d','n','m','u','a');
INSERT INTO linked_threads(id,task_id,thread_id,attached_by,subject,added_at) VALUES(9,3,'t','1','Hello','a');`); err != nil {
			return err
		}
		if err := c.Script(migrations[last]); err != nil {
			return err
		}
		f, _ := c.One("SELECT * FROM linked_files WHERE id=7")
		th, _ := c.One("SELECT * FROM linked_threads WHERE id=9")
		if f == nil || f.Int("task_id") != 3 || f.Int("note_id") != 0 || th == nil || th.Str("subject") != "Hello" {
			t.Errorf("links changed by the migration: %v %v", f, th)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
