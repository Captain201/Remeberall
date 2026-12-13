package main

// Automation engine (docs/09): one worker, one transaction per run, chain guard, rate pause, failure pause.
// Conditions and actions run through the same command helpers as people do, with the Project's rights (cx.sys).

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"
)

type chain struct {
	id    string
	depth int
	ran   map[int64]bool
	by    string // the person whose action started this chain (empty for the scheduler); they get the run toast
}

func newChain() *chain { return &chain{id: uuid4(), ran: map[int64]bool{}} }

type job struct {
	autoID int64
	ev     Event
	key    string
}

type runReq struct {
	evs  []Event
	ch   *chain
	jobs []job
}

type Engine struct {
	a    *App
	q    chan runReq
	mu   sync.Mutex
	pend map[string]*pendingRuns
}

func newEngine(a *App) *Engine {
	return &Engine{a: a, q: make(chan runReq, 4096), pend: map[string]*pendingRuns{}}
}

func (e *Engine) enqueue(evs []Event, ch *chain) {
	select {
	case e.q <- runReq{evs: evs, ch: ch}:
	default:
		log.Printf("[auto] queue full: events dropped")
	}
}

func (e *Engine) enqueueJobs(jobs []job) {
	select {
	case e.q <- runReq{jobs: jobs}:
	default:
		log.Printf("[auto] queue full: jobs dropped")
	}
}

func (e *Engine) loop(stop <-chan struct{}) {
	for {
		select {
		case <-stop:
			return
		case r := <-e.q:
			func() {
				defer func() {
					if p := recover(); p != nil {
						log.Printf("[auto] panic: %v", p)
					}
				}()
				if r.ch == nil {
					r.ch = newChain()
				}
				for _, ev := range r.evs {
					e.handle(ev, r.ch)
				}
				for _, j := range r.jobs {
					var au Row
					e.a.db.Do(func(c *Conn) error {
						au, _ = c.One("SELECT * FROM automations WHERE id=? AND enabled=1", j.autoID)
						return nil
					})
					if au != nil {
						e.runOne(au, j.ev, newChain(), j.key)
					}
				}
			}()
		}
	}
}

// projectsFor lists the Projects whose Automations may react to an event.
func (e *Engine) projectsFor(ev Event) []int64 {
	if ev.Type == "task.added_to_project" || ev.Type == "task.moved_to_section" || ev.TaskID == 0 {
		if ev.ProjectID != 0 {
			return []int64{ev.ProjectID}
		}
		return nil
	}
	var out []int64
	e.a.db.Do(func(c *Conn) error {
		cur := ev.TaskID
		for i := 0; i < 50 && cur != 0; i++ {
			rows, _ := c.Query("SELECT project_id FROM placements WHERE task_id=?", cur)
			for _, r := range rows {
				out = append(out, r.Int("project_id"))
			}
			if len(out) > 0 {
				return nil
			}
			p, _ := c.One("SELECT parent_id FROM tasks WHERE id=?", cur)
			if p == nil {
				break
			}
			cur = p.Int("parent_id")
		}
		return nil
	})
	return out
}

// handlePersonal runs My automations: an owner's automations react to tasks assigned to them, or personal
// tasks they created.
func (e *Engine) handlePersonal(ev Event, ch *chain) {
	if ev.TaskID == 0 {
		return
	}
	var list []Row
	e.a.db.Do(func(c *Conn) error {
		t, _ := c.One("SELECT assignee_id,creator_id,deleted_at FROM tasks WHERE id=?", ev.TaskID)
		if t == nil {
			return nil
		}
		personal := false
		if r, _ := c.One("SELECT COUNT(*) AS n FROM placements WHERE task_id=?", ev.TaskID); r != nil && r.Int("n") == 0 {
			personal = true
		}
		rows, _ := c.Query("SELECT * FROM automations WHERE project_id=0 AND enabled=1 ORDER BY id")
		for _, au := range rows {
			o := au.Str("created_by")
			if su := pStr(ev.Data, "slot_user"); su != "" { // a My Tasks section move: only the person who made it, for any task they arranged
				if o == su {
					list = append(list, au)
				}
				continue
			}
			if o != "" && (t.Str("assignee_id") == o || (personal && t.Str("creator_id") == o)) {
				list = append(list, au)
			}
		}
		return nil
	})
	for _, au := range list {
		var trigs []Block
		json.Unmarshal([]byte(au.Str("triggers")), &trigs)
		for _, t := range trigs {
			if matchTrigger(t, ev) {
				e.runOne(au, ev, ch, t.Type)
				break
			}
		}
	}
}

func (e *Engine) handle(ev Event, ch *chain) {
	if ch.by == "" && ev.Actor != "" && ev.Actor != "system" && !strings.HasPrefix(ev.Actor, "automation:") {
		ch.by = ev.Actor
	}
	defer e.handlePersonal(ev, ch)
	for _, pid := range e.projectsFor(ev) {
		var list []Row
		e.a.db.Do(func(c *Conn) error {
			list, _ = c.Query("SELECT * FROM automations WHERE project_id=? AND enabled=1 ORDER BY id", pid)
			return nil
		})
		for _, au := range list {
			var trigs []Block
			json.Unmarshal([]byte(au.Str("triggers")), &trigs)
			for _, t := range trigs {
				if matchTrigger(t, ev) {
					e.runOne(au, ev, ch, t.Type)
					break
				}
			}
		}
	}
}

func matchTrigger(t Block, ev Event) bool {
	if t.Type != ev.Type {
		return false
	}
	p, d := t.Params, ev.Data
	if p == nil {
		return true
	}
	eqID := func(pk, dk string) bool {
		want := pInt(p, pk)
		return want == 0 || want == pInt(d, dk)
	}
	switch t.Type {
	case "task.created", "task.added_to_project", "task.moved_to_section":
		if want := pInt(p, "project_id"); t.Type == "task.added_to_project" && want != 0 && want != ev.ProjectID {
			return false // My automations can limit "added to a project" to one project
		}
		return eqID("section_id", "section_id")
	case "task.status_changed":
		if !eqID("from_id", "from") || !eqID("to_id", "to") {
			return false
		}
		if tt := pStr(p, "to_type"); tt != "" && tt != pStr(d, "to_type") {
			return false
		}
	case "task.assigned":
		if b, _ := p["unassigned"].(bool); b {
			return d["unassigned"] == true
		}
		if to := pStr(p, "to"); to != "" && to != "anyone" && !strings.Contains(to, ".") && to != pStr(d, "user") {
			return false
		}
	case "task.field_changed":
		if !eqID("field_id", "field") {
			return false
		}
		if want, ok := p["to"]; ok && want != nil && want != "" && toJSON(want) != toJSON(d["to"]) {
			return false
		}
	case "comment.added":
		if by := pStr(p, "by"); by != "" && !strings.Contains(by, ".") && by != pStr(map[string]any{"by": ev.Actor}, "by") {
			return false
		}
		if b, _ := p["mentions"].(bool); b {
			if l, _ := d["mentions"].([]string); len(l) == 0 {
				return false
			}
		}
	case "comment.mention":
		if u := pStr(p, "user"); u != "" && !strings.Contains(u, ".") && u != pStr(d, "user") {
			return false
		}
	}
	return true
}

