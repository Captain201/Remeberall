package main

import (
	"flag"
	"path/filepath"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestConfigFailsFast(t *testing.T) {
	cases := map[string]map[string]string{
		"short secret":  {"SSO_SECRET": "short"},
		"bad port":      {"PORT": "abc"},
		"bad tz":        {"TZ": "Mars/Base"},
		"bad audience":  {"SSO_AUDIENCE": "Bad_Name"},
		"open on https": {"APP_URL": "https://basana.example.com.au"},
		"bad hours":     {"SSO_SESSION_HOURS": "-3"},
		"half tls":      {"TLS_CERT": "/etc/ssl/basana.crt"},
		"bad listen":    {"LISTEN_ADDR": "8880"},
		"open on tls":   {"TLS_CERT": "/c", "TLS_KEY": "/k"},
	}
	for name, env := range cases {
		t.Run(name, func(t *testing.T) {
			t.Setenv("SSO_SECRET", "")
			for k, v := range env {
				t.Setenv(k, v)
			}
			if _, err := loadConfig(); err == nil {
				t.Fatalf("expected an error")
			}
		})
	}
}

func TestConfigDefaults(t *testing.T) {
	t.Setenv("SSO_SECRET", "")
	c, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if c.Port != "8880" || c.SSOAudience != "basana" || c.BackupKeep != 14 || c.MaxUploadMB != 25 {
		t.Fatalf("unexpected defaults: %+v", c)
	}
	if c.ListenAddr != ":8880" || c.DBPath != filepath.Join(c.DataDir, "basana.db") || c.TLSEnabled() {
		t.Fatalf("unexpected listen/db/tls defaults: %q %q %v", c.ListenAddr, c.DBPath, c.TLSEnabled())
	}
}

func TestFlagsOverrideEnvironment(t *testing.T) {
	t.Setenv("SSO_SECRET", "")
	t.Setenv("LISTEN_ADDR", ":1111")
	t.Setenv("DB_PATH", "")
	if err := parseFlags(flag.NewFlagSet("t", flag.ContinueOnError), []string{"-listen", "127.0.0.1:2222", "-db", "/tmp/x.db"}); err != nil {
		t.Fatal(err)
	}
	c, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if c.ListenAddr != "127.0.0.1:2222" || c.DBPath != "/tmp/x.db" {
		t.Fatalf("flags not applied: %q %q", c.ListenAddr, c.DBPath)
	}
}

func TestHealthIsMinimalAndStaticFallback(t *testing.T) {
	_, h := newTestApp(t, true)
	_ = fstest.MapFS{}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/health", nil))
	if rec.Body.String() != `{"ok":true}` {
		t.Fatalf("health body: %q", rec.Body.String())
	}
	for _, p := range []string{"/", "/p/12", "/my-tasks"} {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", p, nil))
		if rec.Code != 401 || strings.Contains(rec.Body.String(), "shell") {
			t.Fatalf("%s without a session must be the sign-in page (401), got %d", p, rec.Code)
		}
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("security headers missing")
	}
}
