package main

import (
	"fmt"
	"strconv"
)

// Migrations are append-only. NEVER edit or remove one that has shipped; add a new one at the end.
// The database version is stored in PRAGMA user_version (docs/03-data-model.md section 8).
var migrations = []string{
	// 1: the whole v0.1.0 schema (docs/03-data-model.md section 3).
	`
CREATE TABLE users(id TEXT PRIMARY KEY, name TEXT NOT NULL, email TEXT NOT NULL DEFAULT '', role TEXT NOT NULL DEFAULT '',
  access TEXT NOT NULL DEFAULT 'viewer', active INTEGER NOT NULL DEFAULT 1, last_seen TEXT);
CREATE TABLE sessions(token TEXT PRIMARY KEY, user_id TEXT NOT NULL, access TEXT NOT NULL, iat INTEGER NOT NULL, expires INTEGER NOT NULL);
CREATE INDEX sessions_user ON sessions(user_id);
CREATE TABLE admins(user_id TEXT PRIMARY KEY);
CREATE TABLE kv(key TEXT PRIMARY KEY, value TEXT NOT NULL);

CREATE TABLE statuses(id INTEGER PRIMARY KEY, name TEXT NOT NULL, colour TEXT NOT NULL,
  type TEXT NOT NULL CHECK(type IN('open','waiting','done')), pos REAL NOT NULL, is_default INTEGER NOT NULL DEFAULT 0, retired INTEGER NOT NULL DEFAULT 0);
CREATE TABLE fields(id INTEGER PRIMARY KEY, name TEXT NOT NULL,
  type TEXT NOT NULL CHECK(type IN('text','number','date','dropdown','multi','person')),
  options TEXT NOT NULL DEFAULT '[]', pos REAL NOT NULL, retired INTEGER NOT NULL DEFAULT 0);

CREATE TABLE projects(id INTEGER PRIMARY KEY, name TEXT NOT NULL, description TEXT NOT NULL DEFAULT '',
  visibility TEXT NOT NULL DEFAULT 'private' CHECK(visibility IN('team','private')),
  owner_id TEXT NOT NULL, colour TEXT NOT NULL DEFAULT 'green', start_date TEXT, archived INTEGER NOT NULL DEFAULT 0,
  folder_drive_id TEXT, folder_name TEXT, folder_url TEXT, folder_by TEXT,
  notify_details INTEGER NOT NULL DEFAULT 1,
  created_by TEXT, created_at TEXT NOT NULL, deleted_at TEXT);
CREATE TABLE project_collaborators(project_id INTEGER NOT NULL, user_id TEXT NOT NULL, added_by TEXT, added_at TEXT NOT NULL, PRIMARY KEY(project_id,user_id));
CREATE TABLE project_fields(project_id INTEGER NOT NULL, field_id INTEGER NOT NULL, pos REAL NOT NULL, in_list INTEGER NOT NULL DEFAULT 1, PRIMARY KEY(project_id,field_id));
CREATE TABLE sections(id INTEGER PRIMARY KEY, project_id INTEGER NOT NULL, name TEXT NOT NULL, pos REAL NOT NULL);
CREATE INDEX sections_project ON sections(project_id,pos);

CREATE TABLE tasks(id INTEGER PRIMARY KEY, title TEXT NOT NULL, description TEXT NOT NULL DEFAULT '',
  status_id INTEGER NOT NULL, assignee_id TEXT, assigned_by TEXT, owner_id TEXT, creator_id TEXT,
  start_date TEXT, due_date TEXT, is_milestone INTEGER NOT NULL DEFAULT 0, parent_id INTEGER, pos REAL NOT NULL DEFAULT 0,
  recurrence TEXT, recurred_to INTEGER, completed_at TEXT, created_at TEXT NOT NULL, updated_at TEXT NOT NULL, deleted_at TEXT);
CREATE INDEX tasks_parent ON tasks(parent_id);
CREATE INDEX tasks_assignee ON tasks(assignee_id) WHERE deleted_at IS NULL;
CREATE INDEX tasks_due ON tasks(due_date) WHERE deleted_at IS NULL;
CREATE TABLE placements(task_id INTEGER NOT NULL, project_id INTEGER NOT NULL, section_id INTEGER NOT NULL, pos REAL NOT NULL, PRIMARY KEY(task_id,project_id));
CREATE INDEX placements_project ON placements(project_id,section_id,pos);
CREATE TABLE deps(blocker_id INTEGER NOT NULL, dependent_id INTEGER NOT NULL, PRIMARY KEY(blocker_id,dependent_id));
CREATE INDEX deps_dependent ON deps(dependent_id);
CREATE TABLE task_collaborators(task_id INTEGER NOT NULL, user_id TEXT NOT NULL, added_by TEXT, added_at TEXT NOT NULL, PRIMARY KEY(task_id,user_id));
CREATE TABLE followers(task_id INTEGER NOT NULL, user_id TEXT NOT NULL, auto INTEGER NOT NULL DEFAULT 0, PRIMARY KEY(task_id,user_id));
CREATE TABLE field_values(task_id INTEGER NOT NULL, field_id INTEGER NOT NULL, value TEXT NOT NULL, PRIMARY KEY(task_id,field_id));

CREATE TABLE comments(id INTEGER PRIMARY KEY, task_id INTEGER NOT NULL, user_id TEXT NOT NULL, body TEXT NOT NULL, at TEXT NOT NULL, edited_at TEXT, deleted_at TEXT);
CREATE INDEX comments_task ON comments(task_id,id);
CREATE TABLE comment_mentions(comment_id INTEGER NOT NULL, user_id TEXT NOT NULL, PRIMARY KEY(comment_id,user_id));
CREATE TABLE activity(id INTEGER PRIMARY KEY, at TEXT NOT NULL, actor TEXT NOT NULL, task_id INTEGER, project_id INTEGER, kind TEXT NOT NULL, data TEXT NOT NULL DEFAULT '{}');
CREATE INDEX activity_task ON activity(task_id,id);

CREATE TABLE attachments(id INTEGER PRIMARY KEY, task_id INTEGER NOT NULL, filename TEXT NOT NULL, size INTEGER NOT NULL, mime TEXT NOT NULL,
  stored TEXT NOT NULL, user_id TEXT, at TEXT NOT NULL, removed_at TEXT, removed_by TEXT, removed_note TEXT);
CREATE TABLE linked_files(id INTEGER PRIMARY KEY, task_id INTEGER NOT NULL, drive_id TEXT NOT NULL, name TEXT NOT NULL, mime TEXT NOT NULL,
  url TEXT NOT NULL, icon_url TEXT, added_by TEXT, added_at TEXT NOT NULL, UNIQUE(task_id,drive_id));
CREATE TABLE linked_threads(id INTEGER PRIMARY KEY, task_id INTEGER NOT NULL, thread_id TEXT NOT NULL, attached_by TEXT NOT NULL,
  subject TEXT NOT NULL DEFAULT '', participants TEXT NOT NULL DEFAULT '[]', message_count INTEGER NOT NULL DEFAULT 0, last_message_at TEXT,
  snippets TEXT NOT NULL DEFAULT '[]', history_id TEXT, url TEXT,
  state TEXT NOT NULL DEFAULT 'ok' CHECK(state IN('ok','paused','error')), state_detail TEXT NOT NULL DEFAULT '',
  added_at TEXT NOT NULL, synced_at TEXT, UNIQUE(task_id,thread_id));

CREATE TABLE google_accounts(user_id TEXT PRIMARY KEY, google_email TEXT NOT NULL, refresh_enc TEXT NOT NULL, scopes TEXT NOT NULL, connected_at TEXT NOT NULL,
  state TEXT NOT NULL DEFAULT 'ok' CHECK(state IN('ok','broken')), state_detail TEXT NOT NULL DEFAULT '', gmail_history_id TEXT, last_sync_at TEXT);
CREATE TABLE gcal_calendars(user_id TEXT NOT NULL, cal_id TEXT NOT NULL, summary TEXT NOT NULL, colour TEXT, selected INTEGER NOT NULL DEFAULT 0, sync_token TEXT, PRIMARY KEY(user_id,cal_id));
CREATE TABLE gcal_events(user_id TEXT NOT NULL, cal_id TEXT NOT NULL, event_id TEXT NOT NULL, summary TEXT NOT NULL, start TEXT NOT NULL, end TEXT NOT NULL,
  all_day INTEGER NOT NULL DEFAULT 0, location TEXT, url TEXT, PRIMARY KEY(user_id,cal_id,event_id));

CREATE TABLE my_sections(id INTEGER PRIMARY KEY, user_id TEXT NOT NULL, name TEXT NOT NULL, pos REAL NOT NULL, is_inbox INTEGER NOT NULL DEFAULT 0);
CREATE TABLE my_slots(user_id TEXT NOT NULL, task_id INTEGER NOT NULL, my_section_id INTEGER NOT NULL, pos REAL NOT NULL, PRIMARY KEY(user_id,task_id));
CREATE TABLE stars(user_id TEXT NOT NULL, project_id INTEGER NOT NULL, PRIMARY KEY(user_id,project_id));
CREATE TABLE saved_filters(id INTEGER PRIMARY KEY, user_id TEXT NOT NULL, project_id INTEGER NOT NULL, name TEXT NOT NULL, spec TEXT NOT NULL);
CREATE TABLE dashboard_layouts(user_id TEXT PRIMARY KEY, json TEXT NOT NULL);
CREATE TABLE prefs(user_id TEXT NOT NULL, key TEXT NOT NULL, value TEXT NOT NULL, PRIMARY KEY(user_id,key));

CREATE TABLE automations(id INTEGER PRIMARY KEY, project_id INTEGER NOT NULL, name TEXT NOT NULL, enabled INTEGER NOT NULL DEFAULT 1,
  triggers TEXT NOT NULL, conditions TEXT NOT NULL DEFAULT 'null', actions TEXT NOT NULL, created_by TEXT, created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
  paused_reason TEXT, paused_at TEXT, fail_streak INTEGER NOT NULL DEFAULT 0);
CREATE TABLE automation_runs(id INTEGER PRIMARY KEY, automation_id INTEGER NOT NULL, at TEXT NOT NULL, task_id INTEGER, trigger_key TEXT NOT NULL,
  chain_id TEXT, depth INTEGER NOT NULL DEFAULT 0, result TEXT NOT NULL CHECK(result IN('ok','skipped','failed','paused')), detail TEXT NOT NULL DEFAULT '');
CREATE INDEX runs_automation ON automation_runs(automation_id,id);
CREATE TABLE trigger_marks(automation_id INTEGER NOT NULL, task_id INTEGER NOT NULL, kind TEXT NOT NULL, day TEXT NOT NULL, PRIMARY KEY(automation_id,task_id,kind,day));
CREATE TABLE snippets(id INTEGER PRIMARY KEY, kind TEXT NOT NULL CHECK(kind IN('trigger','condition','action')), name TEXT NOT NULL, body TEXT NOT NULL, created_by TEXT, created_at TEXT NOT NULL);
CREATE TABLE library_automations(id INTEGER PRIMARY KEY, name TEXT NOT NULL, description TEXT NOT NULL DEFAULT '', body TEXT NOT NULL, created_by TEXT, created_at TEXT NOT NULL);
CREATE TABLE templates(id INTEGER PRIMARY KEY, name TEXT NOT NULL, description TEXT NOT NULL DEFAULT '', spec TEXT NOT NULL, created_by TEXT, created_at TEXT NOT NULL);

CREATE TABLE notifications(id INTEGER PRIMARY KEY, user_id TEXT NOT NULL, task_id INTEGER, project_id INTEGER, kind TEXT NOT NULL, message TEXT NOT NULL,
  priority TEXT NOT NULL DEFAULT 'medium', at TEXT NOT NULL, read_at TEXT, ref TEXT, event_id TEXT, link TEXT);
CREATE INDEX notifications_user ON notifications(user_id,read_at);
CREATE INDEX notifications_event ON notifications(event_id);
CREATE TABLE ct_outbox(id INTEGER PRIMARY KEY, event_id TEXT NOT NULL UNIQUE, kind TEXT NOT NULL DEFAULT 'notify', payload TEXT NOT NULL,
  attempts INTEGER NOT NULL DEFAULT 0, created INTEGER NOT NULL, next_at INTEGER NOT NULL);
CREATE TABLE ct_reads(event_id TEXT NOT NULL, user_id TEXT NOT NULL, name TEXT, at TEXT NOT NULL, PRIMARY KEY(event_id,user_id));
CREATE TABLE ct_ack_sent(user_id TEXT NOT NULL, key TEXT NOT NULL, at INTEGER NOT NULL, PRIMARY KEY(user_id,key));

CREATE TABLE changes(rev INTEGER PRIMARY KEY AUTOINCREMENT, entity TEXT NOT NULL, key TEXT NOT NULL, scope TEXT NOT NULL DEFAULT '', at INTEGER NOT NULL);
CREATE INDEX changes_entity ON changes(entity,key);
CREATE TABLE cmd_log(client_id TEXT PRIMARY KEY, user_id TEXT NOT NULL, at INTEGER NOT NULL, rev INTEGER NOT NULL, response TEXT NOT NULL);
CREATE TABLE admin_log(id INTEGER PRIMARY KEY, at TEXT NOT NULL, actor TEXT NOT NULL, action TEXT NOT NULL, detail TEXT NOT NULL DEFAULT '');
`,
	// 2: local accounts (accounts.go). One row per sign-in name, linked to a users row. Additive only:
	// nothing existing changes. Passwords are stored only as PBKDF2 hashes (passwords.go).
	`
CREATE TABLE accounts(username TEXT PRIMARY KEY COLLATE NOCASE, user_id TEXT NOT NULL UNIQUE, pw_hash TEXT NOT NULL,
  created TEXT NOT NULL, pw_changed TEXT NOT NULL);
`,
}

