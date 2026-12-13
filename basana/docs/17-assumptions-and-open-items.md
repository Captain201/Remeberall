# 17. Assumptions and open items

> Everything below was **assumed** rather than confirmed during the design discussion, or depends on something outside BAsana. Review these before or during the build. When one is decided, edit its line (keep the history) and update the relevant doc.

## A. Assumed defaults (change if wrong)

| # | Assumption | Where |
|---|---|---|
| A1 | Default Statuses: Not started, In progress, Waiting, Complicated, Done | 03 section 7 |
| A2 | My Tasks default Sections: Recently assigned, Today, Next, Later | 03, 08 |
| A3 | A Team project is editable by **every** editor (Tasks, comments); only structure needs membership | 06 note 1 |
| A4 | Board columns are Sections (not Statuses), like Asana | 08 section 3 |
| A5 | Recurrence is "on done" by default, with an optional schedule mode | 03, 05 |
| A6 | Trash 30 days; `changes` 90 days; nightly backup at 02:00 keep 14; run history last 50 | 14 |
| A7 | Upload limit 25 MB, 100 files per Task, no antivirus scan | 13 |
| A8 | Notification levels per event type as listed | 11 section 5.2 |
| A9 | Private Project notifications to Captain's Tools omit titles by default (switch per Project) | 11 section 5.3 |
| A10 | Task titles of Private Tasks in notifications are visible to Captain's Tools Admins when the switch is on | 11 section 5.3 |
| A11 | Gantt: whole-day granularity, no automatic rescheduling (only a "shift dependants" offer) | 08 section 5 |
| A12 | Dependencies are finish-to-start only | 08, 09 |
| A13 | Local IndexedDB cache is unencrypted (user said do not block on security) | 12 section 6 |
| A14 | Dashboard widgets list and the Workload widget | 08 section 7 |
| A15 | Automations "wait" action, schedule triggers' "For each" caps (200/run) | 09 |
| A16 | Calendar window: 30 days back, 120 days ahead; primary calendar selected by default | 10 section 5, 7 |
| A17 | Mentions of a User who cannot see the Task are refused with an offer to add as Task Collaborator | 05, 07 |
| A18 | Open mode (no SSO) allowed on http only, one Local user as Admin | 11 section 1 |
| A19 | Names unique per Project for Sections and Automations | 08, 09 |
| A20 | Brisbane time zone and Monday week start everywhere | 07, 08 |
| A21 | Export is Project CSV/JSON only; no import from Asana (user: start fresh) | 05 |
| A22 | Image size target under 25 MB; JS+CSS under 250 KB gzip | 12, 16 |
| A23 | Seed library Automations (six examples) shipped on first run | 09 section 11 |

## B. Needs confirmation with Captain's Tools or Google

| # | Item | Why it matters |
|---|---|---|
| B1 | **Staff list endpoint** `GET {CT_URL}/api/staff` shape does not exist in the standards set. BAsana falls back to Users appearing on first sign-in | Assigning and mentioning people who have not yet signed in |
| B2 | Deep links (`next`) are "proposed, not yet implemented" in Captain's Tools. Until they are, Open from a notification lands on `/` | Notification deep links |
| B3 | Captain's Tools Admin must register app id `basana`, set the cap (start low, raise), and later switch **Read receipts** on | Notifications and read sync |
| B4 | Whether Captain's Tools logs notification titles visibly to its Admins (A10) | Privacy of Private Tasks |
| B5 | Roles to access mapping: BAsana trusts the `access` claim only | Permissions |
| B6 | Google Cloud project, Internal consent screen, OAuth client, Picker API key (steps in 10) must be created by a Workspace admin | WP10 |
| B7 | A real HTTPS hostname for BAsana (internal DNS plus certificate) is required for Google OAuth and PWA install | WP10, PWA |
| B8 | Whether Drive thumbnails fetched with the viewer's token render in the browser; fallback is the file-type icon | 10 section 6 |
| B9 | Dockhand first deployment: container must exist once before `_build-docker.ps1` can redeploy | 14 section 3 |

## C. Decisions deferred by the user or out of scope for v0.1.0

