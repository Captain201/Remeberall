package main

// Restore from a backup (Admin > Backups). It copies the backup's data into the live database inside one
// transaction, so it works while the server runs, is all-or-nothing, and never swaps files underneath the
// open connection. Browsers are told to start again from scratch (see min_rev in sync.go).

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var backupName = regexp.MustCompile(`^basana-[0-9-]+\.db$`)

// Kept as they are now rather than taken from the backup: who is signed in, who is an Admin (so the person
// restoring can't lock themselves out) and each person's Google connection.
var restoreKeep = map[string]bool{"sessions": true, "admins": true, "google_accounts": true}

func qi(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }

func colNames(c *Conn, schema, table string) ([]string, error) {
	rows, err := c.Query("PRAGMA " + schema + ".table_info(" + qi(table) + ")")
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.Str("name"))
	}
	return out, nil
}

// restoreBackup replaces the live data with the named backup. It returns the name of the safety backup it made first.
func (a *App) restoreBackup(name, by string) (string, error) {
	if !backupName.MatchString(name) {
		return "", errors.New("That isn't a Remeberall backup")
	}
	src := filepath.Join(a.backupDir(), name)
	if _, err := os.Stat(src); err != nil {
		return "", errors.New("That backup no longer exists")
	}
	// Work on a private copy: check it, bring an older schema up to date, and keep the original untouched.
	tmp := filepath.Join(a.backupDir(), ".restore-tmp.db")
	for _, s := range []string{"", "-wal", "-shm"} {
		os.Remove(tmp + s)
	}
	defer func() {
		for _, s := range []string{"", "-wal", "-shm"} {
			os.Remove(tmp + s)
		}
	}()
	if err := copyFile(src, tmp); err != nil {
		return "", fmt.Errorf("Couldn't read the backup: %v", err)
	}
	tc, err := openConn(tmp)
	if err != nil {
		return "", errors.New("That backup can't be opened")
	}
	tdb := &DB{c: tc}
	if r, err := tc.One("PRAGMA integrity_check"); err != nil || r.Str("integrity_check") != "ok" {
		tdb.Close()
		return "", errors.New("That backup is damaged (it failed its integrity check), so nothing was changed")
	}
	if err := migrate(tdb); err != nil {
		tdb.Close()
		return "", errors.New("That backup is from a newer version of Remeberall than this one, so nothing was changed")
	}
	if r, _ := tc.One("SELECT COUNT(*) AS n FROM sqlite_master WHERE type='table' AND name IN ('tasks','users','projects')"); r.Int("n") != 3 {
		tdb.Close()
		return "", errors.New("That file doesn't look like a Remeberall backup")
	}
	tdb.Close()

	safety, err := a.backupNow() // a normal backup of the current data, so a restore can itself be undone
	if err != nil {
		return "", fmt.Errorf("Couldn't make the safety backup, so nothing was changed (%v)", err)
	}

	err = a.db.Do(func(c *Conn) (rerr error) {
		oldMax := maxRev(c)
		if err := c.Script("ATTACH DATABASE '" + strings.ReplaceAll(tmp, "'", "''") + "' AS bk"); err != nil {
			return err
		}
		defer c.Script("DETACH DATABASE bk")
		if err := c.Script("BEGIN IMMEDIATE"); err != nil {
			return err
		}
		done := false
		defer func() {
			if !done {
				c.Script("ROLLBACK")
			}
		}()
		tabs, err := c.Query("SELECT name FROM main.sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%'")
		if err != nil {
			return err
		}
		if err := c.Script("CREATE TEMP TABLE keep_users AS SELECT * FROM main.users"); err != nil {
			return err
		}
		for _, t := range tabs {
			n := t.Str("name")
			if restoreKeep[n] {
				continue
			}
			mc, err := colNames(c, "main", n)
			if err != nil {
				return err
			}
			bc, err := colNames(c, "bk", n)
			if err != nil {
				return err
			}
			have := map[string]bool{}
			for _, x := range bc {
				have[x] = true
			}
			var cols []string
			for _, x := range mc {
				if have[x] {
					cols = append(cols, qi(x))
				}
			}
			if len(cols) == 0 {
				continue // a table the backup doesn't have: it is simply emptied
			}
			if err := c.Script("DELETE FROM main." + qi(n)); err != nil {
				return err
			}
			if err := c.Script("INSERT INTO main." + qi(n) + "(" + strings.Join(cols, ",") + ") SELECT " + strings.Join(cols, ",") + " FROM bk." + qi(n)); err != nil {
				return err
			}
		}
		// people who signed in after the backup was taken keep their account (their sessions are kept too)
		if err := c.Script("INSERT OR IGNORE INTO main.users SELECT * FROM keep_users; DROP TABLE keep_users"); err != nil {
			return err
		}
		c.Exec("DELETE FROM ct_outbox") // never replay notifications that may already have been sent
		// Every browser must start again: revision numbers went backwards.
		minRev := oldMax + 1
		if r, _ := c.One("SELECT value FROM kv WHERE key='min_rev'"); r != nil {
			if v, _ := strconv.ParseInt(r.Str("value"), 10, 64); v > minRev {
				minRev = v
			}
		}
		c.Exec("INSERT OR REPLACE INTO kv(key,value) VALUES('min_rev',?)", strconv.FormatInt(minRev, 10))
		c.Exec("INSERT INTO changes(entity,key,scope,at) VALUES('restore','1','',?)", time.Now().Unix())
		c.Exec("INSERT INTO audit(at,actor,op,cat,label,detail,priv) VALUES(?,?,?,?,?,?,0)", nowUTC(), by, "backup.restore", "People and admin", "", name)
		c.Exec("INSERT INTO admin_log(at,actor,action,detail) VALUES(?,?,?,?)", nowUTC(), by, "backup.restore", name+" (safety backup "+safety+")")
		if err := c.Script("COMMIT"); err != nil {
			return err
		}
		done = true
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("The restore failed and nothing was changed: %v", err)
	}
	a.hub.wake() // connected browsers are told to reload everything
	return safety, nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// handleRestore: POST /api/admin/restore {"name": "basana-YYYYMMDD-HHMMSS.db"}
func (a *App) handleRestore(w http.ResponseWriter, r *http.Request, u *User) {
	extendDeadlines(w, longTransfer)
	var in struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&in); err != nil {
		jsonErr(w, 400, "bad_request", "Choose a backup to restore")
		return
	}
	safety, err := a.restoreBackup(in.Name, u.ID)
	if err != nil {
		jsonErr(w, 422, "restore_failed", err.Error())
		return
	}
	jsonOK(w, map[string]any{"ok": true, "restored": in.Name, "safety_backup": safety})
}
