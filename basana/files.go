package main

// Attachments (upload, download), storage report, backups and Project export.

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"
)

func (a *App) attDir() string    { return filepath.Join(a.cfg.DataDir, "attachments") }
func (a *App) backupDir() string { return filepath.Join(a.cfg.DataDir, "backups") }

func (a *App) removeStored(name string) {
	if name == "" {
		return
	}
	p := filepath.Join(a.attDir(), filepath.Clean("/"+name))
	if strings.HasPrefix(p, a.attDir()+string(os.PathSeparator)) {
		os.Remove(p)
	}
}

var badNameChars = regexp.MustCompile(`[\x00-\x1f\x7f/\\:*?"<>|]`)

func cleanFilename(s string) string {
	s = filepath.Base(strings.ReplaceAll(s, "\\", "/"))
	s = strings.TrimSpace(badNameChars.ReplaceAllString(s, "_"))
	if s == "" || s == "." || s == ".." {
		s = "file"
	}
	r := []rune(s)
	if len(r) > 150 {
		ext := filepath.Ext(s)
		if len([]rune(ext)) > 20 {
			ext = ""
		}
		s = string(r[:150-len([]rune(ext))]) + ext
	}
	return s
}

// handleUpload: POST /api/upload?task=ID (multipart, field "file").
func (a *App) handleUpload(w http.ResponseWriter, r *http.Request, u *User) {
	extendDeadlines(w, longTransfer)
	if !u.Editor() {
		jsonErr(w, 403, "readonly", "You have view-only access")
		return
	}
	tid, nid := atoi64(r.URL.Query().Get("task")), atoi64(r.URL.Query().Get("note")) // a file goes on a task, or on a project note (?note=ID)
	okTask := false
	a.db.Do(func(c *Conn) error {
		cx := a.newCx(c, u, false, nil)
		okTask = cx.mayAttach(tid, nid) == nil
		return nil
	})
	if !okTask {
		jsonErr(w, 404, "not_found", "That task isn't available")
		return
	}
	max := a.cfg.MaxUploadMB << 20
	r.Body = http.MaxBytesReader(w, r.Body, max+1<<20)
	mr, err := r.MultipartReader()
	if err != nil {
		jsonErr(w, 400, "invalid", "Choose a file to upload")
		return
	}
	var part *multipart.Part
	for {
		p, err := mr.NextPart()
		if err != nil {
			jsonErr(w, 400, "invalid", "Choose a file to upload")
			return
		}
		if p.FormName() == "file" && p.FileName() != "" {
			part = p
			break
		}
	}
	name := cleanFilename(part.FileName())
	dir := filepath.Join(a.attDir(), time.Now().Format("2006"))
	os.MkdirAll(dir, 0o750)
	stored := filepath.Join(time.Now().Format("2006"), randHex(12))
	f, err := os.OpenFile(filepath.Join(a.attDir(), stored), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
	if err != nil {
		jsonErr(w, 500, "internal", "Couldn't save the file")
		return
	}
	head := make([]byte, 512)
	n, _ := io.ReadFull(part, head)
	head = head[:n]
	mime := http.DetectContentType(head)
	f.Write(head)
	rest, err := io.Copy(f, io.LimitReader(part, max-int64(n)+1))
	f.Close()
	size := int64(n) + rest
	if err != nil || size > max {
		os.Remove(filepath.Join(a.attDir(), stored))
		jsonErr(w, 413, "too_large", fmt.Sprintf("Files can be up to %d MB", a.cfg.MaxUploadMB))
		return
	}
	var id int64
	var cx *Cx
	err = a.db.Tx(func(c *Conn) error {
		cx = a.newCx(c, u, false, nil)
		if e := cx.mayAttach(tid, nid); e != nil {
			return e
		}
		if nid != 0 {
			id = cx.exec("INSERT INTO attachments(task_id,note_id,filename,size,mime,stored,user_id,at) VALUES(0,?,?,?,?,?,?,?)", nid, name, size, mime, stored, u.ID, cx.now)
			cx.touch("attachments", id)
			return nil
		}
		id = cx.exec("INSERT INTO attachments(task_id,filename,size,mime,stored,user_id,at) VALUES(?,?,?,?,?,?,?)", tid, name, size, mime, stored, u.ID, cx.now)
		cx.touch("attachments", id)
		cx.activity(tid, cx.anyProject(tid), "file.uploaded", map[string]any{"name": name})
		return nil
	})
	if err != nil {
		os.Remove(filepath.Join(a.attDir(), stored))
		jsonErr(w, 500, "internal", "Couldn't save the file")
		return
	}
	a.afterCommit(cx)
	jsonOK(w, map[string]any{"ok": true, "id": id, "filename": name, "size": size, "mime": mime})
}

// handleDownload: GET /files/{id}/{filename}
func (a *App) handleDownload(w http.ResponseWriter, r *http.Request, u *User) {
	extendDeadlines(w, longTransfer)
	id := atoi64(r.PathValue("id"))
	var at Row
	ok := false
	a.db.Do(func(c *Conn) error {
		at, _ = c.One("SELECT * FROM attachments WHERE id=? AND removed_at IS NULL", id)
		if at != nil {
			cx := a.newCx(c, u, false, nil)
			if at.Int("task_id") == 0 {
				ok = cx.noteFileVisible(at.Int("note_id"))
			} else {
				ok, _ = cx.taskPerm(at.Int("task_id"))
			}
		}
		return nil
	})
	if !ok {
		http.NotFound(w, r)
		return
	}
	p := filepath.Join(a.attDir(), filepath.Clean("/"+at.Str("stored")))
	f, err := os.Open(p)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	// ?inline=1 shows the file in the browser (the in-app viewer and "Open in browser"); anything else downloads it.
	// Either way the type is worked out here, never trusted from the upload, and scripts can never run from a file.
	inline := r.URL.Query().Get("inline") == "1"
	mime, sandbox := serveType(at.Str("filename"), at.Str("mime"))
	if !inline {
		mime = at.Str("mime")
	}
	csp := "sandbox; default-src 'none'; img-src 'self'; media-src 'self'; style-src 'unsafe-inline'; frame-ancestors 'self'"
	if !sandbox { // the browser's own PDF viewer does not work inside a sandboxed document
		csp = "default-src 'none'; img-src 'self'; style-src 'unsafe-inline'; frame-ancestors 'self'"
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", csp)
	w.Header().Set("X-Frame-Options", "SAMEORIGIN") // the viewer frames PDFs from this same site
	w.Header().Set("Cache-Control", "private, max-age=3600")
	disp := "attachment"
	if inline {
		disp = "inline"
	}
	w.Header().Set("Content-Disposition", disp+`; filename="`+strings.ReplaceAll(at.Str("filename"), `"`, "")+`"`)
	st, _ := f.Stat()
	http.ServeContent(w, r, "", st.ModTime(), f)
}

// serveType is the content type a file is shown with in the browser, from its extension first (uploads are
// sniffed from only their first 512 bytes, so the stored type is often just "application/octet-stream" or
// "application/zip"). Web pages, scripts and XML are shown as plain text, never rendered. sandbox is false
// only for PDFs, which need the browser's own viewer.
func serveType(filename, stored string) (mime string, sandbox bool) {
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(filename), "."))
	switch ext {
	case "png", "gif", "webp", "bmp", "avif":
		return "image/" + ext, true
	case "jpg", "jpeg":
		return "image/jpeg", true
	case "ico":
		return "image/x-icon", true
	case "svg":
		return "image/svg+xml", true
	case "pdf":
		return "application/pdf", false
	case "mp4", "m4v":
		return "video/mp4", true
	case "webm":
		return "video/webm", true
	case "mov":
		return "video/quicktime", true
	case "ogv":
		return "video/ogg", true
	case "mp3":
		return "audio/mpeg", true
	case "wav":
		return "audio/wav", true
	case "ogg", "oga", "opus":
		return "audio/ogg", true
	case "m4a", "aac":
		return "audio/mp4", true
	case "flac":
		return "audio/flac", true
	case "txt", "log", "md", "markdown", "csv", "tsv", "json", "xml", "yaml", "yml", "ini", "conf", "cfg", "toml", "env", "sql", "sh", "bat", "ps1",
		"py", "js", "mjs", "ts", "go", "java", "c", "h", "cpp", "cs", "rb", "php", "css", "html", "htm", "rs", "lua", "vb", "kt", "swift", "diff", "patch", "ics", "srt", "gcode":
		return "text/plain; charset=utf-8", true
	}
	base := strings.ToLower(strings.TrimSpace(strings.Split(stored, ";")[0]))
	if strings.HasPrefix(base, "text/") || base == "application/xml" || base == "application/javascript" || base == "application/xhtml+xml" {
		return "text/plain; charset=utf-8", true
	}
	if base == "" {
		base = "application/octet-stream"
	}
	return base, true
}

