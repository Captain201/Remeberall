package main

import (
	"crypto/sha256"
	"crypto/subtle"
	"log"
	"net/http"
	"sync"
	"time"
)

// Shared-password sign-in for standalone use (BASANA_PASSWORD).
//
// Only applies in open mode (no SSO_SECRET): everyone who knows the password becomes the one built-in
// Local user, exactly as open mode already does, but only after signing in. Sessions use the same
// `sessions` table and `basana_session` cookie as Captain's Tools sign-in, so expiry and clean-up
// (SSO_SESSION_HOURS) work the same way.

func (a *App) passwordMode() bool { return a.cfg.SSOSecret == "" && a.cfg.Password != "" }

// pwMu makes password checks take turns, and each wrong guess holds it for a second, so guessing is
// capped at about one try a second across all clients. (A per-IP limit would not help: behind Docker's
// port publishing every client can appear to come from the same address.)
var pwMu sync.Mutex

// passwordOK compares in constant time; hashing first makes the lengths equal.
func passwordOK(want, got string) bool {
	w, g := sha256.Sum256([]byte(want)), sha256.Sum256([]byte(got))
	return subtle.ConstantTimeCompare(w[:], g[:]) == 1
}

// passwordSession reports whether the request carries a live session.
func (a *App) passwordSession(r *http.Request) bool {
	ck, err := r.Cookie(cookieName)
	if err != nil || ck.Value == "" {
		return false
	}
	ok := false
	a.db.Do(func(c *Conn) error {
		s, _ := c.One("SELECT expires FROM sessions WHERE token=?", ck.Value)
		ok = s != nil && s.Int("expires") >= time.Now().Unix()
		return nil
	})
	return ok
}

// handleLogin: POST /login, form field "password". A plain HTML form cannot send X-Requested-With,
// so the gate lets this path through and the Origin check happens here instead.
func (a *App) handleLogin(w http.ResponseWriter, r *http.Request) {
	if !a.passwordMode() {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	if !a.sameOrigin(r) {
		a.signedOutPage(w, 403, "Request refused.")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	pw := r.PostFormValue("password")

	pwMu.Lock()
	ok := passwordOK(a.cfg.Password, pw)
	if !ok {
		time.Sleep(time.Second)
	}
	pwMu.Unlock()
	if !ok {
		log.Printf("[login] wrong password from %s", r.RemoteAddr)
		a.signedOutPage(w, 401, "That password isn't right.")
		return
	}

	u := a.openUser()
	token, now := randHex(32), time.Now()
	err := a.db.Do(func(c *Conn) error {
		_, _, e := c.Exec("INSERT INTO sessions(token,user_id,access,iat,expires) VALUES(?,?,?,?,?)",
			token, u.ID, u.Access, now.UnixMilli(), now.Add(a.cfg.SessionTTL).Unix())
		return e
	})
	if err != nil {
		log.Printf("[login] error: %v", err)
		a.signedOutPage(w, 500, "Something went wrong signing you in.")
		return
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: a.cfg.HTTPS(), MaxAge: int(a.cfg.SessionTTL.Seconds())})
	log.Printf("[login] signed in from %s", r.RemoteAddr)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// handleLogout: POST /logout from the app (X-Requested-With checked by the gate). Ends this browser's session only.
func (a *App) handleLogout(w http.ResponseWriter, r *http.Request) {
	if ck, err := r.Cookie(cookieName); err == nil && ck.Value != "" {
		a.db.Do(func(c *Conn) error {
			_, _, e := c.Exec("DELETE FROM sessions WHERE token=?", ck.Value)
			return e
		})
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: a.cfg.HTTPS(), MaxAge: -1})
	jsonOK(w, map[string]any{"ok": true})
}
