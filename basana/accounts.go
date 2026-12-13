package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"
)

// Sign-in modes, strongest first:
//
//	sso       SSO_SECRET set: Captain's Tools signs people in (auth.go)
//	accounts  AUTH_MODE=accounts, or at least one local account exists: username + password per person
//	password  BASANA_PASSWORD set: one shared password, everyone is the Local user (login.go)
//	open      none of the above: no sign-in, everyone is the Local user (only allowed over plain http)
const (
	authSSO      = "sso"
	authAccounts = "accounts"
	authShared   = "password"
	authOpen     = "open"
)

func (a *App) authMode() string {
	switch {
	case a.cfg.SSOSecret != "":
		return authSSO
	case a.cfg.AuthMode == authAccounts || a.accountsExist():
		return authAccounts
	case a.cfg.Password != "":
		return authShared
	}
	return authOpen
}

// ownLogin: BAsana shows its own sign-in page (and a Sign out item).
func (a *App) ownLogin() bool { m := a.authMode(); return m == authAccounts || m == authShared }

// accountsExist notices the first account (created with `basana user add`, possibly while the server is running).
// Once true it stays true. While false the database is asked at most every 5 seconds.
func (a *App) accountsExist() bool {
	if a.haveAccounts.Load() {
		return true
	}
	now := time.Now().UnixNano()
	if last := a.accountsChecked.Load(); last != 0 && now-last < int64(5*time.Second) {
		return false
	}
	a.accountsChecked.Store(now)
	found := false
	a.db.Do(func(c *Conn) error {
		r, _ := c.One("SELECT 1 AS x FROM accounts LIMIT 1")
		found = r != nil
		return nil
	})
	if found {
		a.haveAccounts.Store(true)
	}
	return found
}

// checkAccount verifies a username and password. Unknown names cost the same time as wrong passwords.
// It upgrades an old hash when the iteration count has been raised.
func (a *App) checkAccount(username, pw string) (ok bool, userID, access string) {
	var stored string
	var active int64
	a.db.Do(func(c *Conn) error {
		r, _ := c.One(`SELECT a.pw_hash, a.user_id, u.access, u.active FROM accounts a JOIN users u ON u.id=a.user_id
			WHERE a.username=?`, username)
		if r != nil {
			stored, userID, access, active = r.Str("pw_hash"), r.Str("user_id"), r.Str("access"), r.Int("active")
		}
		return nil
	})
	if stored == "" {
		verifyPassword(dummyHash(), pw)
		return false, "", ""
	}
	good, rehash := verifyPassword(stored, pw)
	if !good || active != 1 {
		return false, "", ""
	}
	if rehash {
		if h, err := hashPassword(pw); err == nil {
			a.db.Do(func(c *Conn) error {
				_, _, e := c.Exec("UPDATE accounts SET pw_hash=? WHERE username=?", h, username)
				return e
			})
		}
	}
	if access != "editor" {
		access = "viewer"
	}
	return true, userID, access
}