// ---------- storage and backups ----------

func dirSize(p string) (n int64, files int) {
	filepath.Walk(p, func(_ string, i os.FileInfo, err error) error {
		if err == nil && !i.IsDir() {
			n += i.Size()
			files++
		}
		return nil
	})
	return
}

func (a *App) handleStorage(w http.ResponseWriter, r *http.Request, u *User) {
	db, _ := dirSize(filepath.Join(a.cfg.DataDir))
	att, nfiles := dirSize(a.attDir())
	bk, nbk := dirSize(a.backupDir())
	out := map[string]any{"data_bytes": db, "attachments_bytes": att, "attachments_files": nfiles, "backups_bytes": bk, "backups": nbk}
	var st syscall.Statfs_t
	if syscall.Statfs(a.cfg.DataDir, &st) == nil {
		out["disk_free_bytes"] = int64(st.Bavail) * int64(st.Bsize)
		out["disk_total_bytes"] = int64(st.Blocks) * int64(st.Bsize)
	}
	a.db.Do(func(c *Conn) error {
		pers, _ := c.One(`SELECT COUNT(*) AS files,COALESCE(SUM(a.size),0) AS bytes FROM attachments a WHERE a.removed_at IS NULL AND NOT EXISTS (SELECT 1 FROM placements pl WHERE pl.task_id=a.task_id)`)
		out["personal"] = pers
		rows, _ := c.Query(`SELECT p.id,p.name,p.visibility,COUNT(a.id) AS files,COALESCE(SUM(a.size),0) AS bytes FROM attachments a
			JOIN placements pl ON pl.task_id=a.task_id JOIN projects p ON p.id=pl.project_id WHERE a.removed_at IS NULL GROUP BY p.id ORDER BY bytes DESC LIMIT 20`)
		out["top_projects"] = rows
		big, _ := c.Query(`SELECT a.id,a.filename,a.size,a.task_id,a.at,u.name AS uploader FROM attachments a LEFT JOIN users u ON u.id=a.user_id WHERE a.removed_at IS NULL ORDER BY a.size DESC LIMIT 20`)
		out["largest"] = big
		return nil
	})
	jsonOK(w, out)
}

