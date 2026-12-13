package main

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"strings"
	"testing"
)

// newRealStaticApp is the accounts-mode app serving the real embedded web/ folder.
func newRealStaticApp(t *testing.T) (*App, http.Handler) {
	t.Helper()
	a, _ := newAccountsApp(t)
	web, err := fs.Sub(assets, "web")
	if err != nil {
		t.Fatal(err)
	}
	a.static = newStatic(web)
	return a, a.routes()
}

func TestPWAFilesArePublicAndCorrect(t *testing.T) {
	_, h := newRealStaticApp(t)

	// Installation needs these without a session.
	for _, p := range []string{"/manifest.webmanifest", "/sw.js", "/offline.html", "/img/icon-192.png", "/img/icon-512.png", "/img/icon-maskable-512.png"} {
		if r := get(h, p, nil); r.Code != 200 {
			t.Errorf("%s without a session: %d", p, r.Code)
		}
	}
	// The app itself is not public.
	for _, p := range []string{"/", "/js/main.js", "/css/app.css"} {
		if r := get(h, p, nil); r.Code != 401 {
			t.Errorf("%s without a session should be refused, got %d", p, r.Code)
		}
	}

	m := get(h, "/manifest.webmanifest", nil)
	if ct := m.Header().Get("Content-Type"); ct != "application/manifest+json" {
		t.Fatalf("manifest content type: %q", ct)
	}
	var man struct {
		Name            string `json:"name"`
		ShortName       string `json:"short_name"`
		StartURL        string `json:"start_url"`
		Scope           string `json:"scope"`
		Display         string `json:"display"`
		ThemeColor      string `json:"theme_color"`
		BackgroundColor string `json:"background_color"`
		Icons           []struct{ Sizes, Purpose string }
	}
	if err := json.Unmarshal(m.Body.Bytes(), &man); err != nil {
		t.Fatal(err)
	}
	if man.Name == "" || man.ShortName == "" || man.StartURL != "/" || man.Scope != "/" || man.Display != "standalone" || man.ThemeColor == "" || man.BackgroundColor == "" {
		t.Fatalf("manifest fields: %+v", man)
	}
	have := map[string]bool{}
	for _, i := range man.Icons {
		have[i.Sizes+"/"+i.Purpose] = true
	}
	if !have["192x192/"] || !have["512x512/"] || !have["512x512/maskable"] {
		t.Fatalf("manifest icons: %+v", man.Icons)
	}

	sw := get(h, "/sw.js", nil)
	body := sw.Body.String()
	if sw.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("sw.js Cache-Control: %q", sw.Header().Get("Cache-Control"))
	}
	if strings.Contains(body, "__BASANA_") || !strings.Contains(body, "const VERSION = '"+Version+"-") {
		t.Fatalf("sw.js placeholders not filled in")
	}
	for _, want := range []string{`"/"`, `"/js/main.js"`, `"/css/app.css"`, `"/offline.html"`, `"/img/icon-192.png"`} {
		if !strings.Contains(body, want) {
			t.Errorf("sw.js shell list misses %s", want)
		}
	}
	if strings.Contains(body, `"/test.html"`) || strings.Contains(body, `"/api`) {
		t.Fatal("sw.js precaches something it must not")
	}
}