type runOutcome struct {
	result  string // ok | skipped
	detail  string
	effects []string
	taskID  int64
}

var errCreator = errors.New("creator no longer permitted")

func pseudoUser(au Row) *User {
	return &User{ID: "automation:" + sk(au.Int("id")), Name: "Automation: " + au.Str("name"), Access: "editor", Role: "automation"}
}

func (e *Engine) runOne(au Row, ev Event, ch *chain, key string) {
	a := e.a
	aid := au.Int("id")
	if ch.depth >= a.cfg.MaxDepth {
		e.logRun(aid, ev.TaskID, key, ch, "skipped", "chain too deep")
		return
	}
	if ch.ran[aid] {
		e.logRun(aid, ev.TaskID, key, ch, "skipped", "already ran in this chain")
		return
	}
	ch.ran[aid] = true
	var recent int64
	a.db.Do(func(c *Conn) error {
		r, _ := c.One("SELECT COUNT(*) AS n FROM automation_runs WHERE automation_id=? AND at>? AND result IN('ok','failed')", aid, time.Now().Add(-time.Minute).UTC().Format(time.RFC3339))
		recent = r.Int("n")
		return nil
	})
	if recent >= int64(a.cfg.RatePerMin) {
		e.pause(aid, fmt.Sprintf("Ran %d times in a minute", recent+1), ev.TaskID, key, ch)
		return
	}
	child := &chain{id: ch.id, depth: ch.depth + 1, ran: ch.ran, by: ch.by}
	var cx *Cx
	var out runOutcome
	err := a.db.Tx(func(c *Conn) (err error) {
		defer func() {
			if p := recover(); p != nil {
				if pe, ok := p.(error); ok {
					err = pe
					return
				}
				panic(p)
			}
		}()
		cx = a.newCx(c, pseudoUser(au), true, child)
		cx.actor = "automation:" + sk(aid)
		o, err := e.execute(cx, au, ev, false)
		if err != nil {
			return err
		}
		out = o
		c.Exec("INSERT INTO automation_runs(automation_id,at,task_id,trigger_key,chain_id,depth,result,detail) VALUES(?,?,?,?,?,?,?,?)",
			aid, nowUTC(), nullI(ev.TaskID), key, ch.id, ch.depth, o.result, trunc(o.detail, 500))
		if o.result == "ok" && au.Int("fail_streak") > 0 {
			c.Exec("UPDATE automations SET fail_streak=0 WHERE id=?", aid)
		}
		return cx.flushNotes()
	})
	if err != nil {
		msg := err.Error()
		var ce *CmdErr
		if errors.As(err, &ce) {
			msg = ce.Msg
		}
		if errors.Is(err, errCreator) {
			e.pause(aid, "The creator can no longer run this automation (they left the project or lost editor access)", ev.TaskID, key, ch)
			return
		}
		e.failed(aid, ev.TaskID, key, ch, msg)
		return
	}
	a.afterCommit(cx)
	if out.result == "ok" {
		e.report(ch, aid, ev.TaskID, "ok", out.detail)
	}
}

func nullI(n int64) any {
	if n == 0 {
		return nil
	}
	return n
}

func (e *Engine) logRun(aid, taskID int64, key string, ch *chain, result, detail string) {
	e.a.db.Tx(func(c *Conn) error {
		c.Exec("INSERT INTO automation_runs(automation_id,at,task_id,trigger_key,chain_id,depth,result,detail) VALUES(?,?,?,?,?,?,?,?)",
			aid, nowUTC(), nullI(taskID), key, ch.id, ch.depth, result, trunc(detail, 500))
		return nil
	})
}

func (e *Engine) failed(aid, taskID int64, key string, ch *chain, msg string) {
	streak := int64(0)
	e.a.db.Tx(func(c *Conn) error {
		c.Exec("INSERT INTO automation_runs(automation_id,at,task_id,trigger_key,chain_id,depth,result,detail) VALUES(?,?,?,?,?,?,?,?)",
			aid, nowUTC(), nullI(taskID), key, ch.id, ch.depth, "failed", trunc(msg, 500))
		c.Exec("UPDATE automations SET fail_streak=fail_streak+1 WHERE id=?", aid)
		r, _ := c.One("SELECT fail_streak FROM automations WHERE id=?", aid)
		streak = r.Int("fail_streak")
		return nil
	})
	if streak >= 5 {
		e.pause(aid, "Failed 5 times in a row. Last problem: "+msg, taskID, key, ch)
	} else if streak >= 1 {
		e.report(ch, aid, taskID, "failed", msg)
	}
	if streak == 1 { // first failure of a run of failures: tell the creator once, so it is never silent
		e.tellCreator(aid, "automation.failed", "Automation couldn't run: ", msg, taskID)
	}
}

// tellCreator sends a notification about an Automation to the person who built it.
func (e *Engine) tellCreator(aid int64, kind, titlePrefix, msg string, taskID int64) {
	var cx *Cx
	err := e.a.db.Tx(func(c *Conn) error {
		au, _ := c.One("SELECT * FROM automations WHERE id=?", aid)
		if au == nil || au.Str("created_by") == "" || au.Str("created_by") == "system" {
			return nil
		}
		cx = e.a.newCx(c, pseudoUser(au), true, nil)
		cx.actor = "automation:" + sk(aid)
		n := Note{Kind: kind, To: []string{au.Str("created_by")}, TaskID: taskID, Title: titlePrefix + au.Str("name"), Message: msg + " It will keep trying; after 5 failures in a row it pauses."}
		if pid := au.Int("project_id"); pid != 0 {
			n.ProjectID, n.Link = pid, "/?project="+sk(pid)+"&tab=automations"
		} else {
			n.Link = "/automations"
		}
		cx.notify(n)
		return cx.flushNotes()
	})
	if err == nil && cx != nil {
		e.a.afterCommit(cx)
	}
}

