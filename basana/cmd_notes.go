package main

// Project Notes (docs/05 section 3.x, docs/08 Notes tab): titled free-text notes kept with a Project, for variations,
// reminders and what the builder or client asked for. Anyone who can see the Project reads them; the Owner, Collaborators
// and (on Team Projects) Admins write them. A note's files live in `attachments` with task_id 0 and note_id set.

import (
	"strings"
	"time"
)

// noteChildren are the tables (and sync entities) whose rows can hang off a note.
var noteChildren = []string{"attachments", "linked_files", "linked_threads"}

// noteCategories is the fixed list a note can be filed under.
var noteCategories = []string{"General", "Variation", "Client request", "Builder request", "Reminder", "Decision"}

func validNoteCategory(s string) bool {
	for _, c := range noteCategories {
		if c == s {
			return true
		}
	}
	return false
}

func init() {
	migrations = append(migrations, `
CREATE TABLE project_notes(id INTEGER PRIMARY KEY, project_id INTEGER NOT NULL, title TEXT NOT NULL, body TEXT NOT NULL DEFAULT '',
  category TEXT NOT NULL DEFAULT 'General', pinned INTEGER NOT NULL DEFAULT 0, author_id TEXT NOT NULL, created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL, updated_by TEXT NOT NULL, deleted_at TEXT);
CREATE INDEX project_notes_project ON project_notes(project_id);
ALTER TABLE attachments ADD COLUMN note_id INTEGER;
`)
	// Drive links and email threads on notes (task_id 0, note_id set). The tables are rebuilt because their old UNIQUE
	// rule would have allowed a file or thread on only one note.
	migrations = append(migrations, `
CREATE TABLE linked_files_new(id INTEGER PRIMARY KEY, task_id INTEGER NOT NULL, note_id INTEGER NOT NULL DEFAULT 0, drive_id TEXT NOT NULL,
  name TEXT NOT NULL, mime TEXT NOT NULL, url TEXT NOT NULL, icon_url TEXT, added_by TEXT, added_at TEXT NOT NULL, UNIQUE(task_id,note_id,drive_id));
INSERT INTO linked_files_new(id,task_id,drive_id,name,mime,url,icon_url,added_by,added_at)
  SELECT id,task_id,drive_id,name,mime,url,icon_url,added_by,added_at FROM linked_files;
DROP TABLE linked_files;
ALTER TABLE linked_files_new RENAME TO linked_files;
CREATE TABLE linked_threads_new(id INTEGER PRIMARY KEY, task_id INTEGER NOT NULL, note_id INTEGER NOT NULL DEFAULT 0, thread_id TEXT NOT NULL,
  attached_by TEXT NOT NULL, subject TEXT NOT NULL DEFAULT '', participants TEXT NOT NULL DEFAULT '[]', message_count INTEGER NOT NULL DEFAULT 0,
  last_message_at TEXT, snippets TEXT NOT NULL DEFAULT '[]', history_id TEXT, url TEXT,
  state TEXT NOT NULL DEFAULT 'ok' CHECK(state IN('ok','paused','error')), state_detail TEXT NOT NULL DEFAULT '',
  added_at TEXT NOT NULL, synced_at TEXT, UNIQUE(task_id,note_id,thread_id));
INSERT INTO linked_threads_new(id,task_id,thread_id,attached_by,subject,participants,message_count,last_message_at,snippets,history_id,url,state,state_detail,added_at,synced_at)
  SELECT id,task_id,thread_id,attached_by,subject,participants,message_count,last_message_at,snippets,history_id,url,state,state_detail,added_at,synced_at FROM linked_threads;
DROP TABLE linked_threads;
ALTER TABLE linked_threads_new RENAME TO linked_threads;
`)
	reg("note.create", cmdNoteCreate)
	reg("note.update", cmdNoteUpdate)
	reg("note.delete", func(cx *Cx, a Args) (any, error) { return cmdNoteDelete(cx, a, true) })
	reg("note.restore", func(cx *Cx, a Args) (any, error) { return cmdNoteDelete(cx, a, false) })
}

