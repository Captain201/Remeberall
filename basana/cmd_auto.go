package main

// Automation, Snippet and Library commands (docs/05 section 3.6).

import (
	"encoding/json"
	"strings"
)

func init() {
	reg("automation.create", cmdAutoCreate)
	reg("automation.update", cmdAutoUpdate)
	reg("automation.set_enabled", cmdAutoEnable)
	reg("automation.delete", cmdAutoDelete)
	reg("automation.import", cmdAutoImport)
	reg("automation.test", cmdAutoTest)
	reg("snippet.save", cmdSnippetSave)
	reg("snippet.update", cmdSnippetUpdate)
	reg("snippet.delete", cmdSnippetDelete)
	reg("library.publish", cmdLibPublish)
	reg("library.update", cmdLibUpdate)
	reg("library.delete", cmdLibDelete)
}

func issuesErr(is *Issues) error {
	return &CmdErr{400, "invalid", is.Errors[0], map[string]any{"errors": is.Errors}}
}

func decodeBlocks(v any) ([]Block, error) {
	b, _ := json.Marshal(v)
	var out []Block
	if v == nil {
		return out, nil
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, bad("triggers", "Those blocks aren't valid")
	}
	return out, nil
}

func condJSON(v any) json.RawMessage {
	if v == nil {
		return json.RawMessage("null")
	}
	b, _ := json.Marshal(v)
	return b
}

func (cx *Cx) autoFor(id int64) (Row, error) {
	au := cx.q1("SELECT * FROM automations WHERE id=?", id)
	if au == nil {
		return nil, notFound("Automation")
	}
	if au.Int("project_id") == 0 { // personal automation: only its owner (or the system) may touch it
		if !cx.sys && au.Str("created_by") != cx.actor {
			return nil, notFound("Automation")
		}
		return au, nil
	}
	if _, err := cx.memberProject(au.Int("project_id")); err != nil {
		return nil, err
	}
	return au, nil
}

// memberOrPersonal checks the right to work in a Project, or (pid 0) in the person's own My automations.
func (cx *Cx) memberOrPersonal(pid int64) error {
	if pid == 0 {
		return nil
	}
	_, err := cx.memberProject(pid)
	return err
}

func (cx *Cx) saveAuto(id, pid int64, name string, trigs []Block, cond json.RawMessage, acts []Block, wantEnabled bool, newRow bool) (int64, *Issues, error) {
	name = strings.TrimSpace(name)
	is := cx.validateAuto(pid, name, trigs, cond, acts)
	if len(is.Errors) > 0 {
		return 0, is, issuesErr(is)
	}
	if cx.q1("SELECT 1 AS x FROM automations WHERE project_id=? AND lower(name)=lower(?) AND id<>? AND (project_id<>0 OR created_by=?)", pid, name, id, cx.actor) != nil {
		return 0, is, bad("name", "This project already has an automation with that name")
	}
	tb, _ := json.Marshal(trigs)
	ab, _ := json.Marshal(acts)
	cs := string(cond)
	if strings.TrimSpace(cs) == "" {
		cs = "null"
	}
	en := btoi(wantEnabled && len(is.Attention) == 0)
	if newRow {
		id = cx.exec(`INSERT INTO automations(project_id,name,enabled,triggers,conditions,actions,created_by,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?)`,
			pid, name, en, string(tb), cs, string(ab), cx.actor, cx.now, cx.now)
	} else {
		cx.exec("UPDATE automations SET name=?,triggers=?,conditions=?,actions=?,updated_at=? WHERE id=?", name, string(tb), cs, string(ab), cx.now, id)
		if en == 0 && len(is.Attention) > 0 {
			cx.exec("UPDATE automations SET enabled=0 WHERE id=?", id)
		}
	}
	cx.touch("automations", id)
	return id, is, nil
}

func cmdAutoCreate(cx *Cx, a Args) (any, error) {
	pid := a.Int("project_id")
	if err := cx.memberOrPersonal(pid); err != nil {
		return nil, err
	}
	trigs, err := decodeBlocks(a["triggers"])
	if err != nil {
		return nil, err
	}
	acts, err := decodeBlocks(a["actions"])
	if err != nil {
		return nil, bad("actions", "Those blocks aren't valid")
	}
	en := true
	if a.Has("enabled") {
		en = a.Bool("enabled")
	}
	id, is, err := cx.saveAuto(0, pid, a.Raw("name"), trigs, condJSON(a["conditions"]), acts, en, true)
	if err != nil {
		return nil, err
	}
	return map[string]any{"id": id, "attention": nonNil(is.Attention)}, nil
}