// pause switches an Automation off, logs it and tells the creator and the Project Owner.
func (e *Engine) pause(aid int64, reason string, taskID int64, key string, ch *chain) {
	var cx *Cx
	err := e.a.db.Tx(func(c *Conn) error {
		au, _ := c.One("SELECT * FROM automations WHERE id=?", aid)
		if au == nil {
			return nil
		}
		c.Exec("UPDATE automations SET enabled=0,paused_reason=?,paused_at=?,fail_streak=0 WHERE id=?", reason, nowUTC(), aid)
		touchID(c, "automations", aid)
		c.Exec("INSERT INTO automation_runs(automation_id,at,task_id,trigger_key,chain_id,depth,result,detail) VALUES(?,?,?,?,?,?,?,?)",
			aid, nowUTC(), nullI(taskID), key, ch.id, ch.depth, "paused", trunc(reason, 500))
		cx = e.a.newCx(c, pseudoUser(au), true, nil)
		cx.actor = "automation:" + sk(aid)
		to := []string{}
		if au.Str("created_by") != "" && au.Str("created_by") != "system" {
			to = append(to, au.Str("created_by"))
		}
		if au.Int("project_id") == 0 && au.Str("created_by") != "" { // personal automation: only its creator
			cx.notify(Note{Kind: "automation.paused", To: to, Title: "Automation paused: " + au.Str("name"), Message: reason, Link: "/automations"})
		} else if p, _ := c.One("SELECT id,owner_id,name FROM projects WHERE id=?", au.Int("project_id")); p != nil {
			to = append(to, p.Str("owner_id"))
			cx.notify(Note{Kind: "automation.paused", To: to, ProjectID: p.Int("id"), Title: "Automation paused: " + au.Str("name"), Message: reason,
				Link: "/?project=" + sk(p.Int("id")) + "&tab=automations", RefKind: "project", RefID: sk(p.Int("id")), RefLabel: p.Str("name")})
		}
		return cx.flushNotes()
	})
	if err == nil && cx != nil {
		e.a.afterCommit(cx)
	}
	e.report(ch, aid, taskID, "paused", reason)
}

// ---------- execution ----------

type actx struct {
	cx      *Cx
	au      Row
	project Row
	task    Row
	comment Row
	ev      Event
	dry     bool
	effects []string
}

func (ax *actx) effect(f string, a ...any) { ax.effects = append(ax.effects, fmt.Sprintf(f, a...)) }

func (ax *actx) reloadTask() {
	if ax.task != nil {
		ax.task = ax.cx.q1("SELECT * FROM tasks WHERE id=?", ax.task.Int("id"))
	}
}

func (e *Engine) execute(cx *Cx, au Row, ev Event, dry bool) (runOutcome, error) {
	var trigs []Block
	var acts []Block
	json.Unmarshal([]byte(au.Str("triggers")), &trigs)
	json.Unmarshal([]byte(au.Str("actions")), &acts)
	ax := &actx{cx: cx, au: au, ev: ev, dry: dry}
	if au.Int("project_id") == 0 { // My automations have no project; give actions a stand-in
		ax.project = Row{"id": int64(0), "name": "My tasks", "owner_id": au.Str("created_by"), "notify_details": int64(1)}
	} else {
		ax.project = cx.q1("SELECT * FROM projects WHERE id=? AND deleted_at IS NULL", au.Int("project_id"))
	}
	out := runOutcome{result: "ok", taskID: ev.TaskID}
	if ax.project == nil {
		out.result, out.detail = "skipped", "project is gone"
		return out, nil
	}
	if !dry {
		if !cx.creatorOK(au) {
			return out, errCreator
		}
	}
	if ev.TaskID != 0 {
		ax.task = cx.q1("SELECT * FROM tasks WHERE id=? AND deleted_at IS NULL", ev.TaskID)
		if ax.task == nil {
			out.result, out.detail = "skipped", "the task no longer exists"
			return out, nil
		}
	}
	if cid := pInt(ev.Data, "comment_id"); cid != 0 {
		ax.comment = cx.q1("SELECT * FROM comments WHERE id=?", cid)
	}
	ok, err := ax.evalCond(json.RawMessage(au.Str("conditions")))
	if err != nil {
		return out, err
	}
	if !ok {
		out.result, out.detail = "skipped", "conditions not met"
		return out, nil
	}
	if err := ax.runActions(acts); err != nil {
		return out, err
	}
	out.effects = ax.effects
	out.detail = strings.Join(ax.effects, "; ")
	return out, nil
}

// creatorOK: the Automation runs with its creator's current rights in the Project (docs/09 7.3).
func (cx *Cx) creatorOK(au Row) bool {
	c := au.Str("created_by")
	if c == "" || c == "system" {
		return true
	}
	u := cx.userRow(c)
	if u == nil || u.Int("active") != 1 || u.Str("access") != "editor" {
		return false
	}
	if au.Int("project_id") == 0 {
		return true
	}
	return cx.isMember(au.Int("project_id"), c)
}

func (ax *actx) runActions(list []Block) error {
	for _, b := range list {
		if b.Params == nil {
			b.Params = map[string]any{}
		}
		if err := ax.action(b); err != nil {
			return err
		}
	}
	return nil
}

// ---------- context helpers ----------

func (ax *actx) users(v any) []string {
	var in []string
	switch x := v.(type) {
	case string:
		if x != "" {
			in = []string{x}
		}
	case []any:
		for _, i := range x {
			if s, _ := i.(string); s != "" {
				in = append(in, s)
			}
		}
	}
	var out []string
	for _, s := range in {
		switch s {
		case "task.assignee":
			if ax.task != nil && ax.task.Str("assignee_id") != "" {
				out = append(out, ax.task.Str("assignee_id"))
			}
		case "task.creator":
			if ax.task != nil && ax.task.Str("creator_id") != "" {
				out = append(out, ax.task.Str("creator_id"))
			}
		case "project.owner":
			out = append(out, ax.project.Str("owner_id"))
		case "actor":
			if ax.ev.Actor != "" && !strings.HasPrefix(ax.ev.Actor, "automation:") {
				out = append(out, ax.ev.Actor)
			}
		case "comment.author":
			if ax.comment != nil {
				out = append(out, ax.comment.Str("user_id"))
			}
		case "mentioned":
			if l, ok := ax.ev.Data["mentions"].([]string); ok {
				out = append(out, l...)
			}
			if u := pStr(ax.ev.Data, "user"); u != "" && ax.ev.Type == "comment.mention" {
				out = append(out, u)
			}
		default:
			out = append(out, s)
		}
	}
	return out
}

