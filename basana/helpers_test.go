package main

import (
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

const testSecret = "test-secret-0123456789abcdef-test-secret"

// newTestApp builds the real app on a temp database. sso=false gives open mode.
func newTestApp(t *testing.T, sso bool) (*App, http.Handler) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("SSO_SECRET", "")
	t.Setenv("DATA_DIR", dir)
	if sso {
		t.Setenv("SSO_SECRET", testSecret)
	}
	cfg, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	db, err := OpenDB(filepath.Join(dir, "basana.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if err := migrate(db); err != nil {
		t.Fatal(err)
	}
	a := newApp(cfg, db)
	a.static = newStatic(fs.FS(fstest.MapFS{"index.html": {Data: []byte("<html>shell</html>")}}))
	return a, a.routes()
}

func loginToken(sub, access string, exp time.Time) string {
	return makeToken(testSecret, map[string]any{"v": 1, "typ": "login", "aud": "basana", "sub": sub, "name": "User " + sub,
		"role": "Manager", "access": access, "email": "u" + sub + "@example.com", "exp": exp.Unix(), "jti": randHex(8)})
}

// signIn performs POST /sso and returns the session cookie.
func signIn(t *testing.T, h http.Handler, tok string) *http.Cookie {
	t.Helper()
	req := httptest.NewRequest("POST", "/sso", strings.NewReader(`{"t":"`+tok+`"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 303 {
		t.Fatalf("sign-in status %d: %s", rec.Code, rec.Body.String())
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == cookieName {
			return c
		}
	}
	t.Fatal("no session cookie")
	return nil
}

type cmdResp struct {
	Ok     bool            `json:"ok"`
	Code   string          `json:"code"`
	Result json.RawMessage `json:"result"`
}

func doCmd(t *testing.T, h http.Handler, ck *http.Cookie, op string, args map[string]any) (int, cmdResp) {
	t.Helper()
	b, _ := json.Marshal(map[string]any{"op": op, "args": args})
	req := httptest.NewRequest("POST", "/api/cmd", strings.NewReader(string(b)))
	req.Header.Set("X-Requested-With", "basana")
	req.Header.Set("Content-Type", "application/json")
	if ck != nil {
		req.AddCookie(ck)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var r cmdResp
	body, _ := io.ReadAll(rec.Body)
	json.Unmarshal(body, &r)
	if r.Code == "" {
		var e struct {
			Error struct{ Code string } `json:"error"`
		}
		json.Unmarshal(body, &e)
		r.Code = e.Error.Code
	}
	return rec.Code, r
}

func jsonUnmarshal(b []byte, v any) error { return json.Unmarshal(b, v) }