// backupNow writes a consistent copy with VACUUM INTO and prunes old ones.
func (a *App) backupNow() (string, error) {
	os.MkdirAll(a.backupDir(), 0o750)
	base := "basana-" + time.Now().Format("20060102-150405")
	name := base + ".db"
	for i := 2; ; i++ { // two backups in the same second (a restore right after a backup) get -2, -3 ...
		if _, err := os.Stat(filepath.Join(a.backupDir(), name)); err != nil {
			break
		}
		name = fmt.Sprintf("%s-%d.db", base, i)
	}
	p := filepath.Join(a.backupDir(), name)
	if err := a.db.Do(func(c *Conn) error { return c.Script("VACUUM INTO '" + strings.ReplaceAll(p, "'", "''") + "'") }); err != nil {
		return "", err
	}
	ents, _ := os.ReadDir(a.backupDir())
	var names []string
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), "basana-") && strings.HasSuffix(e.Name(), ".db") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	for len(names) > a.cfg.BackupKeep {
		os.Remove(filepath.Join(a.backupDir(), names[0]))
		names = names[1:]
	}
	a.db.Do(func(c *Conn) error {
		c.Exec("INSERT OR REPLACE INTO kv(key,value) VALUES('last_backup',?)", nowUTC())
		return nil
	})
	return name, nil
}

