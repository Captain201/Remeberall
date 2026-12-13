package main

import (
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
