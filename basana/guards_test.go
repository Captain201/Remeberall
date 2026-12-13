package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Native dialogs and popups are forbidden (docs/standards/APP-BASELINE.md): every prompt is an in-app modal.
func TestNoNativeDialogs(t *testing.T) {
	re := regexp.MustCompile(`(^|[^.\w])(alert|confirm|prompt)\s*\(|window\.(alert|confirm|prompt|open)\s*\(`)
	filepath.WalkDir("web", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !(strings.HasSuffix(p, ".js") || strings.HasSuffix(p, ".html")) {
			return nil
		}
		b, _ := os.ReadFile(p)
		for i, line := range strings.Split(string(b), "\n") {
			if re.MatchString(line) {
				t.Errorf("%s:%d uses a native dialog: %s", p, i+1, strings.TrimSpace(line))
			}
		}
		return nil
	})
}

// The frontend must not pull anything from a third party at runtime.
func TestNoExternalAssets(t *testing.T) {
	re := regexp.MustCompile(`(src|href)=["']https?://|@import\s+url\(["']?https?:|from\s+["']https?://`)
	filepath.WalkDir("web", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		b, _ := os.ReadFile(p)
		if re.Match(b) {
			t.Errorf("%s references an external asset", p)
		}
		return nil
	})
}

// The Go module must stay stdlib plus nothing.
func TestNoThirdPartyModules(t *testing.T) {
	b, _ := os.ReadFile("go.mod")
	if strings.Contains(string(b), "require") {
		t.Fatal("go.mod must not require third-party modules")
	}
}
