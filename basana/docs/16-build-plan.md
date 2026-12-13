# 16. Build plan for v0.1.0

> v0.1.0 is meant to be **substantial and fully usable**: only minor changes and bug fixes should remain on the way to v1.0. It is built in work packages (WPs) that each leave the app running and testable. **Everything up to WP9 works without Google.** Google (WP10) comes last because it needs real credentials to test.
>
> A build session reads, in this order: `CLAUDE.md`, `CONTEXT.md`, `docs/README.md`, the ADRs, then the docs named by the WP. Deliverable of each session: a single zip of changed files (`basana_changes_vX.Y.Z.zip`, paths relative to the repo root; see `CLAUDE.md`), plus a short hand-off note listing acceptance checks demonstrated and any deviations (also recorded in `17-assumptions-and-open-items.md`).

## Work packages

| WP | Name | Main docs | Outcome |
|---|---|---|---|
| 0 | Skeleton and delivery | 02, 14 | Go module, Docker build, health, privilege drop, `README`, `.env.example`, empty shell page, version |
| 1 | Database and auth | 03, 11, 13 | Migrations, SSO login/logout, sessions, Users, open mode, headers, guards, standards vectors |
| 2 | Sync core | 04, 05 | Revisions, bootstrap, stream, delta, command pipeline, idempotency, access functions, leakage tests |
| 3 | Frontend core | 07, 12 | Shell, router, store, IndexedDB, bootstrap progress, components, sidebar, palette skeleton, service worker, PWA |
| 4 | Projects and Tasks (List) | 05, 06, 08 | Projects CRUD and membership, Sections, Tasks, List layout, Task panel basics, Statuses, fields |
| 5 | Board and My Tasks | 08 | Board with drag, My Tasks with Sections and slots, personal Tasks, Placements, bulk actions |
| 6 | Collaboration | 08, 11 | Comments and @-mentions, Followers, Task Collaborators, Dependencies, Subtasks tree, bell, notification pipeline to Captain's Tools, receipts and acks |
| 7 | Gantt and Dashboard | 08 | Timeline layout, Dashboard widgets, Calendar page shell, Overview |
| 8 | Automations | 09 | Engine, registry, editor, snippets, library, run history, scheduler, recurrence, due-date triggers |
| 9 | Admin, files, operations | 06, 08, 14 | Admin screens, Trash, Storage, uploads, backups, export, templates, About page, performance HUD, polish and perf pass |
| 10 | Google | 10 | OAuth, Picker, Drive links, Gmail thread sync, Calendar, CSP, polling manager |
| 11 | Hardening and release | 13, 15 | Full test pass, manual checklist, restore test, perf numbers, documentation sweep, release notes |

Each WP below lists scope, acceptance checks, and a **build prompt** (copy into a new session; always begin with "Read `basana/CLAUDE.md` first").

---

### WP0. Skeleton and delivery

