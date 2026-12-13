package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const cookieName = "basana_session"

// User is a signed-in person as the server sees them for one request.
type User struct {
	ID, Name, Email, Role string
	Access                string // "editor" or "viewer": the level from the SSO token at sign-in
	Admin                 bool
}

func (u *User) Editor() bool { return u.Access == "editor" }

type ctxKey struct{}

func userFrom(r *http.Request) *User {
	u, _ := r.Context().Value(ctxKey{}).(*User)
	return u
}

// isAdmin: environment list, or the admins table.
func (a *App) isAdmin(c *Conn, id string) bool {
	if a.cfg.AdminIDs[id] {
		return true
	}
	r, _ := c.One("SELECT 1 AS x FROM admins WHERE user_id=?", id)
	return r != nil
}

// upsertUser records who someone is from their token and returns whether they may sign in.
func (a *App) upsertUser(c *Conn, id, name, email, role, access string) (allowed bool, err error) {
	if name == "" {
		name = id
	}
	if access != "editor" {
		access = "viewer"
	}
	ex, err := c.One("SELECT active FROM users WHERE id=?", id)
	if err != nil {
		return false, err
	}
	if ex == nil {
		_, _, err = c.Exec("INSERT INTO users(id,name,email,role,access,active,last_seen) VALUES(?,?,?,?,?,1,?)", id, name, email, role, access, nowUTC())
		touch(c, "users", id, "")
		return err == nil, err
	}
	_, _, err = c.Exec("UPDATE users SET name=?,email=?,role=?,access=?,last_seen=? WHERE id=?", name, email, role, access, nowUTC(), id)
	touch(c, "users", id, "")
	return ex.Int("active") == 1, err
}

// ensureUserSeeds creates the default My Tasks Sections for a User on first sign-in (docs/03 section 7).
func (a *App) ensureUserSeeds(c *Conn, id string) error {
	r, _ := c.One("SELECT COUNT(*) AS n FROM my_sections WHERE user_id=?", id)
	if r.Int("n") > 0 {
		return nil
	}
	for i, n := range []string{"Recently assigned", "Today", "Next", "Later"} {
		sid, _, err := c.Exec("INSERT INTO my_sections(user_id,name,pos,is_inbox) VALUES(?,?,?,?)", id, n, float64((i+1)*1000), btoi(i == 0))
		if err != nil {
			return err
		}
		touch(c, "my_sections", fmt.Sprint(sid), id)
	}
	return nil
}

// authenticate finds the User for a request, or nil.
func (a *App) authenticate(r *http.Request) *User {
	switch a.authMode() { // accounts.go
	case authOpen: // docs/11 section 1
		return a.openUser()
	case authShared: // BASANA_PASSWORD (login.go)
		if !a.sessionValid(r) {
			return nil
		}
		return a.openUser()
	}
	// Captain's Tools and local accounts: the session row names the User (sessions.go stores only token hashes).
	ck, err := r.Cookie(cookieName)
	if err != nil || ck.Value == "" {
		return nil
	}
	var u *User
	a.db.Do(func(c *Conn) error {
		s, _ := c.One("SELECT user_id,access,expires FROM sessions WHERE token=?", hashToken(ck.Value))
		if s == nil || s.Int("expires") < time.Now().Unix() {
			return nil
		}
		row, _ := c.One("SELECT id,name,email,role,active FROM users WHERE id=?", s.Str("user_id"))
		if row == nil || row.Int("active") != 1 {
			return nil
		}
		u = &User{ID: row.Str("id"), Name: row.Str("name"), Email: row.Str("email"), Role: row.Str("role"),
			Access: s.Str("access"), Admin: a.isAdmin(c, row.Str("id"))}
		return nil
	})
	return u
}

// openUser is the single built-in User for open mode, or the BASANA_DEV_USER.
func (a *App) openUser() *User {
	u := &User{ID: "local", Name: "Local user", Access: "editor", Admin: true}
	if d := a.cfg.DevUser; d != nil {
		u = &User{ID: d.ID, Name: d.Name, Access: d.Access, Admin: a.cfg.AdminIDs[d.ID] || d.ID == "local"}
	}
	a.openOnce.Do(func() {
		a.db.Tx(func(c *Conn) error {
			if _, err := a.upsertUser(c, u.ID, u.Name, "", "", u.Access); err != nil {
				return err
			}
			return a.ensureUserSeeds(c, u.ID)
		})
		a.hub.wake()
	})
	return u
}

// withUser wraps an API handler: 401 JSON when signed out.
func (a *App) withUser(h func(http.ResponseWriter, *http.Request, *User)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u := a.authenticate(r)
		if u == nil {
			jsonErr(w, 401, "signed_out", "Sign in required")
			return
		}
		h(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, u)), u)
	}
}