func (a *App) handleBackupNow(w http.ResponseWriter, r *http.Request, u *User) {
	name, err := a.backupNow()
	if err != nil {
		jsonErr(w, 500, "internal", "The backup failed")
		return
	}
	a.db.Tx(func(c *Conn) error {
		c.Exec("INSERT INTO admin_log(at,actor,action,detail) VALUES(?,?,?,?)", nowUTC(), u.ID, "backup.now", name)
		return nil
	})
	jsonOK(w, map[string]any{"ok": true, "name": name})
}

func (a *App) handleBackups(w http.ResponseWriter, r *http.Request, u *User) {
	extendDeadlines(w, longTransfer)
	if n := r.PathValue("name"); n != "" {
		if !regexp.MustCompile(`^basana-[0-9-]+\.db$`).MatchString(n) {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Disposition", `attachment; filename="`+n+`"`)
		http.ServeFile(w, r, filepath.Join(a.backupDir(), n))
		return
	}
	ents, _ := os.ReadDir(a.backupDir())
	var files []os.DirEntry
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), "basana-") && strings.HasSuffix(e.Name(), ".db") {
			files = append(files, e)
		}
	}
	next := a.nextBackupAt()
	keep := a.cfg.BackupKeep
	items := []map[string]any{}
	for i := len(files) - 1; i >= 0; i-- { // newest first
		inf, err := files[i].Info()
		if err != nil {
			continue
		}
		// Backups are pruned oldest-first once more than `keep` exist, so this one goes after
		// (keep + rank + 1 - count) more backups; nightly, that is that many days after the next one.
		m := keep + i + 1 - len(files)
		if m < 1 {
			m = 1
		}
		items = append(items, map[string]any{"name": files[i].Name(), "size": inf.Size(), "at": inf.ModTime().UTC().Format(time.RFC3339),
			"removed_about": next.AddDate(0, 0, m-1).UTC().Format(time.RFC3339)})
	}
	jsonOK(w, map[string]any{"items": items, "next_backup": next.UTC().Format(time.RFC3339), "backup_time": a.cfg.BackupTime, "keep": keep, "tz": a.cfg.Loc.String()})
}

// nextBackupAt is when the scheduler will next write the nightly backup (it checks every minute).
func (a *App) nextBackupAt() time.Time {
	n := time.Now().In(a.cfg.Loc)
	day, hm := n.Format("2006-01-02"), n.Format("15:04")
	t, err := time.ParseInLocation("2006-01-02 15:04", day+" "+a.cfg.BackupTime, a.cfg.Loc)
	if err != nil {
		return n
	}
	if a.kvGet("last_backup_day") == day {
		return t.AddDate(0, 0, 1)
	}
	if hm >= a.cfg.BackupTime {
		return n // due: runs on the next scheduler tick
	}
	return t
}

// ---------- export ----------