func (ax *actx) dateFrom(v any) string {
	m, ok := v.(map[string]any)
	if !ok {
		return ""
	}
	td := today(ax.cx.app.cfg.Loc)
	switch pStr(m, "mode") {
	case "today":
		return td
	case "fixed":
		return pStr(m, "date")
	case "offset":
		base := td
		switch pStr(m, "from") {
		case "due":
			if ax.task != nil && ax.task.Str("due_date") != "" {
				base = ax.task.Str("due_date")
			}
		case "start":
			if ax.task != nil && ax.task.Str("start_date") != "" {
				base = ax.task.Str("start_date")
			}
		}
		n, _ := m["days"].(float64)
		return addDays(base, int(n))
	}
	return ""
}

func (ax *actx) render(s string) string {
	cx := ax.cx
	return tokenRe.ReplaceAllStringFunc(s, func(m string) string {
		k := m[1 : len(m)-1]
		switch k {
		case "task.title":
			if ax.task != nil {
				return ax.task.Str("title")
			}
		case "task.due":
			if ax.task != nil {
				return ax.task.Str("due_date")
			}
		case "task.assignee":
			if ax.task != nil && ax.task.Str("assignee_id") != "" {
				return cx.userName(ax.task.Str("assignee_id"))
			}
		case "task.link":
			if ax.task != nil {
				return strings.TrimRight(cx.app.cfg.AppURL, "/") + "/?task=" + sk(ax.task.Int("id"))
			}
		case "project.name":
			return ax.project.Str("name")
		case "user.name":
			if ax.ev.Actor != "" && !strings.HasPrefix(ax.ev.Actor, "automation:") {
				return cx.userName(ax.ev.Actor)
			}
			return "an automation"
		case "comment.text":
			if ax.comment != nil {
				return plainMentions(cx, ax.comment.Str("body"))
			}
		case "status.name":
			if ax.task != nil {
				if s := cx.q1("SELECT name FROM statuses WHERE id=?", ax.task.Int("status_id")); s != nil {
					return s.Str("name")
				}
			}
		}
		return ""
	})
}

// ---------- conditions ----------

func (ax *actx) evalCond(raw json.RawMessage) (bool, error) {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return true, nil
	}
	var g Group
	if json.Unmarshal(raw, &g) == nil && g.Op != "" {
		switch g.Op {
		case "and":
			for _, it := range g.Items {
				ok, err := ax.evalCond(it)
				if err != nil || !ok {
					return false, err
				}
			}
			return true, nil
		case "or":
			for _, it := range g.Items {
				ok, err := ax.evalCond(it)
				if err != nil {
					return false, err
				}
				if ok {
					return true, nil
				}
			}
			return false, nil
		case "not":
			if len(g.Items) != 1 {
				return false, errors.New("bad condition group")
			}
			ok, err := ax.evalCond(g.Items[0])
			return !ok, err
		}
	}
	var b Block
	if err := json.Unmarshal(raw, &b); err != nil {
		return false, errors.New("bad condition")
	}
	return ax.cond(b)
}

func (ax *actx) cond(b Block) (bool, error) {
	cx, p, t := ax.cx, b.Params, ax.task
	if p == nil {
		p = map[string]any{}
	}
	needTask := strings.HasPrefix(b.Type, "task.")
	if needTask && t == nil {
		return false, errors.New("this condition needs a task")
	}
	switch b.Type {
	case "task.status_is":
		st := cx.q1("SELECT * FROM statuses WHERE id=?", t.Int("status_id"))
		if id := pInt(p, "status_id"); id != 0 {
			return st.Int("id") == id, nil
		}
		return st.Str("type") == pStr(p, "type"), nil
	case "task.in_section":
		if ax.project.Int("id") == 0 { // My automations: the owner's My Tasks section
			return cx.mySectionOf(ax.au.Str("created_by"), t.Int("id")) == pInt(p, "section_id"), nil
		}
		return cx.q1("SELECT 1 AS x FROM placements WHERE task_id=? AND project_id=? AND section_id=?", t.Int("id"), ax.project.Int("id"), pInt(p, "section_id")) != nil, nil
	case "task.assignee_is":
		want := ax.users(pStr(p, "user"))
		if pStr(p, "user") == "" {
			return t.Str("assignee_id") == "", nil
		}
		return inStrs(want, t.Str("assignee_id")) && t.Str("assignee_id") != "", nil
	case "task.has_assignee":
		return t.Str("assignee_id") != "", nil
	case "task.due_is":
		due := t.Str("due_date")
		d := ax.dateFrom(p["date"])
		if d == "" {
			d = today(cx.app.cfg.Loc)
		}
		switch pStr(p, "cmp") {
		case "before":
			return due != "" && due < d, nil
		case "after":
			return due != "" && due > d, nil
		case "on":
			return due == d, nil
		case "none":
			return due == "", nil
		}
		return false, nil
	case "task.overdue":
		return ax.overdue(t), nil
	case "task.field_is":
		v := cx.q1("SELECT value FROM field_values WHERE task_id=? AND field_id=?", t.Int("id"), pInt(p, "field_id"))
		want, _ := p["value"]
		if want == nil || want == "" {
			return v == nil, nil
		}
		if v == nil {
			return false, nil
		}
		var cur any
		json.Unmarshal([]byte(v.Str("value")), &cur)
		if l, ok := cur.([]any); ok {
			for _, x := range l {
				if toJSON(x) == toJSON(want) {
					return true, nil
				}
			}
			return false, nil
		}
		return toJSON(cur) == toJSON(want), nil
	case "task.is_milestone":
		return t.Int("is_milestone") == 1, nil
	case "task.has_subtasks":
		return cx.q1("SELECT 1 AS x FROM tasks k JOIN statuses s ON s.id=k.status_id WHERE k.parent_id=? AND k.deleted_at IS NULL AND s.type<>'done'", t.Int("id")) != nil, nil
	case "task.is_subtask":
		return t.Int("parent_id") != 0, nil
	case "task.blocked":
		return len(cx.openBlockers(t.Int("id"))) > 0, nil
	case "task.in_other_project":
		return cx.q1("SELECT 1 AS x FROM placements WHERE task_id=? AND project_id<>?", t.Int("id"), ax.project.Int("id")) != nil, nil
	case "task.has_files":
		return cx.q1("SELECT 1 AS x FROM attachments WHERE task_id=? AND removed_at IS NULL", t.Int("id")) != nil ||
			cx.q1("SELECT 1 AS x FROM linked_files WHERE task_id=?", t.Int("id")) != nil, nil
	case "task.has_thread":
		return cx.q1("SELECT 1 AS x FROM linked_threads WHERE task_id=?", t.Int("id")) != nil, nil
	case "actor.is":
		if w := pStr(p, "who"); w == "automation" {
			return strings.HasPrefix(ax.ev.Actor, "automation:"), nil
		} else if w == "person" {
			return ax.ev.Actor != "" && !strings.HasPrefix(ax.ev.Actor, "automation:"), nil
		}
		return inStrs(ax.users(pStr(p, "user")), ax.ev.Actor), nil
	case "time.is":
		now := time.Now().In(cx.app.cfg.Loc)
		if l, _ := p["weekdays"].([]any); len(l) > 0 {
			ok := false
			for _, d := range l {
				if f, _ := d.(float64); int(f) == int(now.Weekday()) {
					ok = true
				}
			}
			if !ok {
				return false, nil
			}
		}
		hm := now.Format("15:04")
		from, to := pStr(p, "from"), pStr(p, "to")
		if from == "" {
			from = "00:00"
		}
		if to == "" {
			to = "23:59"
		}
		return hm >= from && hm <= to, nil
	}
	return false, fmt.Errorf("unknown condition %s", b.Type)
}

