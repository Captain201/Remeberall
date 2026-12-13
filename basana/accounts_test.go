package main

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// ---- password hashing ----

func TestPasswordHashing(t *testing.T) {
	h1, err := hashPassword("a long enough password")
	if err != nil {
		t.Fatal(err)
	}
	h2, _ := hashPassword("a long enough password")
	if h1 == h2 {
		t.Fatal("two hashes of the same password must differ (random salt)")
	}
	if !strings.HasPrefix(h1, "pbkdf2-sha256$1000$") || strings.Contains(h1, "a long enough password") {
		t.Fatalf("unexpected stored form: %s", h1)
	}
	if ok, _ := verifyPassword(h1, "a long enough password"); !ok {
		t.Fatal("right password refused")
	}
	if ok, _ := verifyPassword(h1, "a long enough passworD"); ok {
		t.Fatal("wrong password accepted")
	}
	for _, bad := range []string{"", "plain", "pbkdf2-sha256$0$AA$AA", "md5$1$AA$AA", "pbkdf2-sha256$1000$!!$AA", "pbkdf2-sha256$99999999$AA$AA"} {
		if ok, _ := verifyPassword(bad, "x"); ok {
			t.Fatalf("malformed hash %q matched", bad)
		}
	}
	if _, err := hashPassword("short"); err == nil {
		t.Fatal("a short password must be refused")
	}
	if _, err := hashPassword(strings.Repeat("x", maxPasswordLen+1)); err == nil {
		t.Fatal("an over-long password must be refused")
	}
	// Raising the iteration count asks for the stored hash to be upgraded at the next sign-in.
	old := pbkdf2Iterations
	pbkdf2Iterations = 2000
	defer func() { pbkdf2Iterations = old }()
	if ok, rehash := verifyPassword(h1, "a long enough password"); !ok || !rehash {
		t.Fatalf("old hash: ok=%v rehash=%v", ok, rehash)
	}
}

// ---- accounts, sessions, logout, revocation ----

func newAccountsApp(t *testing.T) (*App, http.Handler) {
	t.Helper()
	t.Setenv("AUTH_MODE", "accounts")
	return newTestApp(t, false)
}

func accountLogin(h http.Handler, user, pw string, hdr map[string]string, ck *http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", "/login", strings.NewReader(url.Values{"username": {user}, "password": {pw}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", testOrigin)
	for k, v := range hdr {
		if v == "" {
			req.Header.Del(k)
		} else {
			req.Header.Set(k, v)
		}
	}
	if ck != nil {
		req.AddCookie(ck)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func sessionCookie(t *testing.T, rec *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == cookieName && c.Value != "" {
			return c
		}
	}
	t.Fatalf("no session cookie (status %d: %s)", rec.Code, rec.Body.String())
	return nil
}

