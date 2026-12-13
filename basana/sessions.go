package main

import (
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Sessions (every sign-in mode): the cookie holds a random 256-bit token; the database keeps only its SHA-256,
// so a copy of the database (or a backup) cannot be used to sign in. Sessions written before this change stored
// the token itself; they simply stop matching, and those people sign in once more.

func hashToken(tok string) string {
	s := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(s[:])
}

// newSession stores a new session and returns the raw token for the cookie.
func newSession(c *Conn, userID, access string, ttl time.Duration) (string, error) {
	tok, now := randHex(32), time.Now()
	_, _, err := c.Exec("INSERT INTO sessions(token,user_id,access,iat,expires) VALUES(?,?,?,?,?)",
		hashToken(tok), userID, access, now.UnixMilli(), now.Add(ttl).Unix())
	return tok, err
}

// secureRequest: the browser reached us over HTTPS (served natively, through a TLS proxy named in APP_URL, or a
// trusted proxy that says so). Decides the cookie's Secure flag and HSTS.
func (a *App) secureRequest(r *http.Request) bool {
	return a.cfg.HTTPS() || r.TLS != nil || (a.cfg.TrustProxy && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https"))
}

func (a *App) setSessionCookie(w http.ResponseWriter, r *http.Request, tok string) {
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: tok, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: a.secureRequest(r), MaxAge: int(a.cfg.SessionTTL.Seconds())})
}

func (a *App) clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: a.secureRequest(r), MaxAge: -1})
}

// endSession deletes the session the request's cookie points at (logout, and before a new sign-in).
func (a *App) endSession(r *http.Request) {
	ck, err := r.Cookie(cookieName)
	if err != nil || ck.Value == "" {
		return
	}
	a.db.Do(func(c *Conn) error {
		_, _, e := c.Exec("DELETE FROM sessions WHERE token=?", hashToken(ck.Value))
		return e
	})
}

// clientIP is the address used for sign-in rate limits. Behind a reverse proxy every request comes from the
// proxy, so with TRUST_PROXY the last X-Forwarded-For entry (the one the proxy itself added) is used instead.
func (a *App) clientIP(r *http.Request) string {
	if a.cfg.TrustProxy {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			parts := strings.Split(xff, ",")
			if ip := strings.TrimSpace(parts[len(parts)-1]); net.ParseIP(ip) != nil {
				return ip
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// strictSameOrigin is the CSRF check for the sign-in form, which (being a plain HTML form) cannot carry the
// X-Requested-With header the app's own requests use. Origin must be present and ours; failing that, Referer.
// A request with neither is refused.
func (a *App) strictSameOrigin(r *http.Request) bool {
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		return false
	}
	if r.Header.Get("Origin") != "" {
		return a.sameOrigin(r)
	}
	ref, err := url.Parse(r.Header.Get("Referer"))
	if err != nil || ref.Host == "" {
		return false
	}
	return a.hostIsOurs(ref.Host, r)
}

func (a *App) hostIsOurs(host string, r *http.Request) bool {
	if host == r.Host {
		return true
	}
	if a.cfg.AppURL != "" {
		if au, err := url.Parse(a.cfg.AppURL); err == nil && au.Host == host {
			return true
		}
	}
	return false
}

// loginLimiter counts failed sign-ins per key ("ip:<addr>" and "user:<name>") in a sliding window. Past the
// limit a key is locked until the window ends, whatever password it sends. The limits are kept in memory:
// a restart clears them, which is acceptable for a service on a private network.
type loginLimiter struct {
	mu  sync.Mutex
	m   map[string]*loginFails
	now func() time.Time
}

type loginFails struct {
	n     int
	first time.Time
	until time.Time
}

const (
	loginWindow  = 15 * time.Minute
	maxFailsUser = 5  // per username: protects one account from guessing
	maxFailsIP   = 20 // per address: protects against one client trying many usernames
)

// loginFailDelay is added to every failed sign-in. Tests shorten it.
var loginFailDelay = time.Second

func newLoginLimiter() *loginLimiter {
	return &loginLimiter{m: map[string]*loginFails{}, now: time.Now}
}

func limitFor(key string) int {
	if strings.HasPrefix(key, "user:") {
		return maxFailsUser
	}
	return maxFailsIP
}

// blocked returns how long until the first locked key opens again (0 = not blocked).
func (l *loginLimiter) blocked(keys ...string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	var wait time.Duration
	for _, k := range keys {
		if f := l.m[k]; f != nil && f.until.After(now) && f.until.Sub(now) > wait {
			wait = f.until.Sub(now)
		}
	}
	return wait
}

func (l *loginLimiter) fail(keys ...string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if len(l.m) > 10000 { // forget stale entries so the map cannot grow without bound
		for k, f := range l.m {
			if now.Sub(f.first) > loginWindow && now.After(f.until) {
				delete(l.m, k)
			}
		}
	}
	for _, k := range keys {
		f := l.m[k]
		if f == nil || now.Sub(f.first) > loginWindow {
			f = &loginFails{first: now}
			l.m[k] = f
		}
		f.n++
		if f.n >= limitFor(k) {
			f.until = now.Add(loginWindow)
		}
	}
}

// reset forgets a key's failures (a successful sign-in clears that username's count, not the address's).
func (l *loginLimiter) reset(key string) {
	l.mu.Lock()
	delete(l.m, key)
	l.mu.Unlock()
}