**Scope.** `go.mod` (no requires), `main.go` (config, start-up log, healthcheck subcommand, privilege drop, graceful shutdown), `version.go`, `sqlite.go` (copy quote-register's cgo wrapper), static serving from `web/` via `embed` with in-memory gzip and ETag, `/api/health`, `/api/version` (stub), Dockerfile and compose as in 14, `.env.example`, `.dockerignore`, `.gitignore`, `README.md` skeleton, `CHANGELOG.md`, `_build-docker.ps1` adapted, icons in `web/img`, copy of the standards in `docs/standards/`.

**Accept.** `docker build` succeeds with the final image under 25 MB; container runs as 10001; `GET /api/health` → `{"ok":true}`; Docker reports healthy; data dir created and writable; the shell page shows the BAsana logo on the dark theme; start-up fails with a clear message for a malformed `SSO_SECRET`.

**Prompt.** "Read `basana/CLAUDE.md`, `docs/02-architecture.md` and `docs/14-operations.md`. Build WP0 from `docs/16-build-plan.md`: Go skeleton, SQLite wrapper copied from quote-register, Dockerfile, compose, health, privilege drop, embedded static shell, README and `.env.example`. Do not add features beyond WP0. Deliver `basana_changes_v0.1.0.zip` of changed files."

### WP1. Database and auth

**Scope.** `schema.go` with all migrations from `03-data-model.md`; seeds; `auth.go` (SSO login/logout, tokens, sessions, `next`, open mode, dev user); `access.go` skeleton (roles, Admin from env + table); middleware (security headers, CSRF header and Origin, rate limits, request logging); themed sign-in/error pages; users upsert; staff-list sync stub behind env; guard tests.

**Accept.** Standards vectors pass; bad tokens rejected without detail; cookie flags correct; viewer sessions flagged; logout revokes and closes; open mode works and is refused with https `APP_URL`; guard tests run in `go test`.

**Prompt.** "Read `CLAUDE.md`, `docs/03-data-model.md`, `docs/11-captains-tools-integration.md` (sections 1, 2, 7), `docs/13-security.md`, and quote-register's `auth.go`. Build WP1 per `docs/16-build-plan.md`."

### WP2. Sync core

**Scope.** `sync.go` (visibility predicates, bootstrap NDJSON, delta builder, changes writer with fan-out helpers), `hub.go` (SSE fan-out), `commands.go` (registry, `cid` idempotency, `/api/cmd`, `/api/cmds`, error codes, rate limit), `events.go` (domain events after commit), first command groups (`project.*`, `section.*`, `task.create/update/set_status`), `access.Check` for them, `cmd_log`, pruning, `reset`/`resync`.

**Accept.** Replay-equals-fresh and leakage tests pass with random sequences; a second browser (a Go test client) sees live changes; atomic multi-command; idempotent replay; viewer refused.

**Prompt.** "Read `CLAUDE.md`, `docs/04-sync-protocol.md`, `docs/05-api-reference.md` (sections 1 and 3.1 to 3.3), `docs/06-permissions.md`. Build WP2. Tests listed in `docs/15-testing.md` section 2 items 19 to 23 are part of the definition of done."

### WP3. Frontend core

**Scope.** `web/index.html`, CSS tokens and base styles, `js/main.js`, router (`history.pushState`, deep links, `?task=`), `lib/store.js` (entities, indexes, overlay, delta apply, subscribe), `lib/db.js` (IndexedDB per User), `lib/api.js` (commands with queue and retry, stream with reconnect), bootstrap progress screen, `ui/` components from 07 section 4 (`h`, `fill`, `icon`, toast, modal, confirmBox, promptBox, popover, dropdown, person picker, date picker, status pill, banner), sidebar and top bar, command palette (index and results), keyboard shortcuts and help overlay, connection dot, offline banner, service worker, manifest, installability, performance marks and HUD, `web/test.html` and `lib/` tests.

**Accept.** Warm start under budget with a seeded database; progress bar shows during first load; live updates visible on two tabs without refresh; palette opens in under 50 ms on 15,000 seeded Tasks; offline read-only works; no native dialogs (guard); Lighthouse-style PWA installable on https.

**Prompt.** "Read `CLAUDE.md`, `docs/07-ui-ux.md`, `docs/12-pwa-and-performance.md`, `docs/04-sync-protocol.md` sections 8 to 10, and quote-register's `web/` files (`ui.js`, `state.js`, `api.js`, `style.css`). Build WP3. Reuse and adapt quote-register's helpers; rename the API header to `basana`."

### WP4. Projects and Tasks (List)

**Scope.** Commands for projects (membership, visibility, transfer, archive, delete/restore, star), sections, tasks (all of 3.3 except deps/collab/follow), statuses and custom fields (Admin commands), `task.bulk`; Projects list, Project header and settings, filter bar with saved filters, List layout with inline edits, Subtask nesting UI, Task panel (fields, description, Status, Placements), Statuses and Fields admin pages, role-aware UI (viewer, non-member).

**Accept.** All of 06's matrix rows for these commands pass in the table test; a Private Project is invisible to non-members live; List supports nesting to unlimited depth; filters and saved filters work; description autosave; optimistic edits roll back on forced failure.

**Prompt.** "Read `CLAUDE.md`, `docs/05`, `06`, `08` (sections 1 to 4, 8, 9), `07` section 6. Build WP4."

### WP5. Board and My Tasks

**Scope.** Board layout with drag and drop (pointer, touch long press, keyboard), Section reorder, windowing; My Tasks (List and Board) with per-User Sections and slots, Recently assigned logic, personal Tasks, handover, filter chips; Placements (`task.place/unplace`) with warnings; multi-select bulk bar; FLIP animations.

**Accept.** Dragging is smooth with 500 cards; keyboard drag works; moving in My Tasks changes only the User's arrangement; a Task in two Projects shows in both and changes in both live; viewer cannot drag; mobile one-column snap.

**Prompt.** "Read `CLAUDE.md`, `docs/08` sections 3 and 6, `docs/07` sections 4, 5, 11. Build WP5."

### WP6. Collaboration

**Scope.** Comments and @-mentions (parser, popover, mention validation), Followers, Task Collaborators, Dependencies (commands, cycle checks, blocked Done flow, unblocked event), Subtask completion helper, activity rows and Timeline UI, notifications (bell, settings, outbox, sender loop, event catalogue 11 section 5.2, receipts endpoint, acks, status catch-up), Captain's Tools About checks and test notification.

**Accept.** Standards notification vectors and conformance script pass; every event type delivered at its level; reading in either place clears both; mention of a User who cannot see the Task offers Task Collaborator; Done is blocked with an explanation modal; Timeline updates live.

**Prompt.** "Read `CLAUDE.md`, `docs/11` (sections 5 and 6), `docs/05` sections 3.3 to 3.5, `docs/07` section 6 and 10, the notification standards. Build WP6."

### WP7. Gantt and Dashboard

**Scope.** Gantt per 08 section 5 (zoom levels, bars, milestones, summary brackets, drag move/resize/create, dependency arrows and creation, shift-dependants toast, unscheduled area, virtualisation, mobile read-only); Dashboard widgets with drag layout and per-User toggles, "Copy setup from a User"; Projects Overview tab; Calendar page and widget shells (empty state until Google).

**Accept.** 2,000 bars pan at 60 fps; dependency creation and cycle refusal; resizing updates dates via one command per release; Dashboard layout persists per User and syncs across devices.

**Prompt.** "Read `CLAUDE.md`, `docs/08` sections 5, 7, 9, 10, `docs/07`. Build WP7."

### WP8. Automations

**Scope.** `autoreg.go` full catalogue (09 section 7), validator, `autoengine.go` (queue, chain guard, rate pause, failure pause, transactions), `scheduler.go` (tick, daily due, catch-up, marks), recurrence, Snippets, Library with seeds, import with remap, run history endpoint, editor UI (generic form builder from registry JSON, nested groups, preview sentence, test panel, history, paused banners), `automation.*` and `snippet.*` commands.

**Accept.** All tests in `15` items 24 to 28; loops provably stopped and reported; paused Automation notifies; every catalogue entry runs from the editor without bespoke UI; adding a new Def in a test requires no UI change.

**Prompt.** "Read `CLAUDE.md`, `docs/09`, ADR-0008, `docs/08` section 11. Build WP8."

### WP9. Admin, files, operations

**Scope.** Admin pages (08 section 12), Trash, uploads and downloads, Storage page with cleanup, backups (nightly and on demand, download), export CSV/JSON, templates (save as/new from), Admin log, About page and checks, Settings page, performance HUD, empty/offline/error states pass, accessibility pass, final polish and animation tuning, README and docs updated.

**Accept.** Backup file opens and passes integrity; restore procedure works; Storage cleanup leaves tombstones; templates create a Project with relative dates and Automations; export opens in Excel; HUD numbers meet budgets.

**Prompt.** "Read `CLAUDE.md`, `docs/08` section 12 to 14, `docs/14`, `docs/13` sections 5 and 10. Build WP9."

### WP10. Google

**Scope.** Everything in `docs/10-google-integration.md`: OAuth, encrypted tokens, polling manager, Calendar sync and UI, Drive links with Picker modal and previews (verify thumbnail approach), Project folder, Gmail attach and sync, CSP extension, About checks, failure states, tests with a fake Google server.

**Accept.** The seven checks in `10` section 10 with real credentials; with Google unset the app is unchanged.

**Prompt.** "Read `CLAUDE.md`, `docs/10`, ADR-0006, ADR-0007, `docs/13` sections 6 and 7. Build WP10. Report whether Drive thumbnails render and which fallback was used."

### WP11. Hardening and release

**Scope.** Run the full test suite and manual checklist (15), fix defects, measure and record performance, test restore, documentation sweep against the code (every doc statement either true or recorded as a deviation in 17), `CHANGELOG.md` and release notes, standards conformance record `docs/standards-conformance.md`, release steps (14 section 7).

**Accept.** Release checklist all ticked; budgets met; deviations listed.

**Prompt.** "Read `CLAUDE.md`, `docs/15`, `docs/17`, `docs/14` section 7. Perform WP11: run everything, fix, and report."

---

## Sequencing notes

- WP0 to WP3 are the foundation and must be done in order. WP4 onward may be reordered only where dependencies in the table allow (WP5 needs WP4; WP6 needs WP4; WP7 needs WP4 and Dependencies from WP6; WP8 needs WP4 and WP6; WP10 needs WP9's About page checks).
- A single build session may do several WPs. Because v0.1.0 should be substantial, the expectation is that all of WP0 to WP9 land in v0.1.0 and WP10 in the same release if credentials are ready, otherwise in v0.1.1.
- Every WP ends with the app building and `go test ./...` green; never leave the tree half-working between sessions.
- If a doc is unclear or wrong, make a reasonable choice, record it in `17-assumptions-and-open-items.md`, and tell the user in the hand-off note. Do not silently diverge.