func (a *App) handleExport(w http.ResponseWriter, r *http.Request, u *User) {
	extendDeadlines(w, longTransfer)
	pid := atoi64(r.URL.Query().Get("project"))
	format := r.URL.Query().Get("format")
	var p Row
	var tasks []Row
	var secs map[int64]string
	statusName := map[int64]string{}
	fieldRows := []Row{}
	vals := map[int64]map[int64]string{}
	userName := map[string]string{}
	ok := false
	a.db.Do(func(c *Conn) error {
		cx := a.newCx(c, u, false, nil)
		var err error
		if p, err = cx.visibleProject(pid); err != nil {
			return nil
		}
		ok = true
		secs = map[int64]string{}
		sr, _ := c.Query("SELECT id,name FROM sections WHERE project_id=?", pid)
		for _, s := range sr {
			secs[s.Int("id")] = s.Str("name")
		}
		st, _ := c.Query("SELECT id,name FROM statuses")
		for _, s := range st {
			statusName[s.Int("id")] = s.Str("name")
		}
		us, _ := c.Query("SELECT id,name FROM users")
		for _, x := range us {
			userName[x.Str("id")] = x.Str("name")
		}
		fieldRows, _ = c.Query("SELECT f.id,f.name,f.type,f.options FROM project_fields pf JOIN fields f ON f.id=pf.field_id WHERE pf.project_id=? ORDER BY pf.pos", pid)
		tasks, _ = c.Query(`SELECT t.*,pl.section_id FROM placements pl JOIN tasks t ON t.id=pl.task_id WHERE pl.project_id=? AND t.deleted_at IS NULL ORDER BY pl.section_id,pl.pos`, pid)
		fv, _ := c.Query("SELECT task_id,field_id,value FROM field_values")
		for _, v := range fv {
			if vals[v.Int("task_id")] == nil {
				vals[v.Int("task_id")] = map[int64]string{}
			}
			vals[v.Int("task_id")][v.Int("field_id")] = v.Str("value")
		}
		return nil
	})
	if !ok {
		jsonErr(w, 404, "not_found", "That project isn't available")
		return
	}
	fname := regexp.MustCompile(`[^A-Za-z0-9_-]+`).ReplaceAllString(p.Str("name"), "-")
	fieldText := func(f Row, raw string) string {
		var v any
		json.Unmarshal([]byte(raw), &v)
		switch x := v.(type) {
		case string:
			if f.Str("type") == "person" {
				return userName[x]
			}
			if f.Str("type") == "dropdown" {
				return optName(f.Str("options"), x)
			}
			return x
		case []any:
			parts := []string{}
			for _, i := range x {
				parts = append(parts, optName(f.Str("options"), fmt.Sprint(i)))
			}
			return strings.Join(parts, "; ")
		case float64:
			return fmt.Sprint(x)
		}
		return ""
	}
	if format == "json" {
		out := []map[string]any{}
		for _, t := range tasks {
			m := map[string]any{"id": t.Int("id"), "title": t.Str("title"), "description": t.Str("description"), "section": secs[t.Int("section_id")], "status": statusName[t.Int("status_id")],
				"assignee": userName[t.Str("assignee_id")], "start_date": t.Str("start_date"), "due_date": t.Str("due_date"), "milestone": t.Int("is_milestone") == 1, "completed_at": t.Str("completed_at")}
			for _, f := range fieldRows {
				m[f.Str("name")] = fieldText(f, vals[t.Int("id")][f.Int("id")])
			}
			out = append(out, m)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Disposition", `attachment; filename="`+fname+`.json"`)
		json.NewEncoder(w).Encode(map[string]any{"project": p.Str("name"), "exported": nowUTC(), "tasks": out})
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+fname+`.csv"`)
	cw := csv.NewWriter(w)
	head := []string{"ID", "Title", "Section", "Status", "Assignee", "Start date", "Due date", "Milestone", "Completed", "Description"}
	for _, f := range fieldRows {
		head = append(head, f.Str("name"))
	}
	cw.Write(head)
	safe := func(s string) string { // stop spreadsheet formula injection
		if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
			return "'" + s
		}
		return s
	}
	for _, t := range tasks {
		row := []string{sk(t.Int("id")), safe(t.Str("title")), safe(secs[t.Int("section_id")]), statusName[t.Int("status_id")], userName[t.Str("assignee_id")], t.Str("start_date"), t.Str("due_date"),
			map[bool]string{true: "yes", false: ""}[t.Int("is_milestone") == 1], t.Str("completed_at"), safe(t.Str("description"))}
		for _, f := range fieldRows {
			row = append(row, safe(fieldText(f, vals[t.Int("id")][f.Int("id")])))
		}
		cw.Write(row)
	}
	cw.Flush()
}

func optName(optsJSON, id string) string {
	var opts []fieldOpt
	json.Unmarshal([]byte(optsJSON), &opts)
	for _, o := range opts {
		if o.ID == id {
			return o.Name
		}
	}
	return id
}
