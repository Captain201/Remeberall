package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBackupCommandCopy(t *testing.T) {
	a, h := newTestApp(t, false)
	if code, r := doCmd(t, h, nil, "project.create", map[string]any{"name": "Backed up"}); code != 200 || !r.Ok {
		t.Fatalf("project.create: %d", code)
	}
	dir := t.TempDir()
	dest := filepath.Join(dir, "nightly.db")

	out, err := backupTo(a.db, dest, false)
	if err != nil || out != dest {
		t.Fatalf("backup: %v (%s)", err, out)
	}
	// The copy is a complete database with the data in it.
	cp, err := OpenDB(dest)
	if err != nil {
		t.Fatal(err)
	}
	var n int64
	cp.Do(func(c *Conn) error {
		r, _ := c.One("SELECT COUNT(*) AS n FROM projects WHERE name='Backed up'")
		n = r.Int("n")
		return nil
	})
	cp.Close()
	if n != 1 {
		t.Fatalf("project missing from the backup (%d)", n)
	}

	if _, err := backupTo(a.db, dest, false); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("an existing file must not be replaced without -overwrite: %v", err)
	}
	if _, err := backupTo(a.db, dest, true); err != nil {
		t.Fatalf("-overwrite: %v", err)
	}
	out, err = backupTo(a.db, dir, false) // a folder: a dated file inside it
	if err != nil || filepath.Dir(out) != dir || !strings.HasPrefix(filepath.Base(out), "basana-") {
		t.Fatalf("folder target: %v %s", err, out)
	}
	left, _ := filepath.Glob(filepath.Join(dir, "*.tmp-*"))
	if len(left) != 0 {
		t.Fatalf("temporary files left behind: %v", left)
	}
	if _, err := backupTo(a.db, filepath.Join(dir, "missing", "x.db"), false); err == nil {
		t.Fatal("a backup into a missing folder must fail")
	}
	if _, err := os.Stat(filepath.Join(dir, "missing")); err == nil {
		t.Fatal("a failed backup created a folder")
	}
}

func TestClosedDatabaseRefusesLateWork(t *testing.T) {
	db, err := OpenDB(filepath.Join(t.TempDir(), "x.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	db.Close() // twice is harmless
	if err := db.Do(func(c *Conn) error { t.Fatal("ran on a closed database"); return nil }); err != errClosed {
		t.Fatalf("Do after Close: %v", err)
	}
	if err := db.Tx(func(c *Conn) error { t.Fatal("ran on a closed database"); return nil }); err != errClosed {
		t.Fatalf("Tx after Close: %v", err)
	}
}
