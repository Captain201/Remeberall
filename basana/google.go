package main

// Google integration (docs/10): read-only, per User, optional. OAuth with PKCE, encrypted refresh tokens, polling for
// Calendar and linked Gmail threads, Picker token. Nothing here is reachable unless GoogleEnabled().

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	mrand "math/rand/v2"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const googleScopes = "openid email https://www.googleapis.com/auth/calendar.readonly https://www.googleapis.com/auth/gmail.readonly https://www.googleapis.com/auth/drive.readonly"

type gState struct {
	uid, verifier string
	exp           time.Time
}

type gToken struct {
	access string
	exp    time.Time
}

type googleSvc struct {
	mu     sync.Mutex
	states map[string]gState
	tokens map[string]gToken
	next   map[string]time.Time // next poll per user
	fails  map[string]int
	calAt  map[string]time.Time
	kick   chan string
	http   *http.Client
}

var gsvc = &googleSvc{states: map[string]gState{}, tokens: map[string]gToken{}, next: map[string]time.Time{}, fails: map[string]int{}, calAt: map[string]time.Time{},
	kick: make(chan string, 64), http: &http.Client{Timeout: 15 * time.Second}}

func (a *App) kickGoogle(uid string) {
	select {
	case gsvc.kick <- uid:
	default:
	}
}

// ---------- token encryption ----------

func (a *App) gcmKey() (cipher.AEAD, error) {
	secret, err := base64.StdEncoding.DecodeString(a.cfg.SecretKey)
	if err != nil || len(secret) < 16 {
		return nil, fmt.Errorf("bad BASANA_SECRET_KEY")
	}
	k, err := hkdf.Key(sha256.New, secret, nil, "basana google refresh token v1", 32)
	if err != nil {
		return nil, err
	}
	b, err := aes.NewCipher(k)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(b)
}

func (a *App) encToken(plain string) (string, error) {
	g, err := a.gcmKey()
	if err != nil {
		return "", err
	}
	nonce := make([]byte, g.NonceSize())
	rand.Read(nonce)
	return base64.StdEncoding.EncodeToString(g.Seal(nonce, nonce, []byte(plain), nil)), nil
}

func (a *App) decToken(enc string) (string, error) {
	g, err := a.gcmKey()
	if err != nil {
		return "", err
	}
	raw, err := base64.StdEncoding.DecodeString(enc)
	if err != nil || len(raw) < g.NonceSize() {
		return "", fmt.Errorf("bad token")
	}
	b, err := g.Open(nil, raw[:g.NonceSize()], raw[g.NonceSize():], nil)
	return string(b), err
}

// ---------- routes ----------

func (a *App) googleRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /google/connect", a.withUser(a.handleGConnect))
	mux.HandleFunc("GET /google/callback", a.withUser(a.handleGCallback))
	mux.HandleFunc("POST /google/disconnect", a.withUser(a.handleGDisconnect))
	mux.HandleFunc("GET /google/picker-token", a.withUser(a.handleGPicker))
	mux.HandleFunc("GET /api/gmail/threads", a.withUser(a.handleGThreads))
}

func randURL(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func (a *App) handleGConnect(w http.ResponseWriter, r *http.Request, u *User) {
	if !a.cfg.GoogleEnabled() || !u.Editor() {
		http.Redirect(w, r, "/?google=error", http.StatusSeeOther)
		return
	}
	state, verifier := randURL(24), randURL(48)
	gsvc.mu.Lock()
	for k, s := range gsvc.states {
		if time.Now().After(s.exp) {
			delete(gsvc.states, k)
		}
	}
	gsvc.states[state] = gState{u.ID, verifier, time.Now().Add(10 * time.Minute)}
	gsvc.mu.Unlock()
	ch := sha256.Sum256([]byte(verifier))
	q := url.Values{"client_id": {a.cfg.GoogleID}, "redirect_uri": {strings.TrimRight(a.cfg.AppURL, "/") + "/google/callback"}, "response_type": {"code"},
		"scope": {googleScopes}, "access_type": {"offline"}, "prompt": {"consent"}, "include_granted_scopes": {"true"}, "state": {state},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(ch[:])}, "code_challenge_method": {"S256"}}
	if u.Email != "" {
		q.Set("login_hint", u.Email)
	}
	http.Redirect(w, r, a.cfg.GoogleAuthBase+"?"+q.Encode(), http.StatusFound)
}