var validUsername = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// createAccount adds a local account. The first account takes over the built-in Local user when it exists, so
// everything made before sign-in was switched on stays with that person. The first account is always an Admin.
func (a *App) createAccount(username, pw string, admin, viewer bool) (userID string, tookOverLocal bool, err error) {
	if !validUsername.MatchString(username) {
		return "", false, errors.New("usernames are 1 to 64 letters, digits, dots, dashes or underscores, starting with a letter or digit")
	}
	hash, err := hashPassword(pw)
	if err != nil {
		return "", false, err
	}
	access := "editor"
	if viewer {
		access = "viewer"
	}
	err = a.db.Tx(func(c *Conn) error {
		if r, _ := c.One("SELECT 1 AS x FROM accounts WHERE username=?", username); r != nil {
			return fmt.Errorf("an account called %q already exists (use `basana user passwd %s` to change its password)", username, username)
		}
		n, _ := c.One("SELECT COUNT(*) AS n FROM accounts")
		first := n.Int("n") == 0
		local, _ := c.One("SELECT 1 AS x FROM users WHERE id='local' AND id NOT IN (SELECT user_id FROM accounts)")
		now := nowUTC()
		if first && local != nil {
			userID, tookOverLocal = "local", true
			if _, _, e := c.Exec("UPDATE users SET name=?, access=?, active=1 WHERE id='local'", username, access); e != nil {
				return e
			}
		} else {
			userID = "acct-" + strings.ToLower(username)
			if _, _, e := c.Exec(`INSERT INTO users(id,name,email,role,access,active,last_seen) VALUES(?,?,'','',?,1,?)
				ON CONFLICT(id) DO UPDATE SET name=excluded.name, access=excluded.access, active=1`, userID, username, access, now); e != nil {
				return e
			}
		}
		touch(c, "users", userID, "")
		if err := a.ensureUserSeeds(c, userID); err != nil {
			return err
		}
		if first || admin {
			if _, _, e := c.Exec("INSERT OR IGNORE INTO admins(user_id) VALUES(?)", userID); e != nil {
				return e
			}
		}
		_, _, e := c.Exec("INSERT INTO accounts(username,user_id,pw_hash,created,pw_changed) VALUES(?,?,?,?,?)", username, userID, hash, now, now)
		return e
	})
	if err == nil {
		a.haveAccounts.Store(true)
		a.hub.wake()
	}
	return userID, tookOverLocal, err
}

// setPassword changes a password and signs that person out everywhere.
func (a *App) setPassword(username, pw string) error {
	hash, err := hashPassword(pw)
	if err != nil {
		return err
	}
	return a.db.Tx(func(c *Conn) error {
		r, _ := c.One("SELECT user_id FROM accounts WHERE username=?", username)
		if r == nil {
			return fmt.Errorf("there is no account called %q", username)
		}
		if _, _, e := c.Exec("UPDATE accounts SET pw_hash=?, pw_changed=? WHERE username=?", hash, nowUTC(), username); e != nil {
			return e
		}
		_, _, e := c.Exec("DELETE FROM sessions WHERE user_id=?", r.Str("user_id"))
		return e
	})
}

// setActive pauses or resumes an account; pausing also ends its sessions.
func (a *App) setActive(username string, active bool) error {
	return a.db.Tx(func(c *Conn) error {
		r, _ := c.One("SELECT user_id FROM accounts WHERE username=?", username)
		if r == nil {
			return fmt.Errorf("there is no account called %q", username)
		}
		uid := r.Str("user_id")
		if _, _, e := c.Exec("UPDATE users SET active=? WHERE id=?", btoi(active), uid); e != nil {
			return e
		}
		touch(c, "users", uid, "")
		if !active {
			_, _, e := c.Exec("DELETE FROM sessions WHERE user_id=?", uid)
			return e
		}
		return nil
	})
}

// ---- `basana user ...` ----

func init() {
	commands["user"] = cliCommand{
		usage: "user add [-admin] [-viewer] NAME | passwd NAME | disable NAME | enable NAME | list",
		run:   runUserCommand,
	}
}