func TestAccountsSignInSessionsAndRevocation(t *testing.T) {
	a, h := newAccountsApp(t)

	// Accounts mode before any account exists: sign-in page, nothing else.
	if r := get(h, "/api/me", nil); r.Code != 401 {
		t.Fatalf("no accounts yet: /api/me %d", r.Code)
	}
	if r := get(h, "/", nil); r.Code != 401 || !strings.Contains(r.Body.String(), `name="username"`) {
		t.Fatalf("sign-in page should ask for a username: %d", r.Code)
	}

	if _, _, err := a.createAccount("morgan", "first password ok", false, false); err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.createAccount("Morgan", "another password", false, false); err == nil {
		t.Fatal("usernames are case-insensitive: a second Morgan must be refused")
	}
	if _, _, err := a.createAccount("bad name", "another password", false, false); err == nil {
		t.Fatal("a username with a space must be refused")
	}

	// Unknown user and wrong password get the same answer.
	r1 := accountLogin(h, "nobody", "first password ok", nil, nil)
	r2 := accountLogin(h, "morgan", "wrong password!!", nil, nil)
	if r1.Code != 401 || r2.Code != 401 || !strings.Contains(r1.Body.String(), "Wrong username or password.") || !strings.Contains(r2.Body.String(), "Wrong username or password.") {
		t.Fatalf("failed sign-ins must look identical: %d %d", r1.Code, r2.Code)
	}

	rec := accountLogin(h, "MORGAN", "first password ok", nil, nil) // username is case-insensitive
	if rec.Code != 303 {
		t.Fatalf("sign-in: %d %s", rec.Code, rec.Body.String())
	}
	ck := sessionCookie(t, rec)
	if !ck.HttpOnly || ck.SameSite != http.SameSiteLaxMode || ck.Secure || ck.MaxAge <= 0 || len(ck.Value) != 64 {
		t.Fatalf("cookie flags: %+v", ck)
	}
	me := get(h, "/api/me", ck)
	if me.Code != 200 || !strings.Contains(me.Body.String(), `"admin":true`) || !strings.Contains(me.Body.String(), `"auth_mode":"accounts"`) {
		t.Fatalf("first account should be an Admin: %s", me.Body.String())
	}

	// Only the token's hash is in the database.
	a.db.Do(func(c *Conn) error {
		if r, _ := c.One("SELECT 1 AS x FROM sessions WHERE token=?", ck.Value); r != nil {
			t.Fatal("the raw session token is stored")
		}
		if r, _ := c.One("SELECT 1 AS x FROM sessions WHERE token=?", hashToken(ck.Value)); r == nil {
			t.Fatal("the session hash is missing")
		}
		return nil
	})

	// Signing in again rotates the token: the old one stops working.
	ck2 := sessionCookie(t, accountLogin(h, "morgan", "first password ok", nil, ck))
	if ck2.Value == ck.Value {
		t.Fatal("token not rotated")
	}
	if r := get(h, "/api/me", ck); r.Code != 401 {
		t.Fatalf("old token after re-sign-in: %d", r.Code)
	}

	// A password change signs that person out everywhere.
	if err := a.setPassword("morgan", "second password ok"); err != nil {
		t.Fatal(err)
	}
	if r := get(h, "/api/me", ck2); r.Code != 401 {
		t.Fatalf("session after password change: %d", r.Code)
	}
	if r := accountLogin(h, "morgan", "first password ok", nil, nil); r.Code != 401 {
		t.Fatalf("old password still works: %d", r.Code)
	}
	ck3 := sessionCookie(t, accountLogin(h, "morgan", "second password ok", nil, nil))

	// Logout ends the session.
	req := httptest.NewRequest("POST", "/logout", nil)
	req.Header.Set("X-Requested-With", "basana")
	req.AddCookie(ck3)
	out := httptest.NewRecorder()
	h.ServeHTTP(out, req)
	if out.Code != 200 {
		t.Fatalf("logout: %d", out.Code)
	}
	if r := get(h, "/api/me", ck3); r.Code != 401 {
		t.Fatalf("after logout: %d", r.Code)
	}

	// A disabled account cannot sign in; enabling it again restores access.
	if err := a.setActive("morgan", false); err != nil {
		t.Fatal(err)
	}
	if r := accountLogin(h, "morgan", "second password ok", nil, nil); r.Code != 401 {
		t.Fatalf("disabled account signed in: %d", r.Code)
	}
	a.setActive("morgan", true)
	if r := accountLogin(h, "morgan", "second password ok", nil, nil); r.Code != 303 {
		t.Fatalf("re-enabled account: %d", r.Code)
	}
}

