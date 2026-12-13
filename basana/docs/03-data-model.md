# 03. Data model

> SQLite, one file: `DATA_DIR/basana.db`. Migrations are an append-only list in `schema.go` using `PRAGMA user_version` (copy the pattern from quote-register). **Never edit or remove a migration that has shipped; append a new one.** The DDL below is the intended v1 schema; the build session may adjust column details but not the concepts, and must keep this document in step.

## 1. Conventions

- Integer primary keys for data rows. Users use text ids (the Captain's Tools `sub`).
- Timestamps: UTC RFC 3339 text (`2026-11-13T04:05:06Z`). Dates: `YYYY-MM-DD` text, Brisbane calendar, stored as entered, never shifted through UTC.
- Ordering: `pos REAL` fractional positions (midpoint insert; rebalance when the gap falls under `1e-6`).
- Soft delete: `deleted_at` (Trash). Hard purge after `TRASH_DAYS` (default 30) by the scheduler.
- Text limits are enforced by the command layer, not only by the UI (section 6).
- Foreign keys are declared but the app (not the database) owns referential cleanup; the wrapper does not enable `PRAGMA foreign_keys`.
- Every write that clients can see appends to `changes` in the same transaction ([`04-sync-protocol.md`](04-sync-protocol.md)).

## 2. Entity overview

```
User ─┬─ owns ───────────► Project ──┬─ Sections
      │                              ├─ Collaborators (Users)
      ├─ collaborates ───────────────┤  Linked folder, Automations, project fields
      │                              │
      │      Task ◄── Placement ─────┘   (a Task has 0..n Placements, each in a Section)
      │       │ ├─ Subtasks (Task.parent_id, any depth)
      │       │ ├─ Dependencies (Task blocks Task)
      │       │ ├─ Comments, Activity (the Timeline)
      │       │ ├─ Attachments, Linked files, Linked email threads
      │       │ ├─ Followers, Task Collaborators, field values
      │       │ └─ Assignee (User), Status (global list)
      │
      └─ per-User: My Tasks Sections + slots, stars, saved filters, Dashboard layout,
                   notifications, Google connection, Calendar cache
```

## 3. Tables (DDL)

```sql
-- ======================= people & sessions =======================
CREATE TABLE users(
  id        TEXT PRIMARY KEY,                 -- Captain's Tools staff id (token sub)
  name      TEXT NOT NULL,
  email     TEXT NOT NULL DEFAULT '',
  role      TEXT NOT NULL DEFAULT '',         -- informational label from the token
  access    TEXT NOT NULL DEFAULT 'viewer',   -- last access seen from Captain's Tools: editor | viewer
  active    INTEGER NOT NULL DEFAULT 1,       -- 0 = marked inactive by an Admin or absent from the staff list
  last_seen TEXT);

CREATE TABLE sessions(
  token   TEXT PRIMARY KEY,                   -- random 32 bytes hex; the cookie value
  user_id TEXT NOT NULL,
  access  TEXT NOT NULL,                      -- access at sign-in (editor | viewer)
  iat     INTEGER NOT NULL,                   -- unix ms (for logout revocation)
  expires INTEGER NOT NULL);                  -- unix seconds
CREATE INDEX sessions_user ON sessions(user_id);

CREATE TABLE admins(user_id TEXT PRIMARY KEY);   -- plus BASANA_ADMINS from the environment (not stored)

CREATE TABLE kv(key TEXT PRIMARY KEY, value TEXT NOT NULL);
  -- keys: min_rev, notification settings JSON, automation limits, dashboard defaults, schema notes

-- ======================= global configuration lists =======================
CREATE TABLE statuses(
  id INTEGER PRIMARY KEY, name TEXT NOT NULL, colour TEXT NOT NULL,   -- colour: a token name or #rrggbb
  type TEXT NOT NULL CHECK(type IN('open','waiting','done')),
  pos REAL NOT NULL, is_default INTEGER NOT NULL DEFAULT 0, retired INTEGER NOT NULL DEFAULT 0);
  -- exactly one default (new Tasks); at least one status of type done must exist

CREATE TABLE fields(                                -- the custom field library
  id INTEGER PRIMARY KEY, name TEXT NOT NULL,
  type TEXT NOT NULL CHECK(type IN('text','number','date','dropdown','multi','person')),
  options TEXT NOT NULL DEFAULT '[]',               -- JSON [{id,label,colour}] for dropdown/multi
  pos REAL NOT NULL, retired INTEGER NOT NULL DEFAULT 0);

-- ======================= projects =======================
CREATE TABLE projects(
  id INTEGER PRIMARY KEY, name TEXT NOT NULL, description TEXT NOT NULL DEFAULT '',
  visibility TEXT NOT NULL DEFAULT 'private' CHECK(visibility IN('team','private')),
  owner_id TEXT NOT NULL REFERENCES users(id),
  colour TEXT NOT NULL DEFAULT 'green',
  start_date TEXT,                                  -- used for template offsets
  archived INTEGER NOT NULL DEFAULT 0,
  folder_drive_id TEXT, folder_name TEXT, folder_url TEXT, folder_by TEXT,   -- Linked folder
  created_by TEXT, created_at TEXT NOT NULL, deleted_at TEXT);

CREATE TABLE project_collaborators(
  project_id INTEGER NOT NULL, user_id TEXT NOT NULL, added_by TEXT, added_at TEXT NOT NULL,
  PRIMARY KEY(project_id, user_id));

CREATE TABLE project_fields(                        -- which library fields a Project shows
  project_id INTEGER NOT NULL, field_id INTEGER NOT NULL, pos REAL NOT NULL, in_list INTEGER NOT NULL DEFAULT 1,
  PRIMARY KEY(project_id, field_id));

CREATE TABLE sections(
  id INTEGER PRIMARY KEY, project_id INTEGER NOT NULL, name TEXT NOT NULL, pos REAL NOT NULL);
CREATE INDEX sections_project ON sections(project_id, pos);

-- ======================= tasks =======================
CREATE TABLE tasks(
  id INTEGER PRIMARY KEY,
  title TEXT NOT NULL, description TEXT NOT NULL DEFAULT '',
  status_id INTEGER NOT NULL REFERENCES statuses(id),
  assignee_id TEXT, assigned_by TEXT,
  owner_id TEXT,                                    -- personal Tasks only (no Placement): equals assignee_id
  creator_id TEXT,
  start_date TEXT, due_date TEXT, is_milestone INTEGER NOT NULL DEFAULT 0,
  parent_id INTEGER, pos REAL NOT NULL DEFAULT 0,   -- position among siblings under the same parent
  recurrence TEXT,                                  -- JSON {every,unit,weekdays,mode:'on_done'|'schedule',next_on}
  recurred_to INTEGER,                              -- id of the copy made when this one was completed
  completed_at TEXT,
  created_at TEXT NOT NULL, updated_at TEXT NOT NULL, deleted_at TEXT);
CREATE INDEX tasks_parent ON tasks(parent_id);
CREATE INDEX tasks_assignee ON tasks(assignee_id) WHERE deleted_at IS NULL;
CREATE INDEX tasks_due ON tasks(due_date) WHERE deleted_at IS NULL;

CREATE TABLE placements(                            -- a Task's appearance in a Project
  task_id INTEGER NOT NULL, project_id INTEGER NOT NULL, section_id INTEGER NOT NULL, pos REAL NOT NULL,
  PRIMARY KEY(task_id, project_id));
CREATE INDEX placements_project ON placements(project_id, section_id, pos);

CREATE TABLE deps(                                  -- blocker blocks dependent
  blocker_id INTEGER NOT NULL, dependent_id INTEGER NOT NULL, PRIMARY KEY(blocker_id, dependent_id));
CREATE INDEX deps_dependent ON deps(dependent_id);

CREATE TABLE task_collaborators(task_id INTEGER NOT NULL, user_id TEXT NOT NULL, added_by TEXT, added_at TEXT NOT NULL, PRIMARY KEY(task_id,user_id));
CREATE TABLE followers(task_id INTEGER NOT NULL, user_id TEXT NOT NULL, auto INTEGER NOT NULL DEFAULT 0, PRIMARY KEY(task_id,user_id));

CREATE TABLE field_values(                          -- shared by every Placement of the Task
  task_id INTEGER NOT NULL, field_id INTEGER NOT NULL, value TEXT NOT NULL,   -- JSON scalar/array
  PRIMARY KEY(task_id, field_id));

-- ======================= conversation =======================
CREATE TABLE comments(
  id INTEGER PRIMARY KEY, task_id INTEGER NOT NULL, user_id TEXT NOT NULL,
  body TEXT NOT NULL,                               -- markdown subset; mentions as @[user:ID]
  at TEXT NOT NULL, edited_at TEXT, deleted_at TEXT);
CREATE INDEX comments_task ON comments(task_id, id);
CREATE TABLE comment_mentions(comment_id INTEGER NOT NULL, user_id TEXT NOT NULL, PRIMARY KEY(comment_id,user_id));

CREATE TABLE activity(                              -- the change half of the Timeline (loaded per Task)
  id INTEGER PRIMARY KEY, at TEXT NOT NULL,
  actor TEXT NOT NULL,                              -- user id | 'automation:<id>' | 'google' | 'system'
  task_id INTEGER, project_id INTEGER,
  kind TEXT NOT NULL, data TEXT NOT NULL DEFAULT '{}');
CREATE INDEX activity_task ON activity(task_id, id);

-- ======================= files and links =======================
CREATE TABLE attachments(
  id INTEGER PRIMARY KEY, task_id INTEGER NOT NULL, filename TEXT NOT NULL, size INTEGER NOT NULL, mime TEXT NOT NULL,
  stored TEXT NOT NULL,                             -- random file name under DATA_DIR/files
  user_id TEXT, at TEXT NOT NULL,
  removed_at TEXT, removed_by TEXT, removed_note TEXT);   -- Admin cleanup leaves a tombstone

CREATE TABLE linked_files(                          -- Google Drive files (metadata only)
  id INTEGER PRIMARY KEY, task_id INTEGER NOT NULL, drive_id TEXT NOT NULL, name TEXT NOT NULL,
  mime TEXT NOT NULL, url TEXT NOT NULL, icon_url TEXT, added_by TEXT, added_at TEXT NOT NULL,
  UNIQUE(task_id, drive_id));

CREATE TABLE linked_threads(                        -- Gmail threads (metadata and snippets only)
  id INTEGER PRIMARY KEY, task_id INTEGER NOT NULL, thread_id TEXT NOT NULL,
  attached_by TEXT NOT NULL,                        -- whose Google token syncs it
  subject TEXT NOT NULL DEFAULT '', participants TEXT NOT NULL DEFAULT '[]',   -- JSON [{name,email}]
  message_count INTEGER NOT NULL DEFAULT 0, last_message_at TEXT,
  snippets TEXT NOT NULL DEFAULT '[]',              -- JSON [{from,at,snippet}] (snippet at most 200 chars)
  history_id TEXT, url TEXT,
  state TEXT NOT NULL DEFAULT 'ok' CHECK(state IN('ok','paused','error')), state_detail TEXT NOT NULL DEFAULT '',
  added_at TEXT NOT NULL, synced_at TEXT,
  UNIQUE(task_id, thread_id));

-- ======================= Google connections (per User) =======================
CREATE TABLE google_accounts(
  user_id TEXT PRIMARY KEY, google_email TEXT NOT NULL,
  refresh_enc BLOB NOT NULL,                        -- AES-256-GCM(refresh token), key = BASANA_SECRET_KEY
  scopes TEXT NOT NULL, connected_at TEXT NOT NULL,
  state TEXT NOT NULL DEFAULT 'ok' CHECK(state IN('ok','broken')), state_detail TEXT NOT NULL DEFAULT '',
  gmail_history_id TEXT, last_sync_at TEXT);
CREATE TABLE gcal_calendars(user_id TEXT NOT NULL, cal_id TEXT NOT NULL, summary TEXT NOT NULL, colour TEXT, selected INTEGER NOT NULL DEFAULT 0, sync_token TEXT, PRIMARY KEY(user_id,cal_id));
CREATE TABLE gcal_events(
  user_id TEXT NOT NULL, cal_id TEXT NOT NULL, event_id TEXT NOT NULL, summary TEXT NOT NULL,
  start TEXT NOT NULL, end TEXT NOT NULL, all_day INTEGER NOT NULL DEFAULT 0, location TEXT, url TEXT,
  PRIMARY KEY(user_id,cal_id,event_id));           -- window: 30 days back to 120 days ahead

-- ======================= per-User views and preferences =======================
CREATE TABLE my_sections(id INTEGER PRIMARY KEY, user_id TEXT NOT NULL, name TEXT NOT NULL, pos REAL NOT NULL, is_inbox INTEGER NOT NULL DEFAULT 0);
CREATE TABLE my_slots(user_id TEXT NOT NULL, task_id INTEGER NOT NULL, my_section_id INTEGER NOT NULL, pos REAL NOT NULL, PRIMARY KEY(user_id,task_id));
CREATE TABLE stars(user_id TEXT NOT NULL, project_id INTEGER NOT NULL, PRIMARY KEY(user_id,project_id));
CREATE TABLE saved_filters(id INTEGER PRIMARY KEY, user_id TEXT NOT NULL, project_id INTEGER NOT NULL, name TEXT NOT NULL, spec TEXT NOT NULL);
CREATE TABLE dashboard_layouts(user_id TEXT PRIMARY KEY, json TEXT NOT NULL);   -- '' row = shared default
CREATE TABLE prefs(user_id TEXT NOT NULL, key TEXT NOT NULL, value TEXT NOT NULL, PRIMARY KEY(user_id,key));
  -- last Layout per Project, collapsed sidebar, list columns, etc.

-- ======================= automations =======================
CREATE TABLE automations(
  id INTEGER PRIMARY KEY, project_id INTEGER NOT NULL, name TEXT NOT NULL, enabled INTEGER NOT NULL DEFAULT 1,
  triggers TEXT NOT NULL, conditions TEXT NOT NULL DEFAULT 'null', actions TEXT NOT NULL,   -- JSON, see 09
  created_by TEXT, created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
  paused_reason TEXT, paused_at TEXT);
CREATE TABLE automation_runs(
  id INTEGER PRIMARY KEY, automation_id INTEGER NOT NULL, at TEXT NOT NULL, task_id INTEGER,
  trigger_key TEXT NOT NULL, chain_id TEXT, depth INTEGER NOT NULL DEFAULT 0,
  result TEXT NOT NULL CHECK(result IN('ok','skipped','failed','paused')), detail TEXT NOT NULL DEFAULT '');
CREATE INDEX runs_automation ON automation_runs(automation_id, id);
CREATE TABLE trigger_marks(automation_id INTEGER NOT NULL, task_id INTEGER NOT NULL, kind TEXT NOT NULL, day TEXT NOT NULL, PRIMARY KEY(automation_id,task_id,kind,day));   -- makes date triggers fire once
CREATE TABLE snippets(id INTEGER PRIMARY KEY, kind TEXT NOT NULL CHECK(kind IN('trigger','condition','action')), name TEXT NOT NULL, body TEXT NOT NULL, created_by TEXT, created_at TEXT NOT NULL);
CREATE TABLE library_automations(id INTEGER PRIMARY KEY, name TEXT NOT NULL, description TEXT NOT NULL DEFAULT '', body TEXT NOT NULL, created_by TEXT, created_at TEXT NOT NULL);
CREATE TABLE templates(id INTEGER PRIMARY KEY, name TEXT NOT NULL, description TEXT NOT NULL DEFAULT '', spec TEXT NOT NULL, created_by TEXT, created_at TEXT NOT NULL);   -- Project templates

-- ======================= notifications (as quote-register) =======================
CREATE TABLE notifications(
  id INTEGER PRIMARY KEY, user_id TEXT NOT NULL, task_id INTEGER, project_id INTEGER,
  kind TEXT NOT NULL, message TEXT NOT NULL, priority TEXT NOT NULL DEFAULT 'medium',
  at TEXT NOT NULL, read_at TEXT, ref TEXT, event_id TEXT);
CREATE INDEX notifications_user ON notifications(user_id, read_at);
CREATE UNIQUE INDEX notifications_ref ON notifications(user_id, ref) WHERE ref IS NOT NULL;
CREATE INDEX notifications_event ON notifications(event_id);
CREATE TABLE ct_outbox(id INTEGER PRIMARY KEY, event_id TEXT NOT NULL UNIQUE, kind TEXT NOT NULL DEFAULT 'notify',   -- notify | ack
  payload TEXT NOT NULL, attempts INTEGER NOT NULL DEFAULT 0, created INTEGER NOT NULL, next_at INTEGER NOT NULL);
CREATE TABLE ct_reads(event_id TEXT NOT NULL, user_id TEXT NOT NULL, name TEXT, at TEXT NOT NULL, PRIMARY KEY(event_id,user_id));
CREATE TABLE ct_ack_sent(user_id TEXT NOT NULL, key TEXT NOT NULL, at INTEGER NOT NULL, PRIMARY KEY(user_id,key));

-- ======================= sync infrastructure =======================
CREATE TABLE changes(
  rev    INTEGER PRIMARY KEY AUTOINCREMENT,
  entity TEXT NOT NULL,                             -- 'tasks', 'projects', ... (names in 04)
  key    TEXT NOT NULL,                             -- the row id as text (composite keys joined with ':')
  scope  TEXT NOT NULL DEFAULT '',                  -- '' = shared (filtered by visibility); else a user id (per-User entities)
  at     INTEGER NOT NULL);                         -- unix seconds, for pruning
CREATE INDEX changes_entity ON changes(entity, key);
CREATE TABLE cmd_log(client_id TEXT PRIMARY KEY, user_id TEXT NOT NULL, at INTEGER NOT NULL, rev INTEGER NOT NULL, response TEXT NOT NULL);   -- idempotency; pruned after 24 h
```

## 4. Record shapes sent to the browser

The browser never sees raw tables. It receives **entities**, flat JSON objects, each keyed by `id` (or a composite key). Fields that live in side tables are **embedded** to keep the number of entities and requests small. Details of how they travel are in [`04-sync-protocol.md`](04-sync-protocol.md).

| Entity | Key | Shape (abbreviated) | Embedded |
|---|---|---|---|
| `me` | `me` | `{id, name, access, admin, readonly}` | |
| `users` | id | `{id, name, email, role, access, active}` | |
| `statuses` | id | `{id, name, colour, type, pos, is_default, retired}` | |
| `fields` | id | `{id, name, type, options, pos, retired}` | |
| `settings` | `settings` | notification levels, limits, Google on/off, version | |
| `projects` | id | `{id, name, description, visibility, owner_id, colour, start_date, archived, folder:{id,name,url}, role}` | `collab:[userId]`, `fields:[{field_id,pos,in_list}]`, `role` is the receiving User's role: `owner`, `collab` or `none` |
| `sections` | id | `{id, project_id, name, pos}` | |
| `tasks` | id | `{id, title, description, status_id, assignee_id, owner_id, start_date, due_date, is_milestone, parent_id, pos, recurrence, completed_at, created_at, updated_at}` | `fields:{fieldId:value}`, `followers:[…]`, `collabs:[…]`, `blocked_by:[taskIds]` |
| `placements` | `task:project` | `{task_id, project_id, section_id, pos}` | |
| `comments` | id | `{id, task_id, user_id, body, at, edited_at}` (deleted ones are removed) | |
| `attachments` | id | `{id, task_id, filename, size, mime, user_id, at, removed}` | |
| `linked_files` | id | metadata row | |
| `linked_threads` | id | metadata row | |
| `automations` | id | `{id, project_id, name, enabled, triggers, conditions, actions, created_by, paused_reason, last_run}` | |
| `snippets` `library` `templates` | id | rows | |
| `my_sections` `my_slots` | id / `task` | own only | |
| `stars` `saved_filters` `prefs` `dashboard` | | own only | |
| `notifications` | id | own only | |
| `google` | `google` | own connection state `{connected, email, state, detail}`, calendars | |
| `gcal` | `cal:event` | own events only | |

Not in the bootstrap (loaded lazily): `activity` rows (per Task, fetched when its panel opens and then kept live on the stream), automation run history, the Trash list, attachment file contents, the Storage page data.

### Activity log (`audit`, migration 2)
`audit(id, at, actor, op, cat, task_id, project_id, label, detail, priv)`: one row per change, written by the command layer (`runOps`, `task.bulk`), by Automations and by file uploads (`audit.go`). `label` and `detail` hold the title or name as it was; `priv` records whether the task was personal or only in private projects at the time. Reads decide visibility per viewer (`auditVisible`): a live task or project is checked with the normal permission rules; a deleted one falls back to `priv`. Separate from `activity` (the per-task Timeline). Pruned after 400 days.

## 5. Rules the data must always satisfy

These are enforced in the command layer and verified by tests ([`15-testing.md`](15-testing.md)).

1. A Task's `status_id` always refers to a non-retired Status, except historical Tasks whose Status was retired (still displayed).
2. `completed_at` is set exactly when the Status type is done.
3. A Task with **no Placement** is personal: `owner_id = assignee_id`, non-null. A Task with at least one Placement has `owner_id = NULL`.
4. A Task's Assignee must be an editor who can see the Task (an editor `access`, active, and with access to one of its Projects or, for a personal Task, being its owner).
5. `deps` forms an acyclic graph. A Task cannot depend on itself or on its own descendant or ancestor in a way that creates a cycle through parents (a parent is not blocked by its own Subtask).
6. A Task cannot be moved to a done Status while any blocker is not done (TSK-10).
7. `parent_id` forms a forest (no cycles); a Subtask is deleted with its parent.
8. A Project has exactly one Owner who is an editor and active; Collaborators exclude the Owner.
9. A Section belongs to one Project; a Placement's Section belongs to the Placement's Project.
10. Every Section has `pos`; Placements in a Section have distinct `pos` after any command (rebalance if needed).
11. Statuses: exactly one `is_default`; at least one done type; a Status in use cannot be deleted, only retired.
12. Every visible change appends at least one `changes` row in the same transaction.
13. The first Status seeded is the default; seeds run only when the tables are empty.

## 6. Limits

| Item | Limit |
|---|---|
| Task title | 200 characters |
| Task description | 20,000 |
| Comment body | 10,000 |
| Project name | 100; description 2,000 |
| Section name | 60 |
| Status / field / option names | 40 |
| Subtasks | unlimited depth; 500 children per parent; 5,000 Tasks per Project (soft warning at 2,000) |
| Placements per Task | 20 |
| Followers / Task Collaborators | 50 each |
| Attachments | `MAX_UPLOAD_MB` each (default 25); 100 per Task |
| Linked files / threads | 50 each per Task |
| Automations per Project | 50; Triggers 10, Conditions 30, Actions 20 per Automation |
| Saved filters | 20 per User per Project |

## 7. Seeds (first run only)

- Statuses: **Not started** (open, default), **In progress** (open), **Waiting** (waiting), **Complicated** (open), **Done** (done).
- Field **Priority** (dropdown: Low, Medium, High).
- My Tasks Sections are created for each User on first sign-in: **Recently assigned** (`is_inbox`), **Today**, **Next**, **Later**.
- Notification levels: defaults in [`11-captains-tools-integration.md`](11-captains-tools-integration.md).
- No Projects, Tasks or Users are seeded. Users appear on their first sign-in (or from the staff list when Captain's Tools provides one).

## 8. Migration and deletion policy

- Migrations only append. Data-changing migrations must be tested on a database that already holds rows created before the migration.
- Trash purge removes the rows and the Attachment files, writes one `changes` row with `op = del`, and logs counts.
- Deleting a User never happens. Inactive Users stay in the table, shown as before; work they own is unaffected until an Admin reassigns it.
- Admin Attachment cleanup deletes the file, keeps the row with `removed_at`, `removed_by`, `removed_note` so the Task shows "File removed by an Admin".

### Project Notes (migration 3, v0.15.0)
`project_notes(id, project_id, title, body, category, pinned, author_id, created_at, updated_at, updated_by, deleted_at)`; `category` is one of General, Variation, Client request, Builder request, Reminder, Decision (checked in `cmd_notes.go`). Deletion is soft (`deleted_at`), purged with the Project. A note's files are `attachments` rows with `task_id = 0` and the new column `attachments.note_id`. Both sync as entities (`project_notes`, and `attachments` as before), filtered to Projects the User can see.