func (ax *actx) overdue(t Row) bool {
	if t.Str("due_date") == "" || t.Str("due_date") >= today(ax.cx.app.cfg.Loc) {
		return false
	}
	st := ax.cx.q1("SELECT type FROM statuses WHERE id=?", t.Int("status_id"))
	return st != nil && st.Str("type") != "done"
}

// ---------- actions ----------

func (ax *actx) needTask() (Row, error) {
	if ax.task == nil {
		return nil, errors.New("this action needs a task")
	}
	return ax.task, nil
}

func (ax *actx) action(b Block) error {
	cx, p := ax.cx, b.Params
	switch b.Type {
	case "task.set_status":
		t, err := ax.needTask()
		if err != nil {
			return err
		}
		st, err := cx.statusRow(pInt(p, "status_id"))
		if err != nil {
			return err
		}
		if err := cx.setStatus(t, st.Int("id"), false); err != nil {
			return err
		}
		ax.reloadTask()
		ax.effect("Set status of '%s' to %s", t.Str("title"), st.Str("name"))
	case "task.assign":
		t, err := ax.needTask()
		if err != nil {
			return err
		}
		us := ax.users(pStr(p, "user"))
		uid := ""
		if len(us) > 0 {
			uid = us[0]
		}
		if pStr(p, "user") != "" && uid == "" {
			ax.effect("Skipped assigning '%s': nobody matched", t.Str("title"))
			return nil
		}
		if err := cx.assign(t, uid); err != nil {
			return err
		}
		ax.reloadTask()
		if uid == "" {
			ax.effect("Unassigned '%s'", t.Str("title"))
		} else {
			ax.effect("Assigned '%s' to %s", t.Str("title"), cx.userName(uid))
		}
	case "task.set_due", "task.set_start":
		t, err := ax.needTask()
		if err != nil {
			return err
		}
		d := ax.dateFrom(p["date"])
		key := "due_date"
		if b.Type == "task.set_start" {
			key = "start_date"
		}
		if _, err := cmdTaskUpdate(cx, Args{"id": float64(t.Int("id")), "patch": map[string]any{key: d}}); err != nil {
			return err
		}
		ax.reloadTask()
		ax.effect("Set %s of '%s' to %s", strings.Replace(key, "_", " ", 1), t.Str("title"), d)
	case "task.set_field":
		t, err := ax.needTask()
		if err != nil {
			return err
		}
		if err := cx.setField(t.Int("id"), pInt(p, "field_id"), p["value"]); err != nil {
			return err
		}
		ax.effect("Set a field on '%s'", t.Str("title"))
	case "task.move_to_section":
		t, err := ax.needTask()
		if err != nil {
			return err
		}
		pid := ax.project.Int("id")
		if pid == 0 { // My automations: move it between the owner's My Tasks sections
			owner, sid := ax.au.Str("created_by"), pInt(p, "section_id")
			if cx.q1("SELECT 1 AS x FROM my_sections WHERE id=? AND user_id=?", sid, owner) == nil {
				return errors.New("that My Tasks section no longer exists")
			}
			if !cx.canSeeTaskAs(t.Int("id"), owner) {
				return errors.New("the automation's owner can no longer see that task")
			}
			cx.putMySlot(owner, t.Int("id"), sid, 0, 0)
			ax.effect("Moved '%s' to another of your sections", t.Str("title"))
			break
		}
		if _, err := cmdTaskMove(cx, Args{"id": float64(t.Int("id")), "project_id": float64(pid), "section_id": float64(pInt(p, "section_id"))}); err != nil {
			return err
		}
		ax.effect("Moved '%s' to another section", t.Str("title"))
	case "task.add_to_project":
		t, err := ax.needTask()
		if err != nil {
			return err
		}
		target := pInt(p, "project_id")
		if !cx.isMember(target, ax.au.Str("created_by")) && ax.au.Str("created_by") != "system" {
			return forbid("The automation's creator can't work in that project")
		}
		if err := cx.place(t.Int("id"), target, pInt(p, "section_id")); err != nil {
			return err
		}
		ax.effect("Placed '%s' in another project", t.Str("title"))
	case "task.remove_from_project":
		t, err := ax.needTask()
		if err != nil {
			return err
		}
		target := pInt(p, "project_id")
		if !cx.isMember(target, ax.au.Str("created_by")) && ax.au.Str("created_by") != "system" {
			return forbid("The automation's creator can't work in that project")
		}
		if err := cx.unplace(t, target); err != nil {
			return err
		}
		ax.effect("Removed '%s' from a project", t.Str("title"))
	case "task.create_subtask":
		t, err := ax.needTask()
		if err != nil {
			return err
		}
		args := Args{"title": ax.render(pStr(p, "title")), "parent_id": float64(t.Int("id"))}
		if us := ax.users(pStr(p, "assignee")); len(us) > 0 {
			args["assignee_id"] = us[0]
		}
		if d := ax.dateFrom(p["due"]); d != "" {
			args["due_date"] = d
		}
		if s := pInt(p, "status_id"); s != 0 {
			args["status_id"] = float64(s)
		}
		if _, err := cmdTaskCreate(cx, args); err != nil {
			return err
		}
		ax.effect("Created subtask '%s'", args["title"])
	case "task.create":
		args := Args{"title": ax.render(pStr(p, "title")), "project_id": float64(ax.project.Int("id"))}
		if ax.project.Int("id") == 0 { // personal: no project, assigned to the owner unless the block says otherwise
			delete(args, "project_id")
			args["assignee_id"] = ax.au.Str("created_by")
		}
		if s := pInt(p, "section_id"); ax.project.Int("id") != 0 && s != 0 {
			args["section_id"] = float64(s)
		}
		if us := ax.users(pStr(p, "assignee")); len(us) > 0 {
			args["assignee_id"] = us[0]
		}
		if d := ax.dateFrom(p["due"]); d != "" {
			args["due_date"] = d
		}
		res, err := cmdTaskCreate(cx, args)
		if err != nil {
			return err
		}
		if owner, sid := ax.au.Str("created_by"), pInt(p, "section_id"); ax.project.Int("id") == 0 && sid != 0 { // personal: the section is one of the owner's My Tasks sections
			if m, ok := res.(map[string]any); ok {
				if nid, _ := m["id"].(int64); nid != 0 && cx.q1("SELECT 1 AS x FROM my_sections WHERE id=? AND user_id=?", sid, owner) != nil && cx.canSeeTaskAs(nid, owner) {
					cx.putMySlot(owner, nid, sid, 0, 0)
				}
			}
		}
		ax.effect("Created task '%s'", args["title"])
	case "task.complete_subtasks":
		t, err := ax.needTask()
		if err != nil {
			return err
		}
		done := cx.q1("SELECT id FROM statuses WHERE type='done' AND retired=0 ORDER BY pos LIMIT 1")
		if done == nil {
			return errors.New("there is no done status")
		}
		rows, _ := cx.c.Query("SELECT * FROM tasks WHERE parent_id=? AND deleted_at IS NULL", t.Int("id"))
		n := 0
		for _, r := range rows {
			if s := cx.q1("SELECT type FROM statuses WHERE id=?", r.Int("status_id")); s != nil && s.Str("type") != "done" {
				if err := cx.setStatus(r, done.Int("id"), true); err != nil {
					return err
				}
				n++
			}
		}
		ax.effect("Completed %d subtask(s) of '%s'", n, t.Str("title"))
	case "task.add_follower":
		t, err := ax.needTask()
		if err != nil {
			return err
		}
		for _, u := range ax.users(pStr(p, "user")) {
			if cx.canSeeTaskAs(t.Int("id"), u) {
				cx.exec("INSERT OR IGNORE INTO followers(task_id,user_id,auto) VALUES(?,?,0)", t.Int("id"), u)
				cx.touch("tasks", t.Int("id"))
				ax.effect("Added %s as a follower of '%s'", cx.userName(u), t.Str("title"))
			}
		}
	case "comment.add":
		t, err := ax.needTask()
		if err != nil {
			return err
		}
		body := ax.render(pStr(p, "text"))
		ms := []string{}
		for _, m := range mentionsIn(body) {
			if cx.userRow(m) != nil && cx.canSeeTaskAs(t.Int("id"), m) {
				ms = append(ms, m)
			} else {
				body = strings.ReplaceAll(body, "@[user:"+m+"]", "@"+cx.userName(m))
			}
		}
		cx.addComment(t, body, ms)
		ax.effect("Added a comment on '%s'", t.Str("title"))
	case "notify.user":
		who := ax.users(p["who"])
		var to []string
		for _, u := range who {
			if ax.task == nil || cx.canSeeTaskAs(ax.task.Int("id"), u) {
				to = append(to, u)
			}
		}
		if len(to) == 0 {
			ax.effect("Notify: nobody to tell")
			return nil
		}
		n := Note{Kind: "automation.message", To: to, ProjectID: ax.project.Int("id"), Title: ax.render(pStr(p, "message")), Level: pStr(p, "level"),
			Link: "/?project=" + sk(ax.project.Int("id")), RefKind: "project", RefID: sk(ax.project.Int("id")), RefLabel: ax.project.Str("name"),
			Private: ax.project.Int("notify_details") == 0}
		if ax.task != nil {
			n.TaskID, n.Link, n.RefKind, n.RefID, n.RefLabel = ax.task.Int("id"), "/?task="+sk(ax.task.Int("id")), "task", sk(ax.task.Int("id")), ax.task.Str("title")
		}
		cx.notify(n)
		names := []string{}
		for _, u := range to {
			names = append(names, cx.userName(u))
		}
		ax.effect("Notify %s: %s", strings.Join(names, ", "), trunc(n.Title, 80))
	case "task.delete":
		t, err := ax.needTask()
		if err != nil {
			return err
		}
		if err := cx.deleteTask(t); err != nil {
			return err
		}
		ax.task = nil
		ax.effect("Moved '%s' to the Trash", t.Str("title"))
	case "foreach.task":
		return ax.foreach(p)
	case "automation.enable":
		id := pInt(p, "automation_id")
		on, _ := p["enabled"].(bool)
		target := cx.q1("SELECT * FROM automations WHERE id=? AND project_id=?", id, ax.project.Int("id"))
		if target != nil && ax.project.Int("id") == 0 && target.Str("created_by") != ax.au.Str("created_by") {
			target = nil // My automations only reach the owner's own
		}
		if target == nil {
			return errors.New("that automation no longer exists")
		}
		if on {
			cx.exec("UPDATE automations SET enabled=1,paused_reason=NULL,paused_at=NULL,fail_streak=0 WHERE id=?", id)
		} else {
			cx.exec("UPDATE automations SET enabled=0 WHERE id=?", id)
		}
		cx.touch("automations", id)
		ax.effect("%s automation '%s'", map[bool]string{true: "Enabled", false: "Disabled"}[on], target.Str("name"))
	case "wait":
		return errors.New("'Wait' isn't available yet")
	default:
		return fmt.Errorf("unknown action %s", b.Type)
	}
	return nil
}

