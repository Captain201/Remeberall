package main

// Command pipeline (docs/04 section 9): every change the browser makes arrives as a named command,
// is checked, applied in one transaction, recorded in the revision log, and then broadcast.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ---------- errors ----------

type CmdErr struct {
	Status int
	Code   string
	Msg    string
	Detail any
}

func (e *CmdErr) Error() string { return e.Code + ": " + e.Msg }

func bad(field, msg string) error {
	return &CmdErr{400, "invalid", msg, map[string]any{"field": field}}
}
func forbid(msg string) error { return &CmdErr{403, "forbidden", msg, nil} }
func notFound(what string) error {
	return &CmdErr{404, "not_found", what + " not found", nil}
}
func conflict(msg string) error { return &CmdErr{409, "conflict", msg, nil} }
func limitErr(msg string) error { return &CmdErr{409, "limit", msg, nil} }

// ---------- arguments ----------

type Args map[string]any

func (a Args) Int(k string) int64 {
	switch v := a[k].(type) {
	case float64:
		return int64(v)
	case string:
		n, _ := strconv.ParseInt(v, 10, 64)
		return n
	}
	return 0
}
func (a Args) Str(k string) string {
	switch v := a[k].(type) {
	case string:
		return strings.TrimSpace(v)
	case float64:
		return strconv.FormatInt(int64(v), 10)
	}
	return ""
}
func (a Args) Raw(k string) string { s, _ := a[k].(string); return s } // untrimmed
func (a Args) Bool(k string) bool  { b, _ := a[k].(bool); return b }
func (a Args) Has(k string) bool   { _, ok := a[k]; return ok }
func (a Args) Map(k string) Args {
	m, _ := a[k].(map[string]any)
	if m == nil {
		return Args{}
	}
	return Args(m)
}
func (a Args) List(k string) []any { l, _ := a[k].([]any); return l }
func (a Args) Strs(k string) []string {
	var out []string
	for _, x := range a.List(k) {
		switch v := x.(type) {
		case string:
			out = append(out, v)
		case float64:
			out = append(out, strconv.FormatInt(int64(v), 10))
		}
	}
	return out
}
func (a Args) Ints(k string) []int64 {
	var out []int64
	for _, x := range a.List(k) {
		if v, ok := x.(float64); ok {
			out = append(out, int64(v))
		}
	}
	return out
}
func (a Args) Null(k string) bool { v, ok := a[k]; return ok && v == nil }

// ---------- execution context ----------

// Event is a "thing that happened" handed to the Automation engine and notifications after commit.
type Event struct {
	Type      string
	TaskID    int64
	ProjectID int64
	Actor     string
	Data      map[string]any
}

type Cx struct {
	app       *App
	c         *Conn
	u         *User  // the acting User (for Automations: a pseudo User, sys = true)
	actor     string // user id, or "automation:<id>"
	sys       bool   // Automations and the scheduler act with the Project's rights, not a person's
	chain     *chain
	evs       []Event
	notes     []pendingNote
	outbox    bool
	rmFiles   []string
	closeUser []string
	seen      map[string]bool
	now       string
}

func (a *App) newCx(c *Conn, u *User, sys bool, ch *chain) *Cx {
	actor := ""
	if u != nil {
		actor = u.ID
	}
	return &Cx{app: a, c: c, u: u, actor: actor, sys: sys, chain: ch, now: nowUTC(), seen: map[string]bool{}}
}

func (cx *Cx) touch(entity string, id int64)  { touchID(cx.c, entity, id) }
func (cx *Cx) touchS(entity, key string)      { touch(cx.c, entity, key, "") }
func (cx *Cx) touchU(entity, key, uid string) { touch(cx.c, entity, key, uid) }
func (cx *Cx) emit(e Event) {
	e.Actor = cx.actor
	cx.evs = append(cx.evs, e)
}

// activity writes one Timeline change row and announces it on the stream.
func (cx *Cx) activity(taskID, projectID int64, kind string, data map[string]any) {
	var t, p any
	if taskID != 0 {
		t = taskID
	}
	if projectID != 0 {
		p = projectID
	}
	id, _, err := cx.c.Exec("INSERT INTO activity(at,actor,task_id,project_id,kind,data) VALUES(?,?,?,?,?,?)", cx.now, cx.actor, t, p, kind, toJSON(data))
	if err == nil {
		cx.touch("activity", id)
		cx.auditActivity(taskID, kind)
	}
}