func cmdAutoUpdate(cx *Cx, a Args) (any, error) {
	au, err := cx.autoFor(a.Int("id"))
	if err != nil {
		return nil, err
	}
	patch := a.Map("patch")
	name := au.Str("name")
	if v, ok := patch["name"]; ok {
		name = toStr(v)
	}
	var trigs, acts []Block
	json.Unmarshal([]byte(au.Str("triggers")), &trigs)
	json.Unmarshal([]byte(au.Str("actions")), &acts)
	cond := json.RawMessage(au.Str("conditions"))
	if v, ok := patch["triggers"]; ok {
		if trigs, err = decodeBlocks(v); err != nil {
			return nil, err
		}
	}
	if v, ok := patch["actions"]; ok {
		if acts, err = decodeBlocks(v); err != nil {
			return nil, err
		}
	}
	if v, ok := patch["conditions"]; ok {
		cond = condJSON(v)
	}
	_, is, err := cx.saveAuto(au.Int("id"), au.Int("project_id"), name, trigs, cond, acts, au.Int("enabled") == 1, false)
	if err != nil {
		return nil, err
	}
	return map[string]any{"attention": nonNil(is.Attention)}, nil
}

func cmdAutoEnable(cx *Cx, a Args) (any, error) {
	au, err := cx.autoFor(a.Int("id"))
	if err != nil {
		return nil, err
	}
	id := au.Int("id")
	if !a.Bool("enabled") {
		cx.exec("UPDATE automations SET enabled=0 WHERE id=?", id)
		cx.touch("automations", id)
		return nil, nil
	}
	var trigs, acts []Block
	json.Unmarshal([]byte(au.Str("triggers")), &trigs)
	json.Unmarshal([]byte(au.Str("actions")), &acts)
	is := cx.validateAuto(au.Int("project_id"), au.Str("name"), trigs, json.RawMessage(au.Str("conditions")), acts)
	if len(is.Errors) > 0 {
		return nil, issuesErr(is)
	}
	if len(is.Attention) > 0 {
		return nil, &CmdErr{409, "conflict", "Fix this first: " + is.Attention[0], map[string]any{"attention": nonNil(is.Attention)}}
	}
	cx.exec("UPDATE automations SET enabled=1,paused_reason=NULL,paused_at=NULL,fail_streak=0 WHERE id=?", id)
	cx.touch("automations", id)
	return nil, nil
}

func cmdAutoDelete(cx *Cx, a Args) (any, error) {
	au, err := cx.autoFor(a.Int("id"))
	if err != nil {
		return nil, err
	}
	cx.exec("DELETE FROM automations WHERE id=?", au.Int("id"))
	cx.touch("automations", au.Int("id"))
	return nil, nil
}

func cmdAutoImport(cx *Cx, a Args) (any, error) {
	pid := a.Int("project_id")
	if err := cx.memberOrPersonal(pid); err != nil {
		return nil, err
	}
	var body json.RawMessage
	switch {
	case a.Int("from_automation_id") != 0:
		src, err := cx.autoFor(a.Int("from_automation_id"))
		if err != nil {
			return nil, err
		}
		body = cx.exportAutomation(src)
	case a.Int("library_id") != 0:
		l := cx.q1("SELECT body FROM library_automations WHERE id=?", a.Int("library_id"))
		if l == nil {
			return nil, notFound("Library automation")
		}
		body = json.RawMessage(l.Str("body"))
	default:
		return nil, bad("library_id", "Choose an automation to copy")
	}
	id, is, err := cx.importAutomationBody(pid, body, "")
	if err != nil {
		return nil, err
	}
	return map[string]any{"id": id, "attention": nonNil(is.Attention)}, nil
}

func cmdAutoTest(cx *Cx, a Args) (any, error) {
	au, err := cx.autoFor(a.Int("id"))
	if err != nil {
		return nil, err
	}
	var trigs []Block
	json.Unmarshal([]byte(au.Str("triggers")), &trigs)
	ev := Event{Type: "task.updated", ProjectID: au.Int("project_id"), Actor: cx.actor, Data: map[string]any{}}
	if len(trigs) > 0 {
		ev.Type = trigs[0].Type
	}
	if tid := a.Int("task_id"); tid != 0 {
		if _, err := cx.taskFor(tid, false); err != nil {
			return nil, err
		}
		ev.TaskID = tid
	}
	cx.c.Exec("SAVEPOINT dry")
	cx2 := cx.app.newCx(cx.c, pseudoUser(au), true, newChain())
	cx2.actor = "automation:" + sk(au.Int("id"))
	var out runOutcome
	var rerr error
	func() {
		defer func() {
			if p := recover(); p != nil {
				if e, ok := p.(error); ok {
					rerr = e
					return
				}
				panic(p)
			}
		}()
		out, rerr = cx.app.engine.execute(cx2, au, ev, true)
	}()
	cx.c.Exec("ROLLBACK TO dry")
	cx.c.Exec("RELEASE dry")
	if rerr != nil {
		msg := rerr.Error()
		if ce, ok := rerr.(*CmdErr); ok {
			msg = ce.Msg
		}
		return map[string]any{"result": "failed", "detail": msg, "effects": []string{}}, nil
	}
	if out.effects == nil {
		out.effects = []string{}
	}
	return map[string]any{"result": out.result, "detail": out.detail, "effects": out.effects}, nil
}

// ---------- snippets ----------