func (ax *actx) foreach(p map[string]any) error {
	cx := ax.cx
	var inner []Block
	ib, _ := json.Marshal(p["actions"])
	json.Unmarshal(ib, &inner)
	fb, _ := json.Marshal(p["filter"])
	var rows []Row
	if ax.project.Int("id") == 0 {
		o := ax.au.Str("created_by") // the tasks My automations cover: assigned to the owner, or personal tasks they own
		rows, _ = cx.c.Query(`SELECT * FROM tasks WHERE deleted_at IS NULL AND (assignee_id=? OR (owner_id=? AND parent_id IS NULL AND NOT EXISTS (SELECT 1 FROM placements WHERE task_id=tasks.id))) ORDER BY id LIMIT 1000`, o, o)
	} else {
		rows, _ = cx.c.Query(`SELECT t.* FROM placements pl JOIN tasks t ON t.id=pl.task_id WHERE pl.project_id=? AND t.deleted_at IS NULL ORDER BY t.id LIMIT 1000`, ax.project.Int("id"))
	}
	saved := ax.task
	n, capped := 0, false
	for _, t := range rows {
		ax.task = t
		ok, err := ax.evalCond(fb)
		if err != nil {
			ax.task = saved
			return err
		}
		if !ok {
			continue
		}
		if n >= 200 {
			capped = true
			break
		}
		n++
		if err := ax.runActions(inner); err != nil {
			ax.task = saved
			return err
		}
	}
	ax.task = saved
	ax.effect("Ran for %d task(s)", n)
	if capped {
		ax.effect("Stopped at 200 tasks; the rest run next time")
	}
	return nil
}