func runUserCommand(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: basana user add [-admin] [-viewer] NAME | passwd NAME | disable NAME | enable NAME | list")
		return 2
	}
	sub := args[0]
	fs := flag.NewFlagSet("basana user "+sub, flag.ContinueOnError)
	admin := fs.Bool("admin", false, "make this account an Admin (the first account always is)")
	viewer := fs.Bool("viewer", false, "view-only access (default: editor)")
	if err := parseFlags(fs, args[1:]); err != nil {
		return 2
	}
	name := fs.Arg(0)
	if sub != "list" && (fs.NArg() != 1 || name == "") {
		fmt.Fprintf(os.Stderr, "usage: basana user %s NAME\n", sub)
		return 2
	}
	a, closeDB, err := openAppForCLI(true, true)
	if err != nil {
		fmt.Fprintln(os.Stderr, "basana:", err)
		return 1
	}
	defer closeDB()

	switch sub {
	case "add":
		pw, err := readNewPassword()
		if err != nil {
			fmt.Fprintln(os.Stderr, "basana:", err)
			return 1
		}
		uid, took, err := a.createAccount(name, pw, *admin, *viewer)
		if err != nil {
			fmt.Fprintln(os.Stderr, "basana:", err)
			return 1
		}
		if took {
			fmt.Printf("Created account %q. It took over the built-in Local user, so it keeps everything made before sign-in was turned on.\n", name)
		} else {
			fmt.Printf("Created account %q (user id %s).\n", name, uid)
		}
	case "passwd":
		pw, err := readNewPassword()
		if err == nil {
			err = a.setPassword(name, pw)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "basana:", err)
			return 1
		}
		fmt.Printf("Password changed for %q; its existing sessions were signed out.\n", name)
	case "disable", "enable":
		if err := a.setActive(name, sub == "enable"); err != nil {
			fmt.Fprintln(os.Stderr, "basana:", err)
			return 1
		}
		fmt.Printf("Account %q %sd.\n", name, sub)
	case "list":
		a.db.Do(func(c *Conn) error {
			rows, _ := c.Query(`SELECT a.username, a.user_id, u.access, u.active, a.pw_changed,
				EXISTS(SELECT 1 FROM admins m WHERE m.user_id=a.user_id) AS admin FROM accounts a JOIN users u ON u.id=a.user_id ORDER BY a.username`)
			fmt.Printf("%-20s %-24s %-7s %-6s %-9s %s\n", "USERNAME", "USER ID", "ACCESS", "ADMIN", "ACTIVE", "PASSWORD CHANGED")
			for _, r := range rows {
				fmt.Printf("%-20s %-24s %-7s %-6v %-9v %s\n", r.Str("username"), r.Str("user_id"), r.Str("access"), r.Int("admin") == 1, r.Int("active") == 1, r.Str("pw_changed"))
			}
			return nil
		})
	default:
		fmt.Fprintf(os.Stderr, "basana: unknown user command %q\n", sub)
		return 2
	}
	return 0
}

// readNewPassword asks twice on a terminal (without echo), or reads one line from stdin when it is piped,
// so a password never has to appear on the command line or in shell history.
func readNewPassword() (string, error) {
	if !stdinIsTerminal() {
		pw, err := readLine()
		if err != nil {
			return "", errors.New("no password on stdin")
		}
		return pw, nil
	}
	pw, err := readSecret("New password: ")
	if err != nil {
		return "", err
	}
	again, err := readSecret("Repeat it: ")
	if err != nil {
		return "", err
	}
	if pw != again {
		return "", errors.New("the two passwords were different")
	}
	return pw, nil
}

// openAppForCLI opens the database the server uses. asOwner switches to the user that owns it first (see
// dropToOwnerOf), for commands that write to it. With migrations, a command also works on a database the
// server has not started yet (`basana user add` before the first start).
func openAppForCLI(runMigrations, asOwner bool) (*App, func(), error) {
	cfg, err := loadConfig()
	if err != nil {
		return nil, nil, err
	}
	time.Local = cfg.Loc
	if asOwner {
		if err := dropToOwnerOf(cfg.DBPath, cfg.DataDir); err != nil {
			return nil, nil, fmt.Errorf("could not switch to the database owner: %w", err)
		}
	}
	if err := os.MkdirAll(cfg.DataDir, 0o750); err != nil {
		return nil, nil, err
	}
	db, err := OpenDB(cfg.DBPath)
	if err != nil {
		return nil, nil, fmt.Errorf("cannot open %s: %w", cfg.DBPath, err)
	}
	if runMigrations {
		if err := migrate(db); err != nil {
			db.Close()
			return nil, nil, err
		}
	}
	return newApp(cfg, db), db.Close, nil
}
