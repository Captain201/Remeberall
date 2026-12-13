package main

import (
	"crypto/sha256"
	"crypto/subtle"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
)

// BAsana's own sign-in page, for the two modes that have one (accounts.go):
//
//	accounts  username + password, checked against the accounts table (PBKDF2)
//	password  one shared BASANA_PASSWORD; everyone who knows it becomes the built-in Local user
//
// Both create a normal row in `sessions` (sessions.go) and set the basana_session cookie, so expiry, clean-up
// and sign-out work as they do for Captain's Tools sign-in.

// pwMu makes shared-password checks take turns, and each wrong guess holds it for loginFailDelay, so guessing
// that one password is capped at about one try a second across all clients.
var pwMu sync.Mutex

// passwordOK compares in constant time; hashing first makes the lengths equal.
func passwordOK(want, got string) bool {
	w, g := sha256.Sum256([]byte(want)), sha256.Sum256([]byte(got))
	return subtle.ConstantTimeCompare(w[:], g[:]) == 1
}

// sessionValid reports whether the request carries a live session (shared-password mode).
func (a *App) sessionValid(r *http.Request) bool {
	ck, err := r.Cookie(cookieName)
	if err != nil || ck.Value == "" {
		return false
	}
	ok := false
	a.db.Do(func(c *Conn) error {
		s, _ := c.One("SELECT expires FROM sessions WHERE token=?", hashToken(ck.Value))
		ok = s != nil && s.Int("expires") >= time.Now().Unix()
		return nil
	})
	return ok
}

// handleLogin: POST /login with form fields username (accounts mode) and password.
func (a *App) handleLogin(w http.ResponseWriter, r *http.Request) {
	mode := a.authMode()
	if mode != authAccounts && mode != authShared {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	// A plain HTML form cannot send X-Requested-With, so the gate lets /login through and this stricter
	// Origin/Referer check (plus SameSite cookies) stands in for it.
	if !a.strictSameOrigin(r) {
		a.signedOutPage(w, 403, "Request refused. Open Remeberall from its own address and try again.")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	username := strings.TrimSpace(r.PostFormValue("username"))
	pw := r.PostFormValue("password")
	ip := a.clientIP(r)

	keys := []string{"ip:" + ip}
	userKey := ""
	if mode == authAccounts {
		userKey = "user:" + strings.ToLower(username)
		keys = append(keys, userKey)
	}
	if wait := a.loginLim.blocked(keys...); wait > 0 {
		log.Printf("[login] refused while locked out: %s", ip)
		mins := int(wait.Minutes()) + 1
		a.signedOutPage(w, http.StatusTooManyRequests, fmt.Sprintf("Too many sign-in attempts. Try again in %d minute%s.", mins, plural(mins)))
		return
	}

	var userID, access string
	ok := false
	if mode == authShared {
		pwMu.Lock()
		ok = passwordOK(a.cfg.Password, pw)
		if !ok {
			time.Sleep(loginFailDelay)
		}
		pwMu.Unlock()
		if ok {
			u := a.openUser()
			userID, access = u.ID, u.Access
		}
	} else {
		ok, userID, access = a.checkAccount(username, pw)
		if !ok {
			time.Sleep(loginFailDelay)
		}
	}
	if !ok {
		a.loginLim.fail(keys...)
		log.Printf("[login] failed sign-in from %s", ip) // never the username or password: either may be the other mistyped
		msg := "That password isn't right."
		if mode == authAccounts {
			msg = "Wrong username or password." // the same answer whether or not the username exists
		}
		a.signedOutPage(w, 401, msg)
		return
	}
	if userKey != "" {
		a.loginLim.reset(userKey)
	}

	a.endSession(r) // a new token on every sign-in: never keep using one that existed before it
	var tok string
	err := a.db.Tx(func(c *Conn) error {
		var e error
		if tok, e = newSession(c, userID, access, a.cfg.SessionTTL); e != nil {
			return e
		}
		_, _, e = c.Exec("UPDATE users SET last_seen=? WHERE id=?", nowUTC(), userID)
		return e
	})
	if err != nil {
		log.Printf("[login] error: %v", err)
		a.signedOutPage(w, 500, "Something went wrong signing you in.")
		return
	}
	a.setSessionCookie(w, r, tok)
	log.Printf("[login] signed in user %s from %s", userID, ip)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// handleLogout: POST /logout from the app (X-Requested-With checked by the gate). Ends this browser's session.
func (a *App) handleLogout(w http.ResponseWriter, r *http.Request) {
	a.endSession(r)
	a.clearSessionCookie(w, r)
	jsonOK(w, map[string]any{"ok": true})
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
