package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// `basana backup [-overwrite] PATH` writes a consistent copy of the database for a nightly job.
//
// It uses SQLite's VACUUM INTO, which reads one snapshot of the database (safe while the server is running and
// writing: WAL readers never block writers) and writes a compact, self-contained file. The copy goes to a
// temporary name, is checked with PRAGMA quick_check, and is then renamed into place, so PATH is either the old
// file or a complete new one, never half-written. PATH may be a folder: the file is then named
// basana-YYYYMMDD-HHMMSS.db inside it.
//
// Attachments are ordinary files under DATA_DIR/attachments; back that folder up alongside (README).

func init() {
	commands["backup"] = cliCommand{usage: "backup [-overwrite] PATH   consistent copy of the database (file or folder)", run: runBackupCommand}
}

func runBackupCommand(args []string) int {
	fs := flag.NewFlagSet("basana backup", flag.ContinueOnError)
	overwrite := fs.Bool("overwrite", false, "replace PATH if it already exists")
	if err := parseFlags(fs, args); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: basana backup [-overwrite] PATH")
		return 2
	}
	// A backup never changes the database (not even its schema), so it runs as whoever started it: a root cron
	// job can write to a root-only backup folder. Any SQLite side files it had to create go back to the owner.
	a, closeDB, err := openAppForCLI(false, false)
	if err != nil {
		fmt.Fprintln(os.Stderr, "basana:", err)
		return 1
	}
	defer func() { closeDB(); giveSideFilesToOwner(a.cfg.DBPath) }()
	start := time.Now()
	out, err := backupTo(a.db, fs.Arg(0), *overwrite)
	if err != nil {
		fmt.Fprintln(os.Stderr, "basana: backup failed:", err)
		return 1
	}
	size := int64(0)
	if st, err := os.Stat(out); err == nil {
		size = st.Size()
	}
	fmt.Printf("Backed up %s to %s (%d KB, %s).\n", a.cfg.DBPath, out, size/1024, time.Since(start).Round(time.Millisecond))
	return 0
}

// backupTo copies the database to dest (a file, or a folder to put a dated file in) and returns the file written.
func backupTo(db *DB, dest string, overwrite bool) (string, error) {
	if st, err := os.Stat(dest); err == nil && st.IsDir() {
		dest = filepath.Join(dest, "basana-"+time.Now().Format("20060102-150405")+".db")
	} else if err == nil && !overwrite {
		return "", fmt.Errorf("%s already exists (add -overwrite to replace it)", dest)
	}
	tmp := dest + ".tmp-" + randHex(4)
	q := func(p string) string { return "'" + strings.ReplaceAll(p, "'", "''") + "'" }
	err := db.Do(func(c *Conn) error {
		if err := c.Script("VACUUM INTO " + q(tmp)); err != nil {
			return err
		}
		// Check the copy through the same connection (ATTACH reads it without changing its journal mode).
		if err := c.Script("ATTACH DATABASE " + q(tmp) + " AS bkcheck"); err != nil {
			return err
		}
		defer c.Script("DETACH DATABASE bkcheck")
		r, err := c.One("PRAGMA bkcheck.quick_check")
		if err != nil {
			return err
		}
		if v := r.Str("quick_check"); v != "ok" {
			return fmt.Errorf("the copy failed its integrity check: %s", v)
		}
		return nil
	})
	if err != nil {
		os.Remove(tmp)
		return "", err
	}
	if err := os.Rename(tmp, dest); err != nil {
		os.Remove(tmp)
		return "", err
	}
	return dest, nil
}