func TestFirstAccountTakesOverLocalUser(t *testing.T) {
	a, h := newTestApp(t, false) // open mode first, as an existing install would be
	if r := get(h, "/api/me", nil); r.Code != 200 || !strings.Contains(r.Body.String(), `"uid":"local"`) {
		t.Fatalf("open mode: %s", r.Body.String())
	}
	if code, r := doCmd(t, h, nil, "project.create", map[string]any{"name": "Made before sign-in"}); code != 200 || !r.Ok {
		t.Fatalf("project.create: %d", code)
	}
	uid, took, err := a.createAccount("morgan", "first password ok", false, false)
	if err != nil || uid != "local" || !took {
		t.Fatalf("first account: uid=%s took=%v err=%v", uid, took, err)
	}
	// Creating the account switched the server to accounts mode: open access is gone.
	if r := get(h, "/api/me", nil); r.Code != 401 {
		t.Fatalf("after the first account, anonymous access must end: %d", r.Code)
	}
	uid2, took2, _ := a.createAccount("sam", "sams password ok", false, true)
	if uid2 != "acct-sam" || took2 {
		t.Fatalf("second account: %s %v", uid2, took2)
	}
	ck := sessionCookie(t, accountLogin(h, "sam", "sams password ok", nil, nil))
	if me := get(h, "/api/me", ck); !strings.Contains(me.Body.String(), `"readonly":true`) || !strings.Contains(me.Body.String(), `"admin":false`) {
		t.Fatalf("viewer account: %s", me.Body.String())
	}
}

// ---- CSRF ----

func TestLoginCSRFChecks(t *testing.T) {
	a, h := newAccountsApp(t)
	a.createAccount("morgan", "first password ok", false, false)
	cases := []struct {
		name string
		hdr  map[string]string
		want int
	}{
		{"no origin or referer", map[string]string{"Origin": ""}, 403},
		{"other site origin", map[string]string{"Origin": "http://evil.example"}, 403},
		{"other site referer", map[string]string{"Origin": "", "Referer": "http://evil.example/form"}, 403},
		{"fetch metadata cross-site", map[string]string{"Sec-Fetch-Site": "cross-site"}, 403},
		{"same-site referer only", map[string]string{"Origin": "", "Referer": testOrigin + "/"}, 303},
		{"same origin", nil, 303},
	}
	for _, c := range cases {
		if r := accountLogin(h, "morgan", "first password ok", c.hdr, nil); r.Code != c.want {
			t.Errorf("%s: got %d, want %d", c.name, r.Code, c.want)
		}
	}
}