func (cx *Cx) q1(q string, args ...any) Row {
	r, _ := cx.c.One(q, args...)
	return r
}

func (cx *Cx) exec(q string, args ...any) int64 {
	id, _, err := cx.c.Exec(q, args...)
	if err != nil {
		panic(err) // rolled back by DB.Tx's recover; converted to a 500 by runOps
	}
	return id
}

// ---------- registry ----------

type cmdDef struct {
	fn       func(*Cx, Args) (any, error)
	personal bool // allowed for viewers (personal preferences only)
}

var cmds = map[string]cmdDef{}

func reg(name string, fn func(*Cx, Args) (any, error)) { cmds[name] = cmdDef{fn: fn} }
func regPersonal(name string, fn func(*Cx, Args) (any, error)) {
	cmds[name] = cmdDef{fn: fn, personal: true}
}

type opReq struct {
	CID  string `json:"cid"`
	Op   string `json:"op"`
	Args Args   `json:"args"`
}

type opResp struct {
	OK     bool   `json:"ok"`
	Rev    int64  `json:"rev,omitempty"`
	Result any    `json:"result,omitempty"`
	Code   string `json:"code,omitempty"`
	Error  string `json:"error,omitempty"`
	Detail any    `json:"detail,omitempty"`
	status int
}

// runOps runs one or more commands in a single transaction. All succeed or none do.
func (a *App) runOps(u *User, ops []opReq) (resps []opResp, failed int) {
	failed = -1
	var cx *Cx
	var replay []opResp
	err := a.db.Tx(func(c *Conn) (err error) {
		defer func() {
			if p := recover(); p != nil {
				if e, ok := p.(error); ok && !errors.As(e, new(*CmdErr)) {
					err = &CmdErr{500, "internal", "Something went wrong", nil}
					fmt.Printf("[cmd] panic: %v\n", e)
					return
				}
				panic(p)
			}
		}()
		cx = a.newCx(c, u, false, nil)
		resps = make([]opResp, 0, len(ops))
		for i, op := range ops {
			if op.CID != "" {
				if r, _ := c.One("SELECT user_id,response FROM cmd_log WHERE client_id=?", op.CID); r != nil && r.Str("user_id") == u.ID {
					var old opResp
					json.Unmarshal([]byte(r.Str("response")), &old)
					replay = append(replay, old)
					resps = append(resps, old)
					continue
				}
			}
			def, ok := cmds[op.Op]
			if !ok {
				failed = i
				return &CmdErr{400, "invalid", "Unknown command " + op.Op, nil}
			}
			if !u.Editor() && !def.personal {
				failed = i
				return &CmdErr{403, "readonly", "You have view-only access", nil}
			}
			if op.Args == nil {
				op.Args = Args{}
			}
			ref := cx.auditPre(op.Op, op.Args)
			res, err := def.fn(cx, op.Args)
			if err != nil {
				failed = i
				return err
			}
			cx.auditPost(op.Op, op.Args, ref, res)
			r := opResp{OK: true, Result: res}
			resps = append(resps, r)
			if op.CID != "" {
				b, _ := json.Marshal(r)
				c.Exec("INSERT OR REPLACE INTO cmd_log(client_id,user_id,at,rev,response) VALUES(?,?,?,?,?)", op.CID, u.ID, time.Now().Unix(), 0, string(b))
			}
		}
		rev := maxRev(c)
		for i := range resps {
			resps[i].Rev = rev
		}
		return cx.flushNotes()
	})
	if err != nil {
		var ce *CmdErr
		if !errors.As(err, &ce) {
			fmt.Printf("[cmd] error: %v\n", err)
			ce = &CmdErr{500, "internal", "Something went wrong", nil}
		}
		return []opResp{{OK: false, Code: ce.Code, Error: ce.Msg, Detail: ce.Detail, status: ce.Status}}, failed
	}
	if cx != nil && len(resps) > len(replay) {
		a.afterCommit(cx)
	}
	return resps, -1
}

// afterCommit runs once the transaction is durable: wake streams, outbox sender, and Automations.
func (a *App) afterCommit(cx *Cx) {
	a.hub.wake()
	for _, f := range cx.rmFiles {
		a.removeStored(f)
	}
	for _, u := range cx.closeUser {
		a.hub.closeUser(u)
	}
	if cx.outbox {
		a.kickOutbox()
	}
	if len(cx.evs) > 0 && a.engine != nil {
		a.engine.enqueue(cx.evs, cx.chain)
	}
}