func (a *App) adminOnly(h func(http.ResponseWriter, *http.Request, *User)) http.HandlerFunc {
	return a.withUser(func(w http.ResponseWriter, r *http.Request, u *User) {
		if !u.Admin {
			jsonErr(w, 403, "forbidden", "Admins only")
			return
		}
		h(w, r, u)
	})
}

func jsonErr(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]any{"ok": false, "code": code, "error": msg})
}

func jsonOK(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

// readToken accepts form field t, JSON {"t":...} or a bare token body (limit 16 KB).
func readToken(r *http.Request) string {
	b, _ := io.ReadAll(io.LimitReader(r.Body, 16<<10))
	body := strings.TrimSpace(string(b))
	if ct := r.Header.Get("Content-Type"); strings.HasPrefix(ct, "application/x-www-form-urlencoded") {
		v, _ := url.ParseQuery(body)
		return v.Get("t")
	}
	if strings.HasPrefix(body, "{") {
		var j struct {
			T string `json:"t"`
		}
		json.Unmarshal(b, &j)
		return j.T
	}
	if strings.HasPrefix(body, "t=") {
		v, _ := url.ParseQuery(body)
		return v.Get("t")
	}
	return body
}

// handleSSO: POST /sso. Verify, create a session, set the cookie, 303 to next or /.
func (a *App) handleSSO(w http.ResponseWriter, r *http.Request) {
	if a.cfg.SSOSecret == "" {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	tok := readToken(r)
	p, err := verifyToken(a.cfg.SSOSecret, tok)
	now := time.Now()
	if err == nil {
		err = checkClaims(p, "login", a.cfg.SSOAudience, now, true)
	}
	if err == nil {
		exp, _ := p["exp"].(float64)
		if !a.jti.use(tokenID(p, tok), int64(exp), now) {
			err = errToken
		}
	}
	if err != nil {
		log.Printf("[sso] login refused")
		a.signedOutPage(w, 401, "This sign-in link is invalid or has expired.")
		return
	}
	id := sub(p)
	access, _ := p["access"].(string)
	role, _ := p["role"].(string)
	if access == "" { // fallback mapping when the token has no access claim
		access = a.cfg.roleAccess(strings.ToLower(role))
	}
	name, _ := p["name"].(string)
	email, _ := p["email"].(string)
	var allowed bool
	var token string
	err = a.db.Tx(func(c *Conn) error {
		ok, e := a.upsertUser(c, id, name, email, role, access)
		if e != nil {
			return e
		}
		allowed = ok
		if !ok {
			return nil
		}
		if e := a.ensureUserSeeds(c, id); e != nil {
			return e
		}
		acc := "viewer"
		if access == "editor" {
			acc = "editor"
		}
		token, e = newSession(c, id, acc, a.cfg.SessionTTL)
		return e
	})
	a.hub.wake()
	if err != nil {
		log.Printf("[sso] error: %v", err)
		a.signedOutPage(w, 500, "Something went wrong signing you in.")
		return
	}
	if !allowed {
		a.signedOutPage(w, 403, "Your Remeberall access has been paused by an Admin.")
		return
	}
	a.endSession(r)
	a.setSessionCookie(w, r, token)
	log.Printf("[sso] signed in user %s (%s)", id, access)
	next := "/"
	if n, ok := p["next"].(string); ok {
		next = safeNext(n)
	}
	http.Redirect(w, r, next, http.StatusSeeOther)
}

// handleSSOLogout: POST /sso/logout (server to server). Ends the User's sessions and closes their streams.
func (a *App) handleSSOLogout(w http.ResponseWriter, r *http.Request) {
	tok := readToken(r)
	p, err := verifyToken(a.cfg.SSOSecret, tok)
	now := time.Now()
	if err == nil {
		err = checkClaims(p, "logout", a.cfg.SSOAudience, now, true)
	}
	if err == nil {
		exp, _ := p["exp"].(float64)
		if !a.jti.use(tokenID(p, tok), int64(exp), now) {
			err = errToken
		}
	}
	if err != nil {
		jsonErr(w, 401, "invalid", "invalid token")
		return
	}
	id := sub(p)
	iat, hasIat := p["iat"].(float64)
	a.db.Do(func(c *Conn) error {
		if hasIat {
			_, _, e := c.Exec("DELETE FROM sessions WHERE user_id=? AND iat<=?", id, int64(iat)*1000+999)
			return e
		}
		_, _, e := c.Exec("DELETE FROM sessions WHERE user_id=?", id)
		return e
	})
	a.hub.closeUser(id)
	log.Printf("[sso] signed out user %s", id)
	jsonOK(w, map[string]any{"ok": true})
}

// signedOutPage is a small self-contained page: no app files are served to signed-out visitors.
func (a *App) signedOutPage(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	btn := ""
	switch a.authMode() {
	case authAccounts:
		btn = `<form method="post" action="/login"><input name="username" placeholder="Username" aria-label="Username" autocomplete="username" autocapitalize="none" spellcheck="false" required autofocus>` +
			`<input type="password" name="password" placeholder="Password" aria-label="Password" autocomplete="current-password" required><button class="b" type="submit">Sign in</button></form>`
	case authShared:
		btn = `<form method="post" action="/login"><input type="password" name="password" placeholder="Password" aria-label="Password" autocomplete="current-password" required autofocus><button class="b" type="submit">Sign in</button></form>`
	}
	if btn == "" && a.cfg.SSOLoginURL != "" {
		btn = `<a class="b" href="` + htmlEsc(a.cfg.SSOLoginURL) + `">Sign in with Captain's Tools</a>`
	}
	fmt.Fprintf(w, `<!doctype html><html lang="en-AU"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1,viewport-fit=cover">
<title>Remeberall</title><link rel="icon" href="/img/icon-64.png"><link rel="manifest" href="/manifest.webmanifest"><meta name="theme-color" content="#161514">
<style>html,body{margin:0;height:100%%;background:#161514;color:#f2efe9;font:15px/1.5 system-ui,sans-serif}
.w{min-height:100%%;box-sizing:border-box;display:flex;flex-direction:column;align-items:center;justify-content:center;gap:18px;text-align:center;padding:calc(24px + env(safe-area-inset-top,0px)) 24px calc(24px + env(safe-area-inset-bottom,0px))}
img{width:min(300px,70vw)}p{color:#a39e95;margin:0;max-width:40ch}.b{background:#6fbf73;color:#10200f;padding:11px 20px;border-radius:10px;text-decoration:none;font-weight:600;border:0;font:inherit;cursor:pointer}
form{display:flex;flex-direction:column;gap:10px;width:min(300px,80vw)}input{background:#232120;color:#f2efe9;border:1px solid #3a3734;border-radius:10px;padding:11px 14px;font:inherit;font-size:16px;min-height:46px;box-sizing:border-box}.b{min-height:46px}</style>
</head><body><div class="w"><img src="/img/logo-dark.png" alt="Remeberall"><p>%s</p>%s</div></body></html>`, htmlEsc(msg), btn)
}

func htmlEsc(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#39;").Replace(s)
}

// publicPaths may be fetched without a session (docs/11 section 2). App shell JS/CSS are NOT public.
func publicPath(p string) bool {
	switch p {
	case "/api/health", "/healthz", "/favicon.ico", "/manifest.webmanifest", "/sw.js", "/offline.html", "/sso", "/sso/logout", "/ct/receipt", "/ct/status", "/login":
		return true
	}
	return strings.HasPrefix(p, "/img/logo-") || strings.HasPrefix(p, "/img/icon-")
}

// sameOrigin implements the Origin check from docs/13 section 3.
func (a *App) sameOrigin(r *http.Request) bool {
	o := r.Header.Get("Origin")
	if o == "" {
		return true
	}
	u, err := url.Parse(o)
	if err != nil {
		return false
	}
	if u.Host == r.Host {
		return true
	}
	if a.cfg.AppURL != "" {
		if au, err := url.Parse(a.cfg.AppURL); err == nil && au.Host == u.Host {
			return true
		}
	}
	return false
}

func isWrite(m string) bool { return m == "POST" || m == "PUT" || m == "DELETE" || m == "PATCH" }

// gate is the outer middleware: CSRF for writes, sign-in page for unauthenticated page loads.
func (a *App) gate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		exempt := p == "/sso" || p == "/sso/logout" || p == "/ct/receipt" || p == "/ct/status" || p == "/login" // /login checks Origin itself
		if isWrite(r.Method) && !exempt {
			// The custom header cannot be sent cross-site without a CORS preflight, which BAsana never grants;
			// Origin and Sec-Fetch-Site are checked as well where the browser sends them.
			if r.Header.Get("X-Requested-With") != "basana" || !a.sameOrigin(r) || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
				jsonErr(w, 403, "forbidden", "Request refused")
				return
			}
		}
		if publicPath(p) || strings.HasPrefix(p, "/api/") || strings.HasPrefix(p, "/files/") || strings.HasPrefix(p, "/google/") {
			next.ServeHTTP(w, r)
			return
		}
		if a.authenticate(r) == nil {
			a.signedOutPage(w, 401, "Sign in to continue.")
			return
		}
		next.ServeHTTP(w, r)
	})
}
