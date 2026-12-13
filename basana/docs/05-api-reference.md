# 05. API reference

> HTTP endpoints and the command catalogue. Sync mechanics are in [`04-sync-protocol.md`](04-sync-protocol.md); who may do what is in [`06-permissions.md`](06-permissions.md). All JSON, UTF-8. Errors use the shape and codes in 04 section 9.

## 1. Conventions

- Cookie `basana_session` (HttpOnly, SameSite=Lax, Secure when `APP_URL` is https).
- State-changing requests need header `X-Requested-With: basana`.
- Commands are the only way the browser changes data. Plain endpoints below are for sign-in, files, health and integrations.
- Rate limit: 20 commands/second/User sustained (burst 60); 429 with `Retry-After`.
- Request body limit: 1 MB for commands, `MAX_UPLOAD_MB` for uploads.

## 2. Plain endpoints

| Method + path | Auth | Purpose |
|---|---|---|
| `GET /` and static paths | session (public allow-list in 11 section 2: logos, icons, manifest, `sw.js`, health) | `index.html` with injected modulepreload links, JS/CSS/fonts. Without a session: themed 401 sign-in page only |
| `GET /api/health` | none | `{"ok":true}` and nothing else (baseline 8), for HEALTHCHECK and Dockhand |
| `GET /api/version` | session | `{"version":"0.1.0","commit":"abc1234","built":"…","rev":18273}` (shown in Admin → About and the footer) |
| `POST /sso` | token | Captain's Tools SSO login (form post `token`, optional `next`); sets cookie; redirects to safe `next` or `/` |
| `POST /sso/logout` | signed token | Revoke that User's sessions (Captain's Tools logout) |
| `GET /api/me` | session | `me` entity (used on start to decide signed-in vs signed-out page) |
| `GET /api/bootstrap` | session | NDJSON snapshot (04 section 4) |
| `GET /api/stream?since=N` | session | SSE (04 section 7) |
| `GET /api/delta?since=N` | session | Delta once as JSON |
| `POST /api/cmd` / `POST /api/cmds` | session | Commands |
| `GET /api/audit?cat=&op=&user=&from=&to=&q=&before=ID&limit=100` | session | The global Activity log `{rows:[{id,at,actor,op,cat,redacted,label?,detail?,task_id?,project_id?}],more,next}`, newest first. `from`/`to` are ISO instants; `user=automation` means all Automations. Rows about things the caller can't open come back with `redacted:true` and no label, detail or ids; `q` only matches visible rows |
| `GET /api/activity?task=ID` | session | Timeline change rows `[{id,at,actor,kind,data}]`, newest last, `?before=ID&limit=100` |
| `GET /api/runs?automation=ID` | session | Automation run history (last 50) |
| `POST /api/upload?task=ID` | session, editor | Multipart file upload; returns attachment entity; writes `changes` |
| `GET /files/{attachmentId}/{filename}` | session, can see Task | Download (`Content-Disposition: attachment`), or show in the browser with `?inline=1` (type chosen by the server from the file extension) |
| `GET /api/trash` | session | The User's own trashed Projects and Tasks (Admin: all) |
| `GET /api/export?project=ID&format=csv|json` | session, can see Project | Project export (editors and viewers) |
| `GET /api/search/remote` | | **Not present.** Search is local (ADR-0003) |
| `POST /ct/receipt` | signed (Captain's Tools) | Read receipts per standards 14.10 |
| `GET /ct/status` | signed | Optional status query per standards 14.10 |
| `GET /google/connect` | session, editor | Starts OAuth (same-tab redirect to Google) |
| `GET /google/callback` | session | OAuth callback; stores encrypted refresh token; redirects to `/?google=connected` |
| `POST /google/disconnect` | session | Revoke and delete the User's Google connection |
| `GET /google/picker-token` | session, editor | Short-lived access token plus API key and project number for the Picker |
| `GET /api/gmail/threads?q=…` | session, editor, Google connected | Search the User's own Gmail for the attach dialog (returns id, subject, participants, last date, snippet) |
| `GET /api/admin/storage` | admin | Storage page data |
| `POST /api/admin/backup` | admin | Run a backup now |
| `GET /api/admin/backups` | admin | List backups; `GET /api/admin/backups/{name}` downloads one |

Everything else that mutates data (including Admin actions like Status editing and Attachment cleanup) is a command.

## 3. Command catalogue

Arguments are JSON objects. `id` always means the target's id. Optional arguments are marked `?`. Every command returns `{ok, rev, result?}`. "Perm" refers to the roles in [`06-permissions.md`](06-permissions.md): **E** editor, **V** viewer (blocked), **C** collaborator or Owner of the Project (or a Team project, see 06), **O** Owner, **A** Admin.

### 3.1 Projects

| op | args | result | Perm / notes |
|---|---|---|---|
| `project.create` | `{name, description?, visibility?, colour?, template_id?, start_date?}` | `{id}` | E. Creator becomes Owner. Template instantiation copies Sections, Tasks (relative dates), fields, Automations |
| `project.update` | `{id, patch:{name,description,colour,start_date}}` | | C (Team) / C (Private) |
| `project.set_visibility` | `{id, visibility}` | | O |
| `project.add_collaborator` / `remove_collaborator` | `{id, user_id}` | | O (see 06 for Team project rule) |
| `project.transfer_owner` | `{id, user_id}` | | O; new Owner must be an editor |
| `project.reassign_owner` | `{id, user_id}` | | A, only if the Owner is inactive or lost editor access (orphan rescue) |
| `project.archive` / `unarchive` | `{id}` | | O |
| `project.delete` / `restore` | `{id}` | | O (restore from Trash); Admin can restore any |
| `project.star` / `unstar` | `{id}` | | any signed-in User (viewers included, personal pref) |
| `project.link_folder` / `unlink_folder` | `{id, drive_id, name, url}` / `{id}` | | C; metadata only |
| `project.set_fields` | `{id, fields:[{field_id,in_list}]}` | | C |
| `project.save_as_template` | `{id, name, description?}` | `{template_id}` | O |

### 3.2 Sections

| op | args | Perm |
|---|---|---|
| `section.create` | `{project_id, name, before?}` | C |
| `section.rename` | `{id, name}` | C |
| `section.move` | `{id, before?, after?}` | C |
| `section.delete` | `{id, move_to?}`; if it has Tasks, `move_to` section id is required | C |
| `note.create` | `{project_id, title, body?, category?, pinned?}` | C |
| `note.update` | `{id, patch:{title?, body?, category?, pinned?}}` | C |
| `note.delete` / `note.restore` | `{id}` (soft delete and its Undo) | C |

### 3.3 Tasks

| op | args | result | Perm / notes |
|---|---|---|---|
| `task.create` | `{title, project_id?, section_id?, parent_id?, status_id?, assignee_id?, start_date?, due_date?, description?, before?|after?}` | `{id}` | E. With `project_id` it creates a Placement (C of that Project, or any E for Team); without it, a personal Task owned by the assignee (default: the creator) |
| `task.update` | `{id, patch:{title,description,start_date,due_date,is_milestone,recurrence}}` | | E who can see + (C or Task Collaborator or Assignee or any E for Team) per 06 |
| `task.set_status` | `{id, status_id, complete_subtasks?}` | | same as update. `blocked` error if open blockers when moving to done. `complete_subtasks` true marks open Subtasks done too |
| `task.assign` | `{id, user_id|null}` | | same; user must be an editor who can see the Task |
| `task.set_field` | `{id, field_id, value|null}` | | same |
| `task.move` | `{id, project_id, section_id, before?, after?}` | | C of the Project (reorders and re-sections a Placement) |
| `task.reparent` | `{id, parent_id|null, before?, after?}` | | cycle checks; may convert between top-level and Subtask |
| `task.place` | `{id, project_id, section_id?}` | | adds a Placement; warns (client) when it changes visibility; C of target Project |
| `task.unplace` | `{id, project_id}` | | removes a Placement; removing the last makes the Task personal, owner = Assignee or acting User |
| `task.duplicate` | `{id, with_subtasks?}` | `{id}` | |
| `task.delete` / `restore` | `{id}` | | to Trash |
| `task.add_dep` / `remove_dep` | `{blocker_id, dependent_id}` | | `cycle` error on loops |
| `task.follow` / `unfollow` | `{id, user_id?}` | | self always; others by C |
| `task.add_collab` / `remove_collab` | `{id, user_id}` | | Assignee/Owner of the personal Task, or C |
| `task.bulk` | `{ids:[…], op, args}` | | Wraps a single task op across many Tasks atomically; used by multi-select |

### 3.4 Comments

| op | args | Perm |
|---|---|---|
| `comment.add` | `{task_id, body}` | E who can see the Task. Mentions `@[user:ID]` must be Users who can see the Task, otherwise the command returns `invalid` with the names |
| `comment.edit` | `{id, body}` | author only |
| `comment.delete` | `{id}` | author, or C of the Task's Project, or A |

### 3.5 Files and links

| op | args | Perm |
|---|---|---|
| `attachment.delete` | `{id}` | uploader, C, A |
| `attachment.admin_remove` | `{id, note?}` | A (cleanup, leaves tombstone) |
| `link.add_file` | `{task_id or note_id, drive_id, name, mime, url, icon_url?}` | E who can edit the Task, or write the Project's notes |
| `link.remove_file` | `{id}` | same |
| `link.attach_thread` | `{task_id or note_id, thread_id}` | E (as above) with Google connected; server fetches metadata with that User's token |
| `link.detach_thread` | `{id}` | same |
| `link.refresh_thread` | `{id}` | same; forces a sync |

### 3.6 Automations (Project scope)

| op | args | Perm |
|---|---|---|
| `automation.create` | `{project_id, name, triggers, conditions?, actions}` | C |
| `automation.update` | `{id, patch}` | C |
| `automation.set_enabled` | `{id, enabled}` | C (re-enabling clears `paused_reason`) |
| `automation.delete` | `{id}` | C |
| `automation.import` | `{project_id, from_automation_id? | library_id?}` | C of target; for `from_automation_id`, C of the source Project |
| `automation.test` | `{id, task_id}` | C; dry run, returns what would happen, changes nothing |
| `snippet.save` | `{kind, name, body}` / `snippet.update` / `snippet.delete` | E (any E may save; owner or A edits and deletes) |
| `library.publish` | `{automation_id, name, description?}` | C |
| `library.update` / `library.delete` | | publisher or A |

### 3.7 Per-User and personal

| op | args | Perm |
|---|---|---|
| `mysection.create` / `rename` / `move` / `delete` | | any signed-in User (own) |
| `myslot.set` | `{task_id, my_section_id, before?, after?}` | own |
| `filter.save` / `delete` | `{project_id, name, spec}` | own |
| `pref.set` | `{key, value}` | own (viewers allowed) |
| `dashboard.save` | `{layout}` | own (viewers allowed) |
| `dashboard.copy_from` | `{user_id}` | E; copies dashboard layout, My Tasks Sections and saved filters from that User (onboarding) |
| `notification.read` | `{ids|all}` | own; also queues acknowledgement to Captain's Tools |
| `notification.settings` | `{levels:{type:level}}` | own |
| `google.select_calendars` | `{cal_ids:[…]}` | own |

### 3.8 Admin

| op | args | Perm |
|---|---|---|
| `admin.add` / `admin.remove` | `{user_id}` | A (cannot remove env-configured admins; cannot remove the last) |
| `status.create` / `update` / `move` / `retire` | `{name, colour, type}` ... | A |
| `status.set_default` | `{id}` | A |
| `field.create` / `update` / `move` / `retire` | | A |
| `template.update` / `delete` | | creator or A |
| `settings.set` | `{key, value}` for automation limits, trash days display, default dashboard | A |
| `user.set_active` | `{user_id, active}` | A |
| `trash.purge` | `{kind,id}` (purge now) | A |

## 4. Error details by op (selected)

- `task.set_status` to done with open blockers: `blocked`, `detail:{blockers:[{id,title,status}]}`.
- `task.set_status` on a Task with open Subtasks: succeeds; the client first showed the "Mark all subtasks complete?" modal and passed `complete_subtasks`.
- `task.assign` to a viewer or a User who cannot see the Task: `invalid`, `detail:{field:"user_id"}`.
- `project.add_collaborator` of a viewer: `invalid`.
- `task.place` into a Private Project the caller does not control: `forbidden`.
- `comment.add` with a mention of a User who cannot see the Task: `invalid`, `detail:{cannot_see:[ids]}`; the client offers "Add as Task Collaborator?" for editors who may.

## 5. Versioning

`GET /api/version` reports `version`. The protocol version is `schema` in the bootstrap `meta` and the SW cache name. A breaking protocol change increments `schema`; clients with an older cache reset automatically. Command names and error codes are never repurposed.