func (a *App) tokenCall(form url.Values) (map[string]any, int, error) {
	req, _ := http.NewRequest("POST", a.cfg.GoogleTokenURL, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := gsvc.http.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	var m map[string]any
	json.Unmarshal(b, &m)
	return m, res.StatusCode, nil
}

func (a *App) handleGCallback(w http.ResponseWriter, r *http.Request, u *User) {
	fail := func() { http.Redirect(w, r, "/?google=error", http.StatusSeeOther) }
	q := r.URL.Query()
	gsvc.mu.Lock()
	st, ok := gsvc.states[q.Get("state")]
	delete(gsvc.states, q.Get("state"))
	gsvc.mu.Unlock()
	if !a.cfg.GoogleEnabled() || !ok || st.uid != u.ID || time.Now().After(st.exp) || q.Get("code") == "" {
		fail()
		return
	}
	tok, code, err := a.tokenCall(url.Values{"code": {q.Get("code")}, "client_id": {a.cfg.GoogleID}, "client_secret": {a.cfg.GoogleSecret},
		"redirect_uri": {strings.TrimRight(a.cfg.AppURL, "/") + "/google/callback"}, "grant_type": {"authorization_code"}, "code_verifier": {st.verifier}})
	if err != nil || code != 200 {
		fail()
		return
	}
	refresh, _ := tok["refresh_token"].(string)
	access, _ := tok["access_token"].(string)
	granted, _ := tok["scope"].(string)
	for _, need := range []string{"calendar.readonly", "gmail.readonly", "drive.readonly"} {
		if !strings.Contains(granted, need) {
			fail()
			return
		}
	}
	if refresh == "" || access == "" {
		fail()
		return
	}
	info, _, _ := a.gRaw(access, "/oauth2/v3/userinfo")
	var ui struct {
		Email string `json:"email"`
		HD    string `json:"hd"`
	}
	json.Unmarshal(info, &ui)
	if a.cfg.GoogleDomain != "" && !strings.EqualFold(ui.HD, a.cfg.GoogleDomain) {
		fail()
		return
	}
	enc, err := a.encToken(refresh)
	if err != nil {
		fail()
		return
	}
	a.db.Tx(func(c *Conn) error {
		c.Exec(`INSERT INTO google_accounts(user_id,google_email,refresh_enc,scopes,connected_at,state) VALUES(?,?,?,?,?,'ok')
			ON CONFLICT(user_id) DO UPDATE SET google_email=excluded.google_email,refresh_enc=excluded.refresh_enc,scopes=excluded.scopes,connected_at=excluded.connected_at,state='ok',state_detail=''`,
			u.ID, ui.Email, enc, granted, nowUTC())
		c.Exec("UPDATE linked_threads SET state='ok',state_detail='' WHERE attached_by=? AND state='paused'", u.ID)
		touch(c, "google", "google", u.ID)
		return nil
	})
	gsvc.mu.Lock()
	gsvc.tokens[u.ID] = gToken{access, time.Now().Add(50 * time.Minute)}
	delete(gsvc.fails, u.ID)
	gsvc.mu.Unlock()
	a.hub.wake()
	a.kickGoogle(u.ID)
	http.Redirect(w, r, "/?google=connected", http.StatusSeeOther)
}

func (a *App) handleGDisconnect(w http.ResponseWriter, r *http.Request, u *User) {
	var enc string
	a.db.Do(func(c *Conn) error {
		if r, _ := c.One("SELECT refresh_enc FROM google_accounts WHERE user_id=?", u.ID); r != nil {
			enc = r.Str("refresh_enc")
		}
		return nil
	})
	if enc != "" {
		if rt, err := a.decToken(enc); err == nil {
			go func() { // best effort revoke
				gsvc.http.PostForm("https://oauth2.googleapis.com/revoke", url.Values{"token": {rt}})
			}()
		}
	}
	a.db.Tx(func(c *Conn) error {
		c.Exec("DELETE FROM google_accounts WHERE user_id=?", u.ID)
		c.Exec("DELETE FROM gcal_events WHERE user_id=?", u.ID)
		c.Exec("DELETE FROM gcal_calendars WHERE user_id=?", u.ID)
		c.Exec("UPDATE linked_threads SET state='paused',state_detail='The person who linked it disconnected Google' WHERE attached_by=?", u.ID)
		rows, _ := c.Query("SELECT id FROM linked_threads WHERE attached_by=?", u.ID)
		for _, t := range rows {
			touchID(c, "linked_threads", t.Int("id"))
		}
		touch(c, "google", "google", u.ID)
		return nil
	})
	gsvc.mu.Lock()
	delete(gsvc.tokens, u.ID)
	gsvc.mu.Unlock()
	a.hub.wake()
	jsonOK(w, map[string]any{"ok": true})
}

// accessToken returns a cached or freshly refreshed access token; marks the account broken on invalid_grant.
func (a *App) accessToken(uid string) (string, error) {
	gsvc.mu.Lock()
	if t, ok := gsvc.tokens[uid]; ok && time.Now().Before(t.exp) {
		gsvc.mu.Unlock()
		return t.access, nil
	}
	gsvc.mu.Unlock()
	var enc, state string
	a.db.Do(func(c *Conn) error {
		if r, _ := c.One("SELECT refresh_enc,state FROM google_accounts WHERE user_id=?", uid); r != nil {
			enc, state = r.Str("refresh_enc"), r.Str("state")
		}
		return nil
	})
	if enc == "" || state != "ok" {
		return "", fmt.Errorf("not connected")
	}
	rt, err := a.decToken(enc)
	if err != nil {
		return "", fmt.Errorf("stored token unreadable")
	}
	tok, code, err := a.tokenCall(url.Values{"refresh_token": {rt}, "client_id": {a.cfg.GoogleID}, "client_secret": {a.cfg.GoogleSecret}, "grant_type": {"refresh_token"}})
	if err != nil {
		return "", err
	}
	if code != 200 {
		if e, _ := tok["error"].(string); e == "invalid_grant" {
			a.markBroken(uid, "Google access was revoked or expired. Reconnect Google.")
		}
		return "", fmt.Errorf("token refresh failed (%d)", code)
	}
	at, _ := tok["access_token"].(string)
	exp, _ := tok["expires_in"].(float64)
	if exp < 120 {
		exp = 3000
	}
	gsvc.mu.Lock()
	gsvc.tokens[uid] = gToken{at, time.Now().Add(time.Duration(exp-60) * time.Second)}
	gsvc.mu.Unlock()
	return at, nil
}

func (a *App) markBroken(uid, detail string) {
	var cx *Cx
	a.db.Tx(func(c *Conn) error {
		r, _ := c.One("SELECT state FROM google_accounts WHERE user_id=?", uid)
		if r == nil || r.Str("state") == "broken" {
			return nil
		}
		c.Exec("UPDATE google_accounts SET state='broken',state_detail=? WHERE user_id=?", detail, uid)
		c.Exec("UPDATE linked_threads SET state='paused',state_detail='Reconnect Google' WHERE attached_by=? AND state='ok'", uid)
		rows, _ := c.Query("SELECT id FROM linked_threads WHERE attached_by=?", uid)
		for _, t := range rows {
			touchID(c, "linked_threads", t.Int("id"))
		}
		touch(c, "google", "google", uid)
		cx = a.sysCx(c)
		cx.notify(Note{Kind: "google.broken", To: []string{uid}, Title: "Reconnect Google", Message: detail, Link: "/settings", RefKind: "user", RefID: uid, RefLabel: "Google"})
		return cx.flushNotes()
	})
	if cx != nil {
		a.afterCommit(cx)
	}
}

func (a *App) gRaw(access, path string) ([]byte, int, error) {
	req, _ := http.NewRequest("GET", strings.TrimRight(a.cfg.GoogleAPIBase, "/")+path, nil)
	req.Header.Set("Authorization", "Bearer "+access)
	res, err := gsvc.http.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("unreachable")
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	return b, res.StatusCode, nil
}

func (a *App) gGet(uid, path string) ([]byte, int, error) {
	t, err := a.accessToken(uid)
	if err != nil {
		return nil, 0, err
	}
	return a.gRaw(t, path)
}

func (a *App) handleGPicker(w http.ResponseWriter, r *http.Request, u *User) {
	if !a.cfg.GoogleEnabled() || !u.Editor() {
		jsonErr(w, 404, "not_found", "Google isn't available")
		return
	}
	t, err := a.accessToken(u.ID)
	if err != nil {
		jsonErr(w, 409, "conflict", "Connect Google first")
		return
	}
	jsonOK(w, map[string]any{"token": t, "api_key": a.cfg.GoogleAPIKey, "app_id": a.cfg.GoogleProject})
}

func (a *App) handleGThreads(w http.ResponseWriter, r *http.Request, u *User) {
	if !a.cfg.GoogleEnabled() || !u.Editor() {
		jsonErr(w, 404, "not_found", "Google isn't available")
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	b, code, err := a.gGet(u.ID, "/gmail/v1/users/me/threads?maxResults=15&q="+url.QueryEscape(q))
	if err != nil || code != 200 {
		jsonErr(w, 409, "conflict", "Couldn't search Gmail. Reconnect Google and try again.")
		return
	}
	var list struct {
		Threads []struct {
			ID string `json:"id"`
		} `json:"threads"`
	}
	json.Unmarshal(b, &list)
	out := []map[string]any{}
	for _, t := range list.Threads {
		if m, err := a.fetchThread(u.ID, t.ID); err == nil {
			out = append(out, map[string]any{"id": t.ID, "subject": m.Subject, "participants": m.Participants, "last_at": m.LastAt, "snippet": firstSnippet(m.Snippets)})
		}
	}
	jsonOK(w, out)
}

func firstSnippet(s []string) string {
	if len(s) == 0 {
		return ""
	}
	return s[len(s)-1]
}

// ---------- Gmail threads ----------

type threadMeta struct {
	Subject      string
	Participants []map[string]string
	Count        int
	LastAt       string
	Snippets     []string
	HistoryID    string
}

func (a *App) fetchThread(uid, id string) (*threadMeta, error) {
	b, code, err := a.gGet(uid, "/gmail/v1/users/me/threads/"+url.PathEscape(id)+"?format=metadata&metadataHeaders=From&metadataHeaders=To&metadataHeaders=Subject&metadataHeaders=Date")
	if err != nil {
		return nil, err
	}
	if code == 404 {
		return nil, fmt.Errorf("gone")
	}
	if code != 200 {
		return nil, fmt.Errorf("gmail %d", code)
	}
	var t struct {
		HistoryID string `json:"historyId"`
		Messages  []struct {
			InternalDate string `json:"internalDate"`
			Snippet      string `json:"snippet"`
			Payload      struct {
				Headers []struct{ Name, Value string } `json:"headers"`
			} `json:"payload"`
		} `json:"messages"`
	}
	if json.Unmarshal(b, &t) != nil {
		return nil, fmt.Errorf("bad response")
	}
	m := &threadMeta{Count: len(t.Messages), HistoryID: t.HistoryID}
	seen := map[string]bool{}
	for i, msg := range t.Messages {
		for _, h := range msg.Payload.Headers {
			switch strings.ToLower(h.Name) {
			case "subject":
				if m.Subject == "" {
					m.Subject = h.Value
				}
			case "from", "to":
				for _, addr := range strings.Split(h.Value, ",") {
					addr = strings.TrimSpace(addr)
					if addr != "" && !seen[strings.ToLower(addr)] && len(m.Participants) < 20 {
						seen[strings.ToLower(addr)] = true
						m.Participants = append(m.Participants, map[string]string{"raw": trunc(addr, 120)})
					}
				}
			}
		}
		if i >= len(t.Messages)-5 {
			m.Snippets = append(m.Snippets, trunc(msg.Snippet, 200))
		}
		if ms := msg.InternalDate; ms != "" {
			var n int64
			fmt.Sscan(ms, &n)
			m.LastAt = time.UnixMilli(n).UTC().Format(time.RFC3339)
		}
	}
	return m, nil
}

func (a *App) syncThreads(uid string) {
	var rows []Row
	a.db.Do(func(c *Conn) error {
		rows, _ = c.Query("SELECT * FROM linked_threads WHERE attached_by=? AND state='ok'", uid)
		return nil
	})
	for _, th := range rows {
		m, err := a.fetchThread(uid, th.Str("thread_id"))
		if err != nil {
			if err.Error() == "gone" {
				a.db.Tx(func(c *Conn) error {
					c.Exec("UPDATE linked_threads SET state='error',state_detail='Thread no longer in Gmail',synced_at=? WHERE id=?", nowUTC(), th.Int("id"))
					touchID(c, "linked_threads", th.Int("id"))
					return nil
				})
				a.hub.wake()
			}
			continue
		}
		grew := m.Count > int(th.Int("message_count")) && th.Int("message_count") > 0
		changed := m.Count != int(th.Int("message_count")) || th.Str("subject") != m.Subject
		if !changed && th.Str("synced_at") != "" {
			continue
		}
		var cx *Cx
		a.db.Tx(func(c *Conn) error {
			c.Exec(`UPDATE linked_threads SET subject=?,participants=?,message_count=?,last_message_at=?,snippets=?,history_id=?,url=?,synced_at=? WHERE id=?`,
				m.Subject, toJSON(m.Participants), m.Count, m.LastAt, toJSON(m.Snippets), m.HistoryID,
				gmailURL(a.googleEmail(c, uid), th.Str("thread_id")), nowUTC(), th.Int("id"))
			touchID(c, "linked_threads", th.Int("id"))
			if grew && th.Int("task_id") != 0 { // a note's thread just refreshes; there is no task to tell
				cx = a.sysCx(c)
				tid := th.Int("task_id")
				cx.touch("tasks", tid)
				cx.activity(tid, cx.anyProject(tid), "email.reply", map[string]any{"subject": m.Subject})
				cx.emit(Event{Type: "email.reply", TaskID: tid, ProjectID: cx.anyProject(tid)})
				cx.notifyFollowers(tid, "email.thread_reply", "New reply on an email linked to "+cx.taskTitle(tid))
				return cx.flushNotes()
			}
			return nil
		})
		if cx != nil {
			a.afterCommit(cx)
		}
		a.hub.wake()
	}
}

func (a *App) googleEmail(c *Conn, uid string) string {
	if r, _ := c.One("SELECT google_email FROM google_accounts WHERE user_id=?", uid); r != nil {
		return r.Str("google_email")
	}
	return "0"
}

// ---------- Calendar ----------

func (a *App) syncCalendar(uid string, listToo bool) {
	if listToo {
		b, code, err := a.gGet(uid, "/calendar/v3/users/me/calendarList?minAccessRole=reader")
		if err == nil && code == 200 {
			var cl struct {
				Items []struct {
					ID, Summary, BackgroundColor string
					Primary                      bool
				} `json:"items"`
			}
			json.Unmarshal(b, &cl)
			a.db.Tx(func(c *Conn) error {
				first, _ := c.One("SELECT COUNT(*) AS n FROM gcal_calendars WHERE user_id=?", uid)
				for _, it := range cl.Items {
					sel := 0
					if first.Int("n") == 0 && it.Primary {
						sel = 1
					}
					c.Exec(`INSERT INTO gcal_calendars(user_id,cal_id,summary,colour,selected) VALUES(?,?,?,?,?)
						ON CONFLICT(user_id,cal_id) DO UPDATE SET summary=excluded.summary,colour=excluded.colour`, uid, it.ID, trunc(it.Summary, 100), it.BackgroundColor, sel)
				}
				touch(c, "google", "google", uid)
				return nil
			})
		}
	}
	var cals []Row
	a.db.Do(func(c *Conn) error {
		cals, _ = c.Query("SELECT cal_id FROM gcal_calendars WHERE user_id=? AND selected=1", uid)
		return nil
	})
	now := time.Now()
	for _, cal := range cals {
		p := "/calendar/v3/calendars/" + url.PathEscape(cal.Str("cal_id")) + "/events?singleEvents=true&orderBy=startTime&maxResults=500&timeMin=" +
			url.QueryEscape(now.AddDate(0, 0, -30).Format(time.RFC3339)) + "&timeMax=" + url.QueryEscape(now.AddDate(0, 0, 120).Format(time.RFC3339))
		b, code, err := a.gGet(uid, p)
		if err != nil || code != 200 {
			continue
		}
		var ev struct {
			Items []struct {
				ID, Summary, Location, HTMLLink, Status string
				Start, End                              struct{ Date, DateTime string }
			} `json:"items"`
		}
		json.Unmarshal(b, &ev)
		a.db.Tx(func(c *Conn) error {
			old := map[string]string{}
			orows, _ := c.Query("SELECT event_id,summary,start,end,location FROM gcal_events WHERE user_id=? AND cal_id=?", uid, cal.Str("cal_id"))
			for _, o := range orows {
				old[o.Str("event_id")] = o.Str("summary") + "|" + o.Str("start") + "|" + o.Str("end") + "|" + o.Str("location")
			}
			seen := map[string]bool{}
			for _, e := range ev.Items {
				if e.Status == "cancelled" {
					continue
				}
				start, end, allDay := e.Start.DateTime, e.End.DateTime, 0
				if start == "" {
					start, end, allDay = e.Start.Date, e.End.Date, 1
				}
				if start == "" {
					continue
				}
				seen[e.ID] = true
				sum := e.Summary
				if sum == "" {
					sum = "(no title)"
				}
				if old[e.ID] == trunc(sum, 200)+"|"+start+"|"+end+"|"+trunc(e.Location, 200) {
					continue
				}
				c.Exec(`INSERT INTO gcal_events(user_id,cal_id,event_id,summary,start,end,all_day,location,url) VALUES(?,?,?,?,?,?,?,?,?)
					ON CONFLICT(user_id,cal_id,event_id) DO UPDATE SET summary=excluded.summary,start=excluded.start,end=excluded.end,all_day=excluded.all_day,location=excluded.location,url=excluded.url`,
					uid, cal.Str("cal_id"), e.ID, trunc(sum, 200), start, end, allDay, trunc(e.Location, 200), e.HTMLLink)
				touch(c, "gcal", cal.Str("cal_id")+"|"+e.ID, uid)
			}
			for id := range old {
				if !seen[id] {
					c.Exec("DELETE FROM gcal_events WHERE user_id=? AND cal_id=? AND event_id=?", uid, cal.Str("cal_id"), id)
					touch(c, "gcal", cal.Str("cal_id")+"|"+id, uid)
				}
			}
			return nil
		})
	}
	c := a.db
	c.Do(func(c *Conn) error {
		c.Exec("UPDATE google_accounts SET last_sync_at=? WHERE user_id=?", nowUTC(), uid)
		return nil
	})
	a.hub.wake()
}

// ---------- loop and commands ----------

func (a *App) googleLoop(stop <-chan struct{}) {
	if !a.cfg.GoogleEnabled() {
		return
	}
	poll := time.Duration(a.cfg.GooglePollSecs) * time.Second
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
	run := func(uid string, force bool) {
		gsvc.mu.Lock()
		due := force || !time.Now().Before(gsvc.next[uid])
		calDue := force || time.Since(gsvc.calAt[uid]) > 5*time.Minute
		listDue := gsvc.calAt[uid].IsZero() || time.Since(gsvc.calAt[uid]) > time.Hour
		gsvc.mu.Unlock()
		if !due {
			return
		}
		func() {
			defer func() {
				if p := recover(); p != nil {
					log.Printf("[google] panic: %v", p)
				}
			}()
			if _, err := a.accessToken(uid); err != nil {
				gsvc.mu.Lock()
				gsvc.fails[uid]++
				d := time.Duration(1<<min(gsvc.fails[uid], 6)) * poll
				if d > 15*time.Minute {
					d = 15 * time.Minute
				}
				gsvc.next[uid] = time.Now().Add(d)
				gsvc.mu.Unlock()
				return
			}
			a.syncThreads(uid)
			if calDue {
				a.syncCalendar(uid, listDue || force)
				gsvc.mu.Lock()
				if listDue {
					gsvc.calAt[uid] = time.Now()
				} else if gsvc.calAt[uid].IsZero() {
					gsvc.calAt[uid] = time.Now()
				}
				gsvc.mu.Unlock()
			}
			gsvc.mu.Lock()
			delete(gsvc.fails, uid)
			gsvc.next[uid] = time.Now().Add(poll + time.Duration(mrand.Int64N(int64(poll/5)+1)))
			gsvc.mu.Unlock()
		}()
	}
	for {
		select {
		case <-stop:
			return
		case uid := <-gsvc.kick:
			run(uid, true)
		case <-tick.C:
			var users []Row
			a.db.Do(func(c *Conn) error {
				users, _ = c.Query("SELECT user_id FROM google_accounts WHERE state='ok'")
				return nil
			})
			for _, u := range users {
				run(u.Str("user_id"), false)
			}
		}
	}
}

func init() {
	reg("link.attach_thread", cmdThreadAttach)
	reg("link.detach_thread", cmdThreadDetach)
	reg("link.refresh_thread", cmdThreadRefresh)
	reg("google.select_calendars", cmdSelectCals)
}

func (cx *Cx) googleOK() error {
	if !cx.app.cfg.GoogleEnabled() {
		return conflict("Google isn't set up on this server")
	}
	r := cx.q1("SELECT state FROM google_accounts WHERE user_id=?", cx.actor)
	if r == nil || r.Str("state") != "ok" {
		return conflict("Connect Google in Settings first")
	}
	return nil
}

func cmdThreadAttach(cx *Cx, a Args) (any, error) {
	tid, nid := a.Int("task_id"), a.Int("note_id") // on a task, or on a project note (note_id wins)
	if nid != 0 {
		tid = 0
	}
	if err := cx.mayAttach(tid, nid); err != nil {
		return nil, err
	}
	if err := cx.googleOK(); err != nil {
		return nil, err
	}
	th := a.Str("thread_id")
	if len(th) < 4 || len(th) > 64 || strings.Trim(th, "0123456789abcdefABCDEF") != "" {
		return nil, bad("thread_id", "That doesn't look like a Gmail thread")
	}
	if r := cx.q1("SELECT id FROM linked_threads WHERE task_id=? AND note_id=? AND thread_id=?", tid, nid, th); r != nil {
		return map[string]any{"id": r.Int("id")}, nil
	}
	id := cx.exec("INSERT INTO linked_threads(task_id,note_id,thread_id,attached_by,added_at) VALUES(?,?,?,?,?)", tid, nid, th, cx.actor, cx.now)
	cx.touch("linked_threads", id)
	if tid != 0 {
		cx.activity(tid, cx.anyProject(tid), "email.linked", nil)
	}
	cx.app.kickGoogle(cx.actor)
	return map[string]any{"id": id}, nil
}

func (cx *Cx) threadFor(id int64) (Row, error) {
	t := cx.q1("SELECT * FROM linked_threads WHERE id=?", id)
	if t == nil {
		return nil, notFound("Email thread")
	}
	if err := cx.mayAttach(t.Int("task_id"), t.Int("note_id")); err != nil {
		return nil, err
	}
	return t, nil
}

func cmdThreadDetach(cx *Cx, a Args) (any, error) {
	t, err := cx.threadFor(a.Int("id"))
	if err != nil {
		return nil, err
	}
	cx.exec("DELETE FROM linked_threads WHERE id=?", t.Int("id"))
	cx.touch("linked_threads", t.Int("id"))
	return nil, nil
}

func cmdThreadRefresh(cx *Cx, a Args) (any, error) {
	t, err := cx.threadFor(a.Int("id"))
	if err != nil {
		return nil, err
	}
	if t.Str("attached_by") != cx.actor {
		// take over sync: re-attach under the acting User's mailbox
		if err := cx.googleOK(); err != nil {
			return nil, err
		}
		cx.exec("UPDATE linked_threads SET attached_by=?,state='ok',state_detail='',synced_at=NULL WHERE id=?", cx.actor, t.Int("id"))
	} else {
		cx.exec("UPDATE linked_threads SET state='ok',state_detail='',synced_at=NULL WHERE id=?", t.Int("id"))
	}
	cx.touch("linked_threads", t.Int("id"))
	cx.app.kickGoogle(cx.actor)
	return nil, nil
}

func cmdSelectCals(cx *Cx, a Args) (any, error) {
	if err := cx.googleOK(); err != nil {
		return nil, err
	}
	want := map[string]bool{}
	for _, s := range a.Strs("cal_ids") {
		want[s] = true
	}
	rows, _ := cx.c.Query("SELECT cal_id FROM gcal_calendars WHERE user_id=?", cx.actor)
	for _, r := range rows {
		cx.exec("UPDATE gcal_calendars SET selected=? WHERE user_id=? AND cal_id=?", btoi(want[r.Str("cal_id")]), cx.actor, r.Str("cal_id"))
	}
	cx.touchU("google", "google", cx.actor)
	cx.app.kickGoogle(cx.actor)
	return nil, nil
}

// gmailURL opens a thread in the right Google account by email (authuser), so it does not depend on which
// position (u/0, u/1 ...) that account has in the browser. The /mail/u/<email>/ form is rejected by Gmail.
func gmailURL(email, threadID string) string {
	return "https://mail.google.com/mail/?authuser=" + url.QueryEscape(email) + "#all/" + threadID
}
