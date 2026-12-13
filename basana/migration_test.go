package main

import (
	"io/fs"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

// TestMigrationOnExistingDatabase upgrades a copy of a database made by the previous release (schema 1, the
// v0.18.0 schema: shipped migrations are never edited, so migrations[:1] is exactly that schema) and checks that
// nothing existing is lost and the new tables appear.
func TestMigrationOnExistingDatabase(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("SSO_SECRET", "")
	t.Setenv("BASANA_PASSWORD", "")
	t.Setenv("AUTH_MODE", "")
	t.Setenv("DATA_DIR", dir)
	cfg, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}

	// 1. An "old" database: schema 1 only, used in open mode through the real commands.
	oldPath := filepath.Join(dir, "old.db")
	full := migrations
	migrations = full[:1]
	db, err := OpenDB(oldPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := migrate(db); err != nil {
		migrations = full
		t.Fatal(err)
	}
	migrations = full
	a := newApp(cfg, db)
	a.static = newStatic(fs.FS(fstest.MapFS{"index.html": {Data: []byte("<html>shell</html>")}}))
	h := a.routes()
	if r := get(h, "/api/me", nil); r.Code != 200 || !strings.Contains(r.Body.String(), `"uid":"local"`) {
		t.Fatalf("old database in open mode: %d %s", r.Code, r.Body.String())
	}
	if code, r := doCmd(t, h, nil, "project.create", map[string]any{"name": "Kept across the upgrade"}); code != 200 || !r.Ok {
		t.Fatalf("project.create on the old schema: %d %+v", code, r)
	}
	// A session row in the old format (plain token), as Captain's Tools sign-in used to write.
	db.Do(func(c *Conn) error {
		_, _, err := c.Exec("INSERT INTO sessions(token,user_id,access,iat,expires) VALUES('plain-old-token','local','editor',0,?)", time.Now().Add(time.Hour).Unix())
		return err
	})
	var before int64
	db.Do(func(c *Conn) error {
		r, _ := c.One("SELECT COUNT(*) AS n FROM projects")
		before = r.Int("n")
		return nil
	})
	db.Close()

	// 2. Upgrade a copy, the way a deployment would after replacing the binary.
	copyPath := filepath.Join(dir, "basana.db")
	if err := copyFile(oldPath, copyPath); err != nil {
		t.Fatal(err)
	}
	db2, err := OpenDB(copyPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()
	if err := migrate(db2); err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	if err := migrate(db2); err != nil { // running again is a no-op
		t.Fatalf("second migrate: %v", err)
	}
	db2.Do(func(c *Conn) error {
		v, _ := c.One("PRAGMA user_version")
		if int(v.Int("user_version")) != len(migrations) {
			t.Fatalf("schema version %d, want %d", v.Int("user_version"), len(migrations))
		}
		p, _ := c.One("SELECT COUNT(*) AS n FROM projects")
		named, _ := c.One("SELECT owner_id FROM projects WHERE name='Kept across the upgrade'")
		if p.Int("n") != before || named == nil || named.Str("owner_id") != "local" {
			t.Fatalf("projects changed by the upgrade: %d before, %d after, %v", before, p.Int("n"), named)
		}
		if r, _ := c.One("SELECT COUNT(*) AS n FROM accounts"); r == nil || r.Int("n") != 0 {
			t.Fatal("accounts table missing or not empty after the upgrade")
		}
		if ic, _ := c.One("PRAGMA integrity_check"); ic.Str("integrity_check") != "ok" {
			t.Fatalf("integrity: %v", ic)
		}
		return nil
	})

	// 3. The upgraded database works: still open until an account exists, the old plain-token session no longer
	// signs anyone in, and the first account inherits the Local user's project.
	a2 := newApp(cfg, db2)
	a2.static = a.static
	h2 := a2.routes()
	if r := get(h2, "/api/me", nil); r.Code != 200 {
		t.Fatalf("upgraded database without accounts should behave as before (open): %d", r.Code)
	}
	if _, took, err := a2.createAccount("morgan", "first password ok", false, false); err != nil || !took {
		t.Fatalf("first account on the upgraded database: took=%v err=%v", took, err)
	}
	if r := get(h2, "/api/me", &http.Cookie{Name: cookieName, Value: "plain-old-token"}); r.Code != 401 {
		t.Fatalf("a pre-upgrade session must not sign in: %d", r.Code)
	}
	ck := sessionCookie(t, accountLogin(h2, "morgan", "first password ok", nil, nil))
	if r := get(h2, "/api/bootstrap", ck); r.Code != 200 || !strings.Contains(r.Body.String(), "Kept across the upgrade") {
		t.Fatalf("the first account should see the Local user's project: %d", r.Code)
	}
}