// migrate brings the database up to date and runs first-run seeds.
func migrate(db *DB) error {
	return db.Tx(func(c *Conn) error {
		row, err := c.One("PRAGMA user_version")
		if err != nil {
			return err
		}
		have := int(row.Int("user_version"))
		if have > len(migrations) {
			return fmt.Errorf("database is from a newer Remeberall (schema %d, this build knows %d)", have, len(migrations))
		}
		for i := have; i < len(migrations); i++ {
			if err := c.Script(migrations[i]); err != nil {
				return fmt.Errorf("migration %d: %w", i+1, err)
			}
			if err := c.Script("PRAGMA user_version=" + strconv.Itoa(i+1)); err != nil {
				return err
			}
		}
		return seedFirstRun(c)
	})
}

// seedFirstRun fills the global lists on an empty database only (docs/03 section 7).
func seedFirstRun(c *Conn) error {
	n, _ := c.One("SELECT COUNT(*) AS n FROM statuses")
	if n.Int("n") == 0 {
		for i, s := range [][3]string{
			{"Not started", "grey", "open"}, {"In progress", "blue", "open"}, {"Waiting", "amber", "waiting"},
			{"Complicated", "red", "open"}, {"Done", "green", "done"},
		} {
			def := 0
			if i == 0 {
				def = 1
			}
			if _, _, err := c.Exec("INSERT INTO statuses(name,colour,type,pos,is_default) VALUES(?,?,?,?,?)", s[0], s[1], s[2], float64((i+1)*1000), def); err != nil {
				return err
			}
		}
	}
	f, _ := c.One("SELECT COUNT(*) AS n FROM fields")
	if f.Int("n") == 0 {
		_, _, err := c.Exec(`INSERT INTO fields(name,type,options,pos) VALUES('Priority','dropdown',
		 '[{"id":"low","name":"Low","colour":"grey"},{"id":"medium","name":"Medium","colour":"amber"},{"id":"high","name":"High","colour":"red"}]',1000)`)
		if err != nil {
			return err
		}
	}
	l, _ := c.One("SELECT COUNT(*) AS n FROM library_automations")
	if l.Int("n") == 0 {
		for _, s := range librarySeeds() {
			if _, _, err := c.Exec("INSERT INTO library_automations(name,description,body,created_by,created_at) VALUES(?,?,?,?,?)",
				s[0], s[1], s[2], "system", nowUTC()); err != nil {
				return err
			}
		}
	}
	return nil
}
