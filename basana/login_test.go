package main

import (
	"net/http"
	"time"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// Fast settings for every test in the package: real PBKDF2 cost and the one-second failure delay would make
// the suite slow without testing anything extra.
func init() {
	pbkdf2Iterations = 1000
	loginFailDelay = 5 * time.Millisecond
}

const testOrigin = "http://example.com" // httptest requests use Host example.com

func newPasswordApp(t *testing.T) (*App, http.Handler) {
	t.Helper()
	t.Setenv("BASANA_PASSWORD", "correct horse battery")
	return newTestApp(t, false)
}

func passwordLogin(h http.Handler, pw, origin string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", "/login", strings.NewReader(url.Values{"password": {pw}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func get(h http.Handler, path string, ck *http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest("GET", path, nil)
	if ck != nil {
		req.AddCookie(ck)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestPasswordLoginFlow(t *testing.T) {
	_, h := newPasswordApp(t)

	// Signed out: the page shows the password form, the API refuses, nothing of the app shell is served.
	if rec := get(h, "/", nil); rec.Code != 401 || !strings.Contains(rec.Body.String(), `action="/login"`) || strings.Contains(rec.Body.String(), "shell") {
		t.Fatalf("signed-out page: %d %s", rec.Code, rec.Body.String())
	}
	if rec := get(h, "/api/me", nil); rec.Code != 401 {
		t.Fatalf("signed-out /api/me: %d", rec.Code)
	}
	if rec := get(h, "/login", nil); rec.Code != 303 {
		t.Fatalf("GET /login should redirect, got %d", rec.Code)
	}

	// Wrong password: refused, no cookie.
	if rec := passwordLogin(h, "nope nope", testOrigin); rec.Code != 401 || len(rec.Result().Cookies()) != 0 {
		t.Fatalf("wrong password: %d", rec.Code)
	}
	// A form posted from another site is refused even with the right password.
	if rec := passwordLogin(h, "correct horse battery", "http://evil.example"); rec.Code != 403 {
		t.Fatalf("cross-site login: %d", rec.Code)
	}

	// Right password: session cookie, then the app and API work as the Local admin.
	rec := passwordLogin(h, "correct horse battery", testOrigin)
	if rec.Code != 303 {
		t.Fatalf("login: %d %s", rec.Code, rec.Body.String())
	}
	var ck *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == cookieName {
			ck = c
		}
	}
	if ck == nil || !ck.HttpOnly {
		t.Fatal("no HttpOnly session cookie")
	}
	if r := get(h, "/", ck); r.Code != 200 {
		t.Fatalf("signed-in page: %d", r.Code)
	}
	me := get(h, "/api/me", ck)
	if me.Code != 200 || !strings.Contains(me.Body.String(), `"uid":"local"`) || !strings.Contains(me.Body.String(), `"password_login":true`) || !strings.Contains(me.Body.String(), `"admin":true`) {
		t.Fatalf("/api/me: %d %s", me.Code, me.Body.String())
	}
	if code, r := doCmd(t, h, ck, "project.create", map[string]any{"name": "Home"}); code != 200 || !r.Ok {
		t.Fatalf("command after login: %d %+v", code, r)
	}

	// Sign out: needs the app header, ends the session.
	req := httptest.NewRequest("POST", "/logout", nil)
	req.AddCookie(ck)
	out := httptest.NewRecorder()
	h.ServeHTTP(out, req)
	if out.Code != 403 {
		t.Fatalf("logout without X-Requested-With should be refused, got %d", out.Code)
	}
	req = httptest.NewRequest("POST", "/logout", nil)
	req.Header.Set("X-Requested-With", "basana")
	req.AddCookie(ck)
	out = httptest.NewRecorder()
	h.ServeHTTP(out, req)
	if out.Code != 200 {
		t.Fatalf("logout: %d", out.Code)
	}
	if r := get(h, "/api/me", ck); r.Code != 401 {
		t.Fatalf("after logout /api/me: %d", r.Code)
	}
}

func TestOpenModeWithoutPasswordStillOpen(t *testing.T) {
	_, h := newTestApp(t, false)
	if r := get(h, "/api/me", nil); r.Code != 200 || !strings.Contains(r.Body.String(), `"password_login":false`) {
		t.Fatalf("open mode /api/me: %d %s", r.Code, r.Body.String())
	}
	if r := passwordLogin(h, "anything", testOrigin); r.Code != 303 {
		t.Fatalf("POST /login in open mode should just redirect, got %d", r.Code)
	}
}

func TestPasswordTooShortRefused(t *testing.T) {
	t.Setenv("SSO_SECRET", "")
	t.Setenv("BASANA_PASSWORD", "short")
	if _, err := loadConfig(); err == nil {
		t.Fatal("a 5-character BASANA_PASSWORD should be refused")
	}
}