- Calendar write-back, Tasks appearing in Google Calendar, shared calendar sync, email sending, creating Drive folders or files (user: not needed).
- Webhook-based Google sync (polling first; jobs are shaped so a webhook can call them later, ADR-0007).
- A BAsana-built Drive browser (only if the Picker proves unsuitable).
- Automation `wait` action and time-based delays.
- Asana-style rules for "approvals", forms, portfolios, goals, workload management, time tracking, proforma invoicing.
- Importing from Asana (start fresh).
- Encrypting the local cache; push notifications on mobile (Captain's Tools handles alerts).
- Full automatic Gantt scheduling and critical path.
- Per-field permissions, guest users outside the Workspace.
- Restoring a single Project from backup.
- Languages other than English.

## D. Risks to watch

| Risk | Mitigation |
|---|---|
| Visibility leaks through the sync layer | Leakage tests (15 items 19 to 21), one predicate set, review of every fan-out |
| Browser-first complexity (optimistic overlay, conflicts) | Small protocol (04), idempotent commands, replay-equals-fresh test |
| SQLite single writer under many Automations | Short transactions, one worker for Automations, WAL |
| Gantt and Board performance on mobile | Virtualisation, budgets, perf HUD |
| Google verification or policy changes | Internal consent screen, read-only scopes, features optional |
| Scope: v0.1.0 is large | Work packages (16), each leaves a working app; Google last |
| Standards drift | Standards copied unmodified; conformance record in the repo |

## E. Deviation log (build sessions append here)

Format: `date, WP, what differs from the docs, why, who decided`.

2026-11-13, WP1 to WP11 (v0.1.0 build). Differences from the docs, all decided by the builder under the "run to completion" instruction; revisit any in v0.2:

1. No embedded web fonts; the UI uses the system font stack (keeps the binary small, no font licensing).
2. Bootstrap is built in memory and streamed as NDJSON rather than written to a temp file.
3. Task activity is loaded lazily when a Task panel opens, not in bootstrap.
4. Trash is listed through `GET /api/trash`, not synced rows.
5. Task collaborators gain visibility of that Task even in a private Project.
6. Automations imported from the library start disabled.
7. No "updated more than N days ago" condition.
8. Extra command `notification.opened` records a bell click for read receipts.
9. `link.attach_thread` and `link.detach_thread` make no network call inside the transaction; refresh happens in the Google loop or via `link.refresh_thread`.
10. Schedule-mode recurrence and schedule triggers run on a 10-minute scheduler tick.
11. The overdue window for "overdue" triggers is 3 days.
12. `foreach` is capped at 200 Tasks per run.
13. No `wait` action.
14. Dashboard customise uses up/down buttons rather than drag.
15. Keyboard-driven drag is not implemented; every move has a menu equivalent (Move to section, Reparent).
16. The frontend re-renders whole views on store change (deferred while an input has focus) instead of keyed patching; fine at the 5,000-Task target, revisit if profiling says otherwise.
17. The Docker image build was not run in the build sandbox (no daemon); `go build` and `go test` were. Run `_build-docker.ps1` or `docker compose up --build` and report any failure.

2026-12-07, v0.13.0 (Company Timeline). The page lists only Tasks that have a date and sit in a live (not archived) Project; personal Tasks are left out. The Tasks group is flat, so a dated Subtask is its own row. Decided by the owner (flat list, hide completed, editable).

2026-12-08, v0.14.0. (1) Admins get the Owner/Collaborator Project rights on Team projects only; Private projects stay closed to them, as docs/06 says. Their changes are in the Activity log but not the admin log. (2) Undo is built in the browser: `cmd()` in `store.js` works out the reversing command(s) from the local copy of the data before sending, and offers them for 5 seconds. It only covers changes that have a reverse (see `UNDO` in `store.js`); a plain reorder inside one Section, and hard deletes of Sections, Comments and Automations, have none. Undoing sends ordinary commands, so it respects permissions and shows up in Activity. Decided by the owner.

2026-12-09, v0.15.0. (1) Notes are written by members only (Owner, Collaborators, Admins on Team Projects), read by everyone who can see the Project; owner's choice. A note's files reuse the `attachments` table (`task_id` 0, `note_id` set) and `/api/upload?note=ID`, so the existing size limit, viewer and removal rules apply; they are not counted in the per-Project storage report. (2) Sort by is view-only and per person (a `sort_<projectId>` preference), never the stored order; "Last activity" is the later of the Task's `updated_at` and its newest comment, since dependency edits and similar do not bump `updated_at`. (3) The Vibe Timeline hides Projects with no dated Milestones and does not allow dragging Milestones. (4) "Add blocking" reuses `task.add_dep` the other way round, so it needs edit rights on the other Task.

v0.17.0. Drive links and email threads on Notes reuse `linked_files` and `linked_threads` (`task_id` 0, `note_id` set); both tables are rebuilt by migration 4 so their uniqueness is per note. A new reply on a note's thread updates the card but notifies no one. Note links are not listed in Home or the task-based browse lists.