// ---------- HTTP ----------

type bucket struct {
	tokens float64
	at     time.Time
}

type limiter struct {
	mu sync.Mutex
	m  map[string]*bucket
}

func (l *limiter) allow(key string, rate, burst float64) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.m == nil {
		l.m = map[string]*bucket{}
	}
	b := l.m[key]
	now := time.Now()
	if b == nil {
		b = &bucket{tokens: burst, at: now}
		l.m[key] = b
	}
	b.tokens += now.Sub(b.at).Seconds() * rate
	if b.tokens > burst {
		b.tokens = burst
	}
	b.at = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

func (a *App) handleCmd(w http.ResponseWriter, r *http.Request, u *User) {
	if !a.lim.allow("cmd:"+u.ID, 20, 60) {
		w.Header().Set("Retry-After", "1")
		jsonErr(w, 429, "rate_limited", "Too many changes at once")
		return
	}
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20+1))
	if len(body) > 1<<20 {
		jsonErr(w, 413, "too_large", "Request too large")
		return
	}
	multi := strings.HasSuffix(r.URL.Path, "/cmds")
	var ops []opReq
	if multi {
		var m struct {
			Ops []opReq `json:"ops"`
		}
		if json.Unmarshal(body, &m) != nil || len(m.Ops) == 0 || len(m.Ops) > 200 {
			jsonErr(w, 400, "invalid", "Bad request")
			return
		}
		ops = m.Ops
	} else {
		var o opReq
		if json.Unmarshal(body, &o) != nil || o.Op == "" {
			jsonErr(w, 400, "invalid", "Bad request")
			return
		}
		ops = []opReq{o}
	}
	resps, failed := a.runOps(u, ops)
	if len(resps) == 1 && !resps[0].OK {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(resps[0].status)
		json.NewEncoder(w).Encode(resps[0])
		_ = failed
		return
	}
	if multi {
		jsonOK(w, map[string]any{"ok": true, "rev": resps[len(resps)-1].Rev, "results": resps})
		return
	}
	jsonOK(w, resps[0])
}

// ---------- positions ----------

type sib struct {
	id  int64
	pos float64
}

func calcPos(s []sib, before, after int64) (float64, bool) {
	idx := func(id int64) int {
		for i, x := range s {
			if x.id == id {
				return i
			}
		}
		return -1
	}
	var lo, hi float64
	switch {
	case before != 0 && idx(before) >= 0:
		i := idx(before)
		hi = s[i].pos
		if i > 0 {
			lo = s[i-1].pos
		} else {
			lo = hi - 2000
		}
	case after != 0 && idx(after) >= 0:
		i := idx(after)
		lo = s[i].pos
		if i+1 < len(s) {
			hi = s[i+1].pos
		} else {
			hi = lo + 2000
		}
	default:
		if len(s) == 0 {
			return 1000, true
		}
		return s[len(s)-1].pos + 1000, true
	}
	return (lo + hi) / 2, hi-lo >= 1e-6
}

// positionIn returns the new fractional position, renumbering the siblings first if the gap is too small.
func positionIn(list func() []sib, set func(id int64, pos float64), before, after int64) float64 {
	s := list()
	pos, ok := calcPos(s, before, after)
	if !ok {
		for i, x := range s {
			set(x.id, float64(i+1)*1000)
		}
		s = list()
		pos, _ = calcPos(s, before, after)
	}
	return pos
}

func sibsFrom(rows []Row, idCol string) []sib {
	out := make([]sib, 0, len(rows))
	for _, r := range rows {
		out = append(out, sib{r.Int(idCol), r["pos"].(float64)})
	}
	return out
}

// ---------- shared checks ----------

func (cx *Cx) requireLen(field, s string, min, max int) error {
	n := len([]rune(s))
	if n < min {
		return bad(field, "This can't be empty")
	}
	if n > max {
		return bad(field, fmt.Sprintf("Keep this under %d characters", max))
	}
	return nil
}

func (cx *Cx) userRow(id string) Row {
	return cx.q1("SELECT id,name,access,active FROM users WHERE id=?", id)
}

// userName is for activity text and notifications.
func (cx *Cx) userName(id string) string {
	if strings.HasPrefix(id, "automation:") {
		return "Automation"
	}
	if r := cx.userRow(id); r != nil {
		return r.Str("name")
	}
	return id
}
