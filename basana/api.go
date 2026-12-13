package main

// Small plain endpoints: /api/me, /api/version, /api/activity, /api/runs, admin About data.

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strconv"
	"time"
)

func (a *App) handleMe(w http.ResponseWriter, r *http.Request, u *User) {
	jsonOK(w, map[string]any{"uid": u.ID, "name": u.Name, "access": u.Access, "admin": u.Admin, "readonly": !u.Editor(), "open_mode": a.cfg.SSOSecret == "", "password_login": a.ownLogin(), "auth_mode": a.authMode(), "ct_url": a.ctHome(), "cfg": a.cfgSig()})
}

// cfgSig changes whenever a server setting that the browser caches (the "settings" and "google" rows) changes, so
// a browser that cached the old values refreshes them instead of showing, say, "Google isn't set up" after it was.
func (a *App) cfgSig() string {
	return fmt.Sprintf("%s|%v|%v|%v|%v|%v", Version, a.cfg.GoogleEnabled(), a.cfg.TrashDays, a.cfg.MaxUploadMB, a.cfg.MaxDepth, a.cfg.RatePerMin)
}

// changelogMD is CHANGELOG.md compiled into the binary, so the About dialog can show what changed in each release.
//
//go:embed CHANGELOG.md
var changelogMD string

// handleChangelog: GET /api/changelog (any signed-in user) -> {"markdown": "..."}.
func (a *App) handleChangelog(w http.ResponseWriter, r *http.Request, u *User) {
	jsonOK(w, map[string]any{"markdown": changelogMD, "version": Version})
}

func (a *App) handleVersion(w http.ResponseWriter, r *http.Request, u *User) {
	var rev int64
	a.db.Do(func(c *Conn) error { rev = maxRev(c); return nil })
	now := time.Now()
	jsonOK(w, map[string]any{"version": Version, "commit": commit, "built": built, "rev": rev, "schema": SchemaVersion,
		"build": a.static.build, "go": runtime.Version(), "platform": runtime.GOOS + "/" + runtime.GOARCH,
		"started": a.started.Unix(), "now": now.Unix(), "uptime": int64(now.Sub(a.started).Seconds()), "tz": a.cfg.TZ,
		"sso": a.cfg.SSOSecret != "", "password_login": a.ownLogin(), "auth_mode": a.authMode(), "app_url": a.cfg.AppURL})
}

// handlePing: GET /api/ping, no sign-in needed. The browser polls it to tell "server unreachable" from
// "signed out", and to notice a new build after an update. It reveals nothing beyond the version.
func (a *App) handlePing(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	jsonOK(w, map[string]any{"ok": true, "build": a.static.build, "version": Version, "started": a.started.Unix(), "auth": a.authenticate(r) != nil})
}

// handleActivity: GET /api/activity?task=ID&before=ID&limit=100 (Timeline rows, newest last).
func (a *App) handleActivity(w http.ResponseWriter, r *http.Request, u *User) {
	tid := atoi64(r.URL.Query().Get("task"))
	before := atoi64(r.URL.Query().Get("before"))
	limit := int(atoi64(r.URL.Query().Get("limit")))
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	var rows []Row
	ok := false
	a.db.Do(func(c *Conn) error {
		cx := a.newCx(c, u, false, nil)
		if view, _ := cx.taskPerm(tid); !view {
			return nil
		}
		ok = true
		q := "SELECT id,at,actor,kind,data,project_id FROM activity WHERE task_id=?"
		args := []any{tid}
		if before > 0 {
			q += " AND id<?"
			args = append(args, before)
		}
		rows, _ = c.Query(q+" ORDER BY id DESC LIMIT "+strconv.Itoa(limit), args...)
		for _, x := range rows {
			x["data"] = raw(x.Str("data"))
		}
		for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
			rows[i], rows[j] = rows[j], rows[i]
		}
		return nil
	})
	if !ok {
		jsonErr(w, 404, "not_found", "That task isn't available")
		return
	}
	if rows == nil {
		rows = []Row{}
	}
	jsonOK(w, rows)
}

// handleRuns: GET /api/runs?automation=ID (last 50).
func (a *App) handleRuns(w http.ResponseWriter, r *http.Request, u *User) {
	aid := atoi64(r.URL.Query().Get("automation"))
	var rows []Row
	ok := false
	a.db.Do(func(c *Conn) error {
		cx := a.newCx(c, u, false, nil)
		au := cx.q1("SELECT project_id FROM automations WHERE id=?", aid)
		if au == nil {
			return nil
		}
		if _, err := cx.visibleProject(au.Int("project_id")); err != nil {
			return nil
		}
		ok = true
		rows, _ = c.Query("SELECT id,at,task_id,trigger_key,depth,result,detail FROM automation_runs WHERE automation_id=? ORDER BY id DESC LIMIT 50", aid)
		return nil
	})
	if !ok {
		jsonErr(w, 404, "not_found", "That automation isn't available")
		return
	}
	if rows == nil {
		rows = []Row{}
	}
	jsonOK(w, rows)
}