// ---------- export and import with name remapping ----------

type autoDef struct {
	Name       string          `json:"name"`
	Triggers   []Block         `json:"triggers"`
	Conditions json.RawMessage `json:"conditions"`
	Actions    []Block         `json:"actions"`
}

// walkBlocks calls f on every block (triggers, conditions incl. groups, actions incl. foreach nested).
func walkParams(def *autoDef, f func(kind string, d *Def, b *Block)) {
	var walkCond func(raw json.RawMessage) json.RawMessage
	var walkActs func(list []Block)
	walkCond = func(raw json.RawMessage) json.RawMessage {
		s := strings.TrimSpace(string(raw))
		if s == "" || s == "null" {
			return raw
		}
		var g Group
		if json.Unmarshal(raw, &g) == nil && g.Op != "" {
			for i := range g.Items {
				g.Items[i] = walkCond(g.Items[i])
			}
			b, _ := json.Marshal(g)
			return b
		}
		var b Block
		if json.Unmarshal(raw, &b) == nil && condByType[b.Type] != nil {
			if b.Params == nil {
				b.Params = map[string]any{}
			}
			f("condition", condByType[b.Type], &b)
			nb, _ := json.Marshal(b)
			return nb
		}
		return raw
	}
	walkActs = func(list []Block) {
		for i := range list {
			b := &list[i]
			if b.Params == nil {
				b.Params = map[string]any{}
			}
			if d := actByType[b.Type]; d != nil {
				f("action", d, b)
			}
			if b.Type == "foreach.task" {
				if fl, ok := b.Params["filter"]; ok && fl != nil {
					raw, _ := json.Marshal(fl)
					var out any
					json.Unmarshal(walkCond(raw), &out)
					b.Params["filter"] = out
				}
				var inner []Block
				ib, _ := json.Marshal(b.Params["actions"])
				json.Unmarshal(ib, &inner)
				walkActs(inner)
				b.Params["actions"] = inner
			}
		}
	}
	for i := range def.Triggers {
		t := &def.Triggers[i]
		if t.Params == nil {
			t.Params = map[string]any{}
		}
		if d := trigByType[t.Type]; d != nil {
			f("trigger", d, t)
		}
	}
	def.Conditions = walkCond(def.Conditions)
	walkActs(def.Actions)
}

func (cx *Cx) labelFor(kind string, id any) string {
	switch kind {
	case "status":
		if r := cx.q1("SELECT name FROM statuses WHERE id=?", pInt(map[string]any{"x": id}, "x")); r != nil {
			return r.Str("name")
		}
	case "section":
		if r := cx.q1("SELECT name FROM sections WHERE id=?", pInt(map[string]any{"x": id}, "x")); r != nil {
			return r.Str("name")
		}
	case "field":
		if r := cx.q1("SELECT name FROM fields WHERE id=?", pInt(map[string]any{"x": id}, "x")); r != nil {
			return r.Str("name")
		}
	case "project":
		if r := cx.q1("SELECT name FROM projects WHERE id=?", pInt(map[string]any{"x": id}, "x")); r != nil {
			return r.Str("name")
		}
	case "automation":
		if r := cx.q1("SELECT name FROM automations WHERE id=?", pInt(map[string]any{"x": id}, "x")); r != nil {
			return r.Str("name")
		}
	case "user":
		if s, _ := id.(string); s != "" {
			return cx.userName(s)
		}
	}
	return ""
}

func isRefName(s string) bool {
	for _, r := range userRefs {
		if r.Value == s {
			return true
		}
	}
	return s == "anyone"
}

// exportAutomation returns the definition with names beside every reference so it can be remapped elsewhere.
func (cx *Cx) exportAutomation(au Row) json.RawMessage {
	d := autoDef{Name: au.Str("name"), Conditions: json.RawMessage(au.Str("conditions"))}
	json.Unmarshal([]byte(au.Str("triggers")), &d.Triggers)
	json.Unmarshal([]byte(au.Str("actions")), &d.Actions)
	walkParams(&d, func(_ string, def *Def, b *Block) {
		for _, p := range def.Params {
			switch p.Kind {
			case "status", "section", "field", "project", "automation":
				if id := pInt(b.Params, p.Name); id != 0 {
					b.Params[p.Name+"_label"] = cx.labelFor(p.Kind, float64(id))
				}
			case "user", "user_or_ref":
				if s := pStr(b.Params, p.Name); s != "" && !isRefName(s) {
					b.Params[p.Name+"_label"] = cx.labelFor("user", s)
				}
			}
		}
	})
	out, _ := json.Marshal(d)
	return out
}