func cmdNoteCreate(cx *Cx, a Args) (any, error) {
	pid := a.Int("project_id")
	if _, err := cx.memberProject(pid); err != nil {
		return nil, err
	}
	title, body, cat := strings.TrimSpace(a.Raw("title")), a.Raw("body"), a.Str("category")
	if err := cx.requireLen("title", title, 1, 150); err != nil {
		return nil, err
	}
	if len([]rune(body)) > 20000 {
		return nil, bad("body", "Keep a note under 20,000 characters")
	}
	if cat == "" {
		cat = "General"
	}
	if !validNoteCategory(cat) {
		return nil, bad("category", "Unknown category")
	}
	id := cx.exec(`INSERT INTO project_notes(project_id,title,body,category,pinned,author_id,created_at,updated_at,updated_by) VALUES(?,?,?,?,?,?,?,?,?)`,
		pid, title, body, cat, btoi(a.Bool("pinned")), cx.actor, cx.now, cx.now, cx.actor)
	cx.touch("project_notes", id)
	return map[string]any{"id": id}, nil
}

func (cx *Cx) noteFor(id int64) (Row, error) {
	n := cx.q1("SELECT * FROM project_notes WHERE id=?", id)
	if n == nil {
		return nil, notFound("Note")
	}
	if _, err := cx.visibleProject(n.Int("project_id")); err != nil {
		return nil, notFound("Note")
	}
	return n, nil
}

func cmdNoteUpdate(cx *Cx, a Args) (any, error) {
	n, err := cx.noteFor(a.Int("id"))
	if err != nil || !n.Null("deleted_at") {
		return nil, notFound("Note")
	}
	if _, err := cx.memberProject(n.Int("project_id")); err != nil {
		return nil, err
	}
	for k, v := range a.Map("patch") {
		switch k {
		case "title":
			s := strings.TrimSpace(toStr(v))
			if err := cx.requireLen("title", s, 1, 150); err != nil {
				return nil, err
			}
			cx.exec("UPDATE project_notes SET title=? WHERE id=?", s, n.Int("id"))
		case "body":
			s := toStr(v)
			if len([]rune(s)) > 20000 {
				return nil, bad("body", "Keep a note under 20,000 characters")
			}
			cx.exec("UPDATE project_notes SET body=? WHERE id=?", s, n.Int("id"))
		case "category":
			if !validNoteCategory(toStr(v)) {
				return nil, bad("category", "Unknown category")
			}
			cx.exec("UPDATE project_notes SET category=? WHERE id=?", toStr(v), n.Int("id"))
		case "pinned":
			b, _ := v.(bool)
			cx.exec("UPDATE project_notes SET pinned=? WHERE id=?", btoi(b), n.Int("id"))
		default:
			return nil, bad(k, "Unknown field")
		}
	}
	cx.exec("UPDATE project_notes SET updated_at=?,updated_by=? WHERE id=?", cx.now, cx.actor, n.Int("id"))
	cx.touch("project_notes", n.Int("id"))
	return nil, nil
}

// cmdNoteDelete moves a note out of sight (and back, for Undo). Its files are kept until the Project is purged.
func cmdNoteDelete(cx *Cx, a Args, del bool) (any, error) {
	n, err := cx.noteFor(a.Int("id"))
	if err != nil {
		return nil, err
	}
	if _, err := cx.memberProject(n.Int("project_id")); err != nil {
		return nil, err
	}
	if del {
		cx.exec("UPDATE project_notes SET deleted_at=? WHERE id=?", cx.now, n.Int("id"))
	} else {
		cx.exec("UPDATE project_notes SET deleted_at=NULL WHERE id=?", n.Int("id"))
	}
	cx.touch("project_notes", n.Int("id"))
	// the note's files, Drive links and emails hide and show with it, so announce them too
	for _, t := range noteChildren {
		cx.c.Exec("INSERT INTO changes(entity,key,scope,at) SELECT '"+t+"',CAST(id AS TEXT),'',? FROM "+t+" WHERE note_id=?", time.Now().Unix(), n.Int("id"))
	}
	return nil, nil
}

// mayAttach says whether the actor may put a file on a task (tid) or a note (nid, which wins when set).
func (cx *Cx) mayAttach(tid, nid int64) error {
	if nid == 0 {
		_, err := cx.taskFor(tid, true)
		return err
	}
	n, err := cx.noteFor(nid)
	if err != nil || !n.Null("deleted_at") {
		return notFound("Note")
	}
	_, err = cx.memberProject(n.Int("project_id"))
	return err
}

// noteFileVisible says whether the actor can see a note's files: they can see its live note's Project.
func (cx *Cx) noteFileVisible(nid int64) bool {
	n, err := cx.noteFor(nid)
	return err == nil && n.Null("deleted_at")
}