// handleAbout: GET /api/admin/about (docs/11 section 8, docs/14).
func (a *App) handleAbout(w http.ResponseWriter, r *http.Request, u *User) {
	out := map[string]any{"version": Version, "commit": commit, "built": built, "tz": a.cfg.TZ, "app_url": a.cfg.AppURL, "open_mode": a.cfg.SSOSecret == "", "password_login": a.ownLogin(), "auth_mode": a.authMode(),
		"sso":    map[string]any{"configured": a.cfg.SSOSecret != "", "audience": a.cfg.SSOAudience, "login_url": a.cfg.SSOLoginURL},
		"google": map[string]any{"enabled": a.cfg.GoogleEnabled()}}
	if fi, err := os.Stat(a.cfg.DBPath); err == nil {
		out["db_bytes"] = fi.Size()
	}
	a.db.Do(func(c *Conn) error {
		ob, _ := c.One("SELECT COUNT(*) AS n, COALESCE(MIN(created),0) AS oldest FROM ct_outbox WHERE attempts>=0")
		sk, _ := c.One("SELECT COUNT(*) AS n FROM ct_outbox WHERE attempts<0")
		rc, _ := c.One("SELECT COUNT(*) AS n, COALESCE(MAX(at),'') AS last FROM ct_reads")
		us, _ := c.One("SELECT COUNT(*) AS n FROM users")
		out["notifications"] = map[string]any{"configured": a.ctEnabled(), "outbox_depth": ob.Int("n"), "oldest_pending": ob.Int("oldest"), "skipped": sk.Int("n"),
			"receipts": rc.Int("n"), "last_receipt": rc.Str("last")}
		out["users"] = us.Int("n")
		if r, _ := c.One("SELECT value FROM kv WHERE key='last_backup'"); r != nil {
			out["last_backup"] = r.Str("value")
		}
		if r, _ := c.One("SELECT value FROM kv WHERE key='staff_sync'"); r != nil {
			var v any
			json.Unmarshal([]byte(r.Str("value")), &v)
			out["staff_sync"] = v
		}
		logs, _ := c.Query("SELECT at,actor,action,detail FROM admin_log ORDER BY id DESC LIMIT 50")
		out["admin_log"] = logs
		return nil
	})
	jsonOK(w, out)
}

// handleTestNotify: POST /api/admin/test-notify sends one low-level event to the Admin through Captain's Tools.
func (a *App) handleTestNotify(w http.ResponseWriter, r *http.Request, u *User) {
	if !a.ctEnabled() {
		jsonOK(w, map[string]any{"ok": false, "error": "Captain's Tools notifications aren't configured (CT_NOTIFY_URL and SSO_SECRET)."})
		return
	}
	ev := map[string]any{"id": uuid4(), "type": "basana.test", "level": "low", "title": "Remeberall test notification", "message": "If you can read this, Remeberall can reach Captain's Tools.",
		"to": map[string]any{"users": []string{u.ID}}, "link": "/", "at": nowUTC(), "actor": map[string]any{"id": u.ID, "name": u.Name}}
	code, body, err := a.ctPost("", "notify", "event", ev)
	if err != nil {
		jsonOK(w, map[string]any{"ok": false, "error": "Couldn't reach Captain's Tools."})
		return
	}
	jsonOK(w, map[string]any{"ok": code >= 200 && code < 300, "status": code, "response": trunc(string(body), 300)})
}

// ctHome is the address of Captain's Tools for the "Back to Captain's Tools" link: CT_URL, else SSO_LOGIN_URL
// exactly as configured (it already points at the Captain's Tools page people sign in from). Empty when neither
// is set, and the link is then hidden.
func (a *App) ctHome() string {
	if a.cfg.CTURL != "" {
		return a.cfg.CTURL
	}
	if u, err := url.Parse(a.cfg.SSOLoginURL); err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" {
		return a.cfg.SSOLoginURL
	}
	return ""
}

// handleHealthz: GET /healthz, no sign-in. 200 "ok" only when the database answers; 503 otherwise. It says
// nothing else (no version, no counts), so it is safe to expose to a monitor.
func (a *App) handleHealthz(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	err := a.db.Do(func(c *Conn) error {
		row, err := c.One("SELECT 1 AS ok")
		if err == nil && row.Int("ok") != 1 {
			err = errClosed
		}
		return err
	})
	if err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		io.WriteString(w, "unavailable\n")
		return
	}
	io.WriteString(w, "ok\n")
}