func (cx *Cx) lookupByName(kind, label string, pid int64) any {
	var r Row
	switch kind {
	case "status":
		r = cx.q1("SELECT id FROM statuses WHERE lower(name)=lower(?) AND retired=0", label)
	case "section":
		r = cx.q1("SELECT id FROM sections WHERE project_id=? AND lower(name)=lower(?)", pid, label)
	case "field":
		r = cx.q1("SELECT id FROM fields WHERE lower(name)=lower(?) AND retired=0", label)
	case "project":
		r = cx.q1("SELECT id FROM projects WHERE lower(name)=lower(?) AND deleted_at IS NULL", label)
	case "automation":
		r = cx.q1("SELECT id FROM automations WHERE project_id=? AND lower(name)=lower(?)", pid, label)
	case "user":
		r = cx.q1("SELECT id FROM users WHERE lower(name)=lower(?) AND active=1", label)
		if r != nil {
			return r.Str("id")
		}
		return ""
	}
	if r != nil {
		return float64(r.Int("id"))
	}
	return float64(0)
}

func (cx *Cx) idValid(kind string, id any, pid int64) bool {
	n := pInt(map[string]any{"x": id}, "x")
	switch kind {
	case "status":
		return n != 0 && cx.q1("SELECT 1 AS x FROM statuses WHERE id=? AND retired=0", n) != nil
	case "section":
		return n != 0 && cx.q1("SELECT 1 AS x FROM sections WHERE id=? AND project_id=?", n, pid) != nil
	case "field":
		return n != 0 && cx.q1("SELECT 1 AS x FROM fields WHERE id=? AND retired=0", n) != nil
	case "project":
		return n != 0 && cx.q1("SELECT 1 AS x FROM projects WHERE id=? AND deleted_at IS NULL", n) != nil
	case "automation":
		return n != 0 && cx.q1("SELECT 1 AS x FROM automations WHERE id=? AND project_id=?", n, pid) != nil
	}
	return false
}

// remapDef rewrites references to the target Project. Anything that doesn't map becomes empty (flagged by the validator).
func (cx *Cx) remapDef(d *autoDef, pid int64) {
	walkParams(d, func(_ string, def *Def, b *Block) {
		for _, p := range def.Params {
			switch p.Kind {
			case "status", "section", "field", "project", "automation":
				if _, has := b.Params[p.Name]; !has {
					continue
				}
				label := pStr(b.Params, p.Name+"_label")
				delete(b.Params, p.Name+"_label")
				if p.Kind != "section" && p.Kind != "automation" && cx.idValid(p.Kind, b.Params[p.Name], pid) {
					continue
				}
				if p.Kind == "section" && label == "" && cx.idValid("section", b.Params[p.Name], pid) {
					continue
				}
				if label != "" {
					b.Params[p.Name] = cx.lookupByName(p.Kind, label, pid)
				} else {
					b.Params[p.Name] = float64(0)
				}
			case "user", "user_or_ref":
				label := pStr(b.Params, p.Name+"_label")
				delete(b.Params, p.Name+"_label")
				if s := pStr(b.Params, p.Name); s != "" && !isRefName(s) && cx.userRow(s) == nil {
					if label != "" {
						b.Params[p.Name] = cx.lookupByName("user", label, pid)
					} else {
						b.Params[p.Name] = ""
					}
				}
			}
		}
	})
}

// importAutomationBody copies a definition into a Project, remapped by name. The copy starts disabled so it can be reviewed.
func (cx *Cx) importAutomationBody(pid int64, body json.RawMessage, createdBy string) (int64, *Issues, error) {
	var d autoDef
	if err := json.Unmarshal(body, &d); err != nil {
		return 0, nil, bad("body", "That automation is damaged")
	}
	cx.remapDef(&d, pid)
	name := d.Name
	for i := 2; cx.q1("SELECT 1 AS x FROM automations WHERE project_id=? AND lower(name)=lower(?)", pid, name) != nil; i++ {
		name = fmt.Sprintf("%s (%d)", d.Name, i)
	}
	is := cx.validateAuto(pid, name, d.Triggers, d.Conditions, d.Actions)
	tb, _ := json.Marshal(d.Triggers)
	ab, _ := json.Marshal(d.Actions)
	cs := string(d.Conditions)
	if strings.TrimSpace(cs) == "" {
		cs = "null"
	}
	var by any
	if createdBy != "" {
		by = createdBy
	} else {
		by = cx.actor
	}
	id := cx.exec(`INSERT INTO automations(project_id,name,enabled,triggers,conditions,actions,created_by,created_at,updated_at) VALUES(?,?,0,?,?,?,?,?,?)`,
		pid, name, string(tb), cs, string(ab), by, cx.now, cx.now)
	cx.touch("automations", id)
	return id, is, nil
}

// ---------- run toasts ----------
// Everything one action sets off is gathered for ~0.8 s and sent to the person who acted as ONE message,
// so a rule that fires five more rules shows a single toast, not five.

type runInfo struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Result string `json:"result"` // ok | failed | paused
	Detail string `json:"detail"`
	TaskID int64  `json:"task_id"`
}

type pendingRuns struct {
	by    string
	runs  []runInfo
	timer *time.Timer
	first time.Time
}

func (e *Engine) report(ch *chain, aid, taskID int64, result, detail string) {
	if ch == nil || ch.by == "" {
		return
	}
	var name string
	e.a.db.Do(func(c *Conn) error {
		if r, _ := c.One("SELECT name FROM automations WHERE id=?", aid); r != nil {
			name = r.Str("name")
		}
		return nil
	})
	e.mu.Lock()
	defer e.mu.Unlock()
	p := e.pend[ch.id]
	if p == nil {
		p = &pendingRuns{by: ch.by, first: time.Now()}
		e.pend[ch.id] = p
	}
	if len(p.runs) < 20 {
		p.runs = append(p.runs, runInfo{ID: aid, Name: name, Result: result, Detail: trunc(detail, 200), TaskID: taskID})
	}
	wait := 800 * time.Millisecond
	if time.Since(p.first) > 2*time.Second {
		wait = 0
	}
	if p.timer != nil {
		p.timer.Stop()
	}
	id := ch.id
	p.timer = time.AfterFunc(wait, func() { e.flushRuns(id) })
}

func (e *Engine) flushRuns(id string) {
	e.mu.Lock()
	p := e.pend[id]
	delete(e.pend, id)
	e.mu.Unlock()
	if p == nil || len(p.runs) == 0 {
		return
	}
	title := ""
	if t := p.runs[0].TaskID; t != 0 {
		e.a.db.Do(func(c *Conn) error {
			if r, _ := c.One("SELECT title FROM tasks WHERE id=?", t); r != nil {
				title = r.Str("title")
			}
			return nil
		})
	}
	b, _ := json.Marshal(map[string]any{"task_id": p.runs[0].TaskID, "task": title, "runs": p.runs})
	e.a.hub.push(p.by, "automation", b)
}