func cmdSnippetSave(cx *Cx, a Args) (any, error) {
	kind, name := a.Str("kind"), a.Str("name")
	if kind != "trigger" && kind != "condition" && kind != "action" {
		return nil, bad("kind", "Snippets hold triggers, conditions or actions")
	}
	if err := cx.requireLen("name", name, 1, 80); err != nil {
		return nil, err
	}
	b, _ := json.Marshal(a["body"])
	if len(b) > 20000 || len(b) < 2 {
		return nil, bad("body", "That snippet is empty or too large")
	}
	id := cx.exec("INSERT INTO snippets(kind,name,body,created_by,created_at) VALUES(?,?,?,?,?)", kind, name, string(b), cx.actor, cx.now)
	cx.touch("snippets", id)
	return map[string]any{"id": id}, nil
}

func (cx *Cx) ownedRow(table string, id int64, label string) (Row, error) {
	r := cx.q1("SELECT * FROM "+table+" WHERE id=?", id)
	if r == nil {
		return nil, notFound(label)
	}
	if r.Str("created_by") != cx.actor && !cx.u.Admin {
		return nil, forbid("Only the person who saved it, or an Admin, can change this")
	}
	return r, nil
}

func cmdSnippetUpdate(cx *Cx, a Args) (any, error) {
	r, err := cx.ownedRow("snippets", a.Int("id"), "Snippet")
	if err != nil {
		return nil, err
	}
	if a.Has("name") {
		if err := cx.requireLen("name", a.Str("name"), 1, 80); err != nil {
			return nil, err
		}
		cx.exec("UPDATE snippets SET name=? WHERE id=?", a.Str("name"), r.Int("id"))
	}
	if a.Has("body") {
		b, _ := json.Marshal(a["body"])
		if len(b) > 20000 {
			return nil, bad("body", "That snippet is too large")
		}
		cx.exec("UPDATE snippets SET body=? WHERE id=?", string(b), r.Int("id"))
	}
	cx.touch("snippets", r.Int("id"))
	return nil, nil
}

func cmdSnippetDelete(cx *Cx, a Args) (any, error) {
	r, err := cx.ownedRow("snippets", a.Int("id"), "Snippet")
	if err != nil {
		return nil, err
	}
	cx.exec("DELETE FROM snippets WHERE id=?", r.Int("id"))
	cx.touch("snippets", r.Int("id"))
	return nil, nil
}

// ---------- library ----------

func cmdLibPublish(cx *Cx, a Args) (any, error) {
	au, err := cx.autoFor(a.Int("automation_id"))
	if err != nil {
		return nil, err
	}
	name := a.Str("name")
	if name == "" {
		name = au.Str("name")
	}
	if err := cx.requireLen("name", name, 1, 100); err != nil {
		return nil, err
	}
	body := cx.exportAutomation(au)
	var d autoDef
	json.Unmarshal(body, &d)
	d.Name = name
	body, _ = json.Marshal(d)
	id := cx.exec("INSERT INTO library_automations(name,description,body,created_by,created_at) VALUES(?,?,?,?,?)", name, a.Raw("description"), string(body), cx.actor, cx.now)
	cx.touch("library", id)
	return map[string]any{"id": id}, nil
}

func cmdLibUpdate(cx *Cx, a Args) (any, error) {
	r, err := cx.ownedRow("library_automations", a.Int("id"), "Library automation")
	if err != nil {
		return nil, err
	}
	if a.Has("name") {
		if err := cx.requireLen("name", a.Str("name"), 1, 100); err != nil {
			return nil, err
		}
		cx.exec("UPDATE library_automations SET name=? WHERE id=?", a.Str("name"), r.Int("id"))
	}
	if a.Has("description") {
		cx.exec("UPDATE library_automations SET description=? WHERE id=?", a.Raw("description"), r.Int("id"))
	}
	if a.Has("body") { // full edit of the definition (Admin or the person who saved it)
		b, _ := json.Marshal(a["body"])
		var d autoDef
		if err := json.Unmarshal(b, &d); err != nil {
			return nil, bad("body", "That definition isn't valid")
		}
		if len(d.Triggers) == 0 || len(d.Actions) == 0 || len(d.Actions) > 20 {
			return nil, bad("body", "Add at least one trigger and one action (up to 20 actions)")
		}
		for _, t := range d.Triggers {
			if trigByType[t.Type] == nil {
				return nil, bad("body", "Unknown trigger "+t.Type)
			}
		}
		for _, x := range d.Actions {
			if actByType[x.Type] == nil {
				return nil, bad("body", "Unknown action "+x.Type)
			}
		}
		if len(d.Conditions) == 0 {
			d.Conditions = json.RawMessage("null")
		}
		d.Name = r.Str("name")
		if a.Has("name") {
			d.Name = a.Str("name")
		}
		nb, _ := json.Marshal(d)
		cx.exec("UPDATE library_automations SET body=? WHERE id=?", string(nb), r.Int("id"))
	}
	cx.touch("library", r.Int("id"))
	return nil, nil
}

func cmdLibDelete(cx *Cx, a Args) (any, error) {
	r, err := cx.ownedRow("library_automations", a.Int("id"), "Library automation")
	if err != nil {
		return nil, err
	}
	cx.exec("DELETE FROM library_automations WHERE id=?", r.Int("id"))
	cx.touch("library", r.Int("id"))
	return nil, nil
}