func TestAPIWritesNeedSameOriginHeader(t *testing.T) {
	a, h := newAccountsApp(t)
	a.createAccount("morgan", "first password ok", false, false)
	ck := sessionCookie(t, accountLogin(h, "morgan", "first password ok", nil, nil))
	send := func(hdr map[string]string) int {
		req := httptest.NewRequest("POST", "/api/cmd", strings.NewReader(`{"op":"project.create","args":{"name":"x"}}`))
		req.Header.Set("Content-Type", "application/json")
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		req.AddCookie(ck)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	if c := send(nil); c != 403 {
		t.Errorf("no X-Requested-With: %d", c)
	}
	if c := send(map[string]string{"X-Requested-With": "basana", "Origin": "http://evil.example"}); c != 403 {
		t.Errorf("cross-site Origin: %d", c)
	}
	if c := send(map[string]string{"X-Requested-With": "basana", "Sec-Fetch-Site": "cross-site"}); c != 403 {
		t.Errorf("Sec-Fetch-Site cross-site: %d", c)
	}
	if c := send(map[string]string{"X-Requested-With": "basana", "Origin": testOrigin, "Sec-Fetch-Site": "same-origin"}); c != 200 {
		t.Errorf("same-origin write: %d", c)
	}
}

// ---- rate limiting ----

func TestLoginRateLimitPerUsernameAndAddress(t *testing.T) {
	a, h := newAccountsApp(t)
	a.createAccount("morgan", "first password ok", false, false)
	for i := 0; i < maxFailsUser; i++ {
		accountLogin(h, "morgan", "wrong password!!", nil, nil)
	}
	r := accountLogin(h, "morgan", "first password ok", nil, nil)
	if r.Code != http.StatusTooManyRequests || !strings.Contains(r.Body.String(), "Too many sign-in attempts") {
		t.Fatalf("locked username accepted the right password: %d", r.Code)
	}
	// An unknown username locks the same way, so locking reveals nothing about which names exist.
	for i := 0; i < maxFailsUser; i++ {
		accountLogin(h, "ghost", "wrong password!!", nil, nil)
	}
	if r := accountLogin(h, "ghost", "anything at all", nil, nil); r.Code != http.StatusTooManyRequests {
		t.Fatalf("unknown username not locked: %d", r.Code)
	}
}

func TestLoginLimiterWindowAndAddressLimit(t *testing.T) {
	l := newLoginLimiter()
	now := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
	l.now = func() time.Time { return now }
	for i := 0; i < maxFailsIP-1; i++ {
		l.fail("ip:10.0.0.9")
	}
	if l.blocked("ip:10.0.0.9") != 0 {
		t.Fatal("blocked before the limit")
	}
	l.fail("ip:10.0.0.9")
	if l.blocked("ip:10.0.0.9") == 0 {
		t.Fatal("not blocked at the address limit")
	}
	if l.blocked("ip:10.0.0.10") != 0 {
		t.Fatal("another address is blocked")
	}
	now = now.Add(loginWindow + time.Second)
	if l.blocked("ip:10.0.0.9") != 0 {
		t.Fatal("still blocked after the window")
	}
	l.fail("user:morgan")
	l.reset("user:morgan")
	if f := l.m["user:morgan"]; f != nil {
		t.Fatal("reset did not clear the username")
	}
}

func TestClientIPFromTrustedProxyOnly(t *testing.T) {
	a := &App{}
	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "172.17.0.1:5555"
	req.Header.Set("X-Forwarded-For", "1.2.3.4, 192.168.1.20")
	if ip := a.clientIP(req); ip != "172.17.0.1" {
		t.Fatalf("untrusted proxy header used: %s", ip)
	}
	a.cfg.TrustProxy = true
	if ip := a.clientIP(req); ip != "192.168.1.20" {
		t.Fatalf("trusted proxy: %s", ip)
	}
}

// ---- headers and configuration ----

func TestSecurityHeadersAndHSTS(t *testing.T) {
	_, h := newAccountsApp(t)
	plain := get(h, "/", nil)
	if csp := plain.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "frame-ancestors 'none'") || !strings.Contains(csp, "form-action 'self'") {
		t.Fatalf("CSP: %s", csp)
	}
	if plain.Header().Get("Strict-Transport-Security") != "" {
		t.Fatal("HSTS over plain http")
	}
	req := httptest.NewRequest("GET", "/", nil)
	req.TLS = &tls.ConnectionState{}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if !strings.Contains(rec.Header().Get("Strict-Transport-Security"), "max-age=") {
		t.Fatal("no HSTS over https")
	}
}

func TestAuthModeConfig(t *testing.T) {
	t.Setenv("SSO_SECRET", "")
	t.Setenv("BASANA_PASSWORD", "")
	t.Setenv("APP_URL", "https://basana.lan")
	if _, err := loadConfig(); err == nil {
		t.Fatal("https with no sign-in must be refused")
	}
	t.Setenv("AUTH_MODE", "accounts")
	if _, err := loadConfig(); err != nil {
		t.Fatalf("AUTH_MODE=accounts over https: %v", err)
	}
	t.Setenv("AUTH_MODE", "everyone")
	if _, err := loadConfig(); err == nil {
		t.Fatal("an unknown AUTH_MODE must be refused")
	}
	t.Setenv("AUTH_MODE", "")
	t.Setenv("APP_URL", "")
	t.Setenv("SESSION_HOURS", "720")
	c, err := loadConfig()
	if err != nil || c.SessionTTL != 720*time.Hour {
		t.Fatalf("SESSION_HOURS: %v %v", c.SessionTTL, err)
	}
}
