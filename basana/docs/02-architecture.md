# 02. Architecture

> Read [`01-product-spec.md`](01-product-spec.md) first. This document says how the pieces fit; the data model, protocol and API have their own documents.

## 1. Shape of the system

```
 Browser (installed PWA or tab)                             Captain's Tools
 ┌────────────────────────────────────┐                     (sign-in, notifications)
 │ UI (vanilla ES modules, no build)  │   POST /sso            ▲        │ POST /ct/receipt
 │ Store: memory + IndexedDB cache    │ ◄─────────────────────┘        ▼
 │ Service worker (app shell only)    │
 └──────────────┬─────────────────────┘                     ┌───────────────────────────┐
   GET /        │  GET /api/bootstrap  (first load)          │ BAsana (one Go binary)    │
   static files │  GET /api/stream     (live deltas, SSE)    │  HTTP server              │
                │  POST /api/cmd       (checked writes)      │  SQLite (./data)          │
                ▼                                            │  Hub (per-User streams)   │
        Nginx Proxy Manager (HTTPS) ───────────────────────► │  Automation engine        │
                                                             │  Scheduler                │
                                                             │  Notification outbox ───► Captain's Tools
                                                             │  Google pollers ────────► Google APIs
                                                             └───────────────────────────┘
```

- **One process, one container, one SQLite file.** No other services.
- **The browser holds the data** (ADR-0003). The server is the source of truth, the permission gate, and the only place anything runs while no browser is open.
- **Outbound only.** BAsana calls Captain's Tools and Google. Captain's Tools calls BAsana only for `POST /sso`, `POST /sso/logout` and `POST /ct/receipt`. Nothing is published to the internet.

## 2. Technology (ADR-0001)

| Layer | Choice |
|---|---|
| Language | Go 1.24, standard library only (zero third-party modules) |
| Database | SQLite via the `sqlite.go` cgo wrapper copied from quote-register, linked statically against Alpine's `sqlite-static`. One connection behind a mutex |
| Frontend | Hand-written HTML, CSS, ES-module JavaScript, embedded in the binary with `embed`. No framework, no bundler, no transpiler |
| Live updates | Server-Sent Events |
| Client storage | IndexedDB (data), Cache Storage (app shell via service worker) |
| Image | Multi-stage: `golang:1.24-alpine` builder, final `scratch` with the binary and CA certificates. Time zone data is embedded in the binary (`time/tzdata`) |
| Process user | Starts as root only to fix `./data` ownership, then drops to uid/gid 10001 before opening the database or any listener (section 7) |

## 3. Repository layout

```
<repo root>
├─ _changes/            versioned change zips (paths mirror the repo, for copy and paste)
├─ _docker-build/       image .tar files and their dated backups (git-ignored)
├─ _test-files/         scratch files for testing (probably unused here)
├─ _Build.bat           existing launcher for the PowerShell script
├─ _build-docker.ps1    build, send, redeploy (image name basana)
├─ .gitignore
└─ basana/              all source; this is the Docker build context
   ├─ CLAUDE.md         rules for build sessions (read first)
   ├─ CONTEXT.md        glossary
   ├─ README.md
   ├─ Dockerfile  docker-compose.yml  .env.example  .dockerignore  .gitignore
   ├─ go.mod            (module basana, no requirements)
   ├─ *.go              server (flat package main, see section 4)
   ├─ web/              embedded frontend (section 5)
   ├─ tests/            node tests for pure client logic
   └─ docs/             this documentation; docs/adr/; docs/standards/ (unmodified copy of set 1.2)
```

## 4. Server code layout (flat `package main`)

Flat like quote-register: one directory, files named by area, no internal packages. Keep every file under about 800 lines; split by area when it grows.

| File | Responsibility |
|---|---|
| `main.go` | `Config` from env (fail fast on bad values), `Server`, start-up order, routes, `api()` / `raw()` wrappers, `securityHeaders`, graceful shutdown, `healthcheck` subcommand, privilege drop |
| `version.go` | `const Version`; `commit` and `buildTime` set by `-ldflags` |
| `sqlite.go` | cgo SQLite wrapper (copied, unchanged): `Conn`, `DB`, `Tx`, `Row` |
| `schema.go` | `migrations` slice, `migrate()` (data model in [`03-data-model.md`](03-data-model.md)) |
| `auth.go` | SSO token verify, `POST /sso`, `POST /sso/logout`, sessions, `User`, `access` mapping, `mktoken` dev command (copied from quote-register, adapted) |
| `access.go` | The authorisation helper: `can(u, capability, target)`, visibility sets (`visibleProjects`, `visibleTask`), orphan rules ([`06-permissions.md`](06-permissions.md)) |
| `sync.go` | Revision log, `GET /api/bootstrap`, delta building, per-User filtering, `GET /api/stream` |
| `hub.go` | Subscriptions, fan-out after commit |
| `commands.go` | `POST /api/cmd`: decode, idempotency (`cmd_log`), dispatch table, transaction, response |
| `cmd_project.go` `cmd_task.go` `cmd_comment.go` `cmd_people.go` `cmd_settings.go` | Command handlers by domain (op names in [`05-api-reference.md`](05-api-reference.md)) |
| `events.go` | Domain event bus: commands emit events (task created, status changed, …) consumed by Automations and notifications |
| `autoreg.go` `autoengine.go` `automations.go` | Trigger/Condition/Action registry, the engine, CRUD, snippets, library ([`09-automations.md`](09-automations.md)) |
| `scheduler.go` | One-minute ticker: due-date triggers, schedule triggers, recurring Tasks, trash purge, backup, token refresh sweeps |
| `notify.go` `ctpush.go` `receipts.go` | Bell entries, per-type levels, outbox to Captain's Tools, `POST /ct/receipt`, acks, status queries ([`11-captains-tools-integration.md`](11-captains-tools-integration.md)) |
| `files.go` `storage.go` | Attachment upload/serve, Admin Storage page API |
| `export.go` `templates.go` `recurring.go` | Project export, Project templates, recurrence |
| `google.go` `gcrypto.go` | OAuth, token store (AES-256-GCM), REST client with refresh |
| `gmail.go` `gdrive.go` `gcal.go` `gsync.go` | Gmail threads, Drive metadata, Calendar cache, polling jobs ([`10-google-integration.md`](10-google-integration.md)) |
| `backup.go` | Nightly SQLite backup and retention |
| `seed.go` | First-run defaults (Statuses, Priority field, notification levels) |
| `*_test.go` | Tests ([`15-testing.md`](15-testing.md)) |

### Conventions

- **Errors:** `errf(status, code, format, ...)` returns an `*apiErr` with a stable machine `code`; handlers never leak internals. Unexpected errors log detail and return `500 internal`.
- **Transactions:** every command runs in one `db.Tx`. The revision log row is written in the same transaction as the data (see [`04-sync-protocol.md`](04-sync-protocol.md)).
- **After commit:** `hub.Publish(rev)` wakes subscribers; the events emitted during the command are then handed to the engine and notification code **after** the transaction has committed and in a separate transaction.
- **No globals** except `Version`, `commit`, `buildTime`. Everything hangs off `*Server`.
- **Time:** store UTC RFC 3339 for timestamps, `YYYY-MM-DD` strings for dates. `s.now()` is injectable for tests. "Today" is always computed in `TZ`.
- **IDs:** integer row ids for data; text ids for Users (the Captain's Tools `sub`). Never reuse.
- **Logging:** one line per event, bracketed component (`[sso]`, `[sync]`, `[auto]`, `[notify]`, `[google]`, `[sched]`, `[backup]`). Never log tokens, cookies, secrets, email bodies, or Comment text.

## 5. Frontend layout (`web/`)

```
web/
├─ index.html            template: the server fills in <link rel=modulepreload> and the version
├─ login.html            signed-out page (themed, 401)
├─ manifest.webmanifest  PWA manifest
├─ sw.js                 service worker (app shell only; never caches /api)
├─ css/app.css           tokens + components + layouts (split into css/*.css imported by app.css if it grows)
├─ fonts/                Inter, Oswald (woff2, as in quote-register)
├─ img/                  icons and logos (see section 8)
└─ js/
   ├─ main.js            boot: auth check, load cache, show progress, start router
   ├─ store.js           in-memory indexes, IndexedDB cache, applying deltas, optimistic overlay
   ├─ sync.js            bootstrap reader, SSE client, reconnect, command sender
   ├─ api.js             fetch helpers (copied from quote-register, X-Requested-With: basana)
   ├─ router.js          hash router, deep links, layers
   ├─ ui.js              h(), fill(), keyed list patching, formatting, toasts
   ├─ icons.js           inline SVG icon set
   ├─ kit/               modal.js popover.js menu.js select.js datepicker.js peoplepicker.js dnd.js virtual.js markdown.js
   ├─ shell.js           sidebar, top bar, bell, mobile tab bar
   ├─ palette.js         Ctrl/Cmd+K
   ├─ search.js          in-memory index
   ├─ pages/             dashboard.js mytasks.js project.js settings.js library.js storage.js admin.js
   ├─ layouts/           board.js list.js gantt.js
   ├─ panel/             task.js (slide-over), fields.js, subtasks.js, timeline.js, links.js
   ├─ automations/       editor.js catalogue-form.js runs.js
   └─ google/            connect.js calendar.js drive.js gmail.js
```

Rules for the frontend (also in [`07-ui-ux.md`](07-ui-ux.md)):

- ES modules loaded directly by the browser. Dynamic `import()` for rarely used screens (Gantt, Automations, Library, Storage, Admin) with `modulepreload` hints so they are warm before they are opened.
- `h()` builds DOM; no `innerHTML` with data (except trusted static SVG icons).
- Redraws are **keyed patches**, never "rebuild the whole page on any change".
- Pure logic (filters, Gantt date maths, fractional positions, search scoring, markdown rendering) lives in modules with no DOM access so `node --test` can test it.

## 6. Start-up order

1. Parse and validate configuration. Missing or malformed required settings stop start-up with a clear message; optional features switch off cleanly when their settings are empty (baseline section 3).
2. If running as root: create `DATA_DIR` and its subfolders, `chown` them to 10001:10001, then drop privileges (section 7).
3. Open SQLite, run migrations (`PRAGMA user_version`), apply first-run seeds.
4. Build derived tables (search is client-side, so none), verify `changes` is consistent (see sync doc), prune expired sessions.
5. Start background loops: hub, scheduler, notification outbox, Google pollers, backup.
6. Log one line: version, commit, build time, port, which optional features are on (SSO, Captain's Tools notifications, Google).
7. Listen. `GET /api/health` answers immediately.

Shutdown: stop accepting, close SSE streams, let the outbox finish the in-flight request, close the database.

## 7. Process user and the read-only image

The final image is `scratch`: no shell, no `wget`. The binary therefore provides `basana healthcheck` (an HTTP GET to `127.0.0.1:$PORT/api/health` that exits 0 or 1) for the Docker `HEALTHCHECK`.

A bind-mounted `./data` is usually owned by root on the host. To satisfy "run as non-root" without asking anyone to `chown` by hand:

1. The container starts as root with `cap_drop: ALL` plus only `CHOWN`, `SETUID`, `SETGID`.
2. `main()` ensures `DATA_DIR` and its subfolders exist and are owned by 10001:10001 (non-recursive on files that already have the right owner, to stay fast).
3. It calls `syscall.Setgid(10001)` then `syscall.Setuid(10001)`. From this point the process has no capabilities and is not root. Both happen before the database is opened and before any listener exists.
4. The compose file also sets `read_only: true`, a small `tmpfs` for `/tmp`, and `no-new-privileges`.

If the process is already non-root (started with `user:`), step 2 and 3 are skipped. See ADR-0001 and [`13-security.md`](13-security.md).

## 8. Assets

The icons and logos supplied by the owner live in `web/img/`. The supplied files are 355 px wide; the PWA sizes are generated from them (a vector or 512 px original would sharpen the 512 icon later).

| File | Use |
|---|---|
| `icon-b-white.png` | White B on green circle: the main icon (favicon, sidebar, PWA) |
| `icon-b-black.png` | Black B on green circle: for light surfaces |
| `logo-dark.png` | Captain wide logo with white text, for dark backgrounds (signed-out page, About) |
| `logo-dark-alt.png` | Second white-text variant supplied (kept for reference) |
| `logo-light.png` | Wide logo with black text, for light backgrounds |
| `icon-64.png` `icon-180.png` `icon-192.png` `icon-512.png` | Generated from `icon-b-white.png` |
| `icon-maskable-512.png` | Generated: the icon at 70% scale on a solid `#161514` square, for Android adaptive icons |

The sidebar brand is the circle icon with the word **BAsana** beside it in Oswald (not an image), so the name is always exactly capitalised and stays sharp.

## 9. Request flow examples

**Open the app (warm cache).** Browser loads `/` (service worker serves the shell instantly) → `main.js` reads IndexedDB into memory → first paint of the current view from cache → opens `GET /api/stream?since=<rev>` → server replays the User's pending delta → UI patches. No spinner, no blocking request.

**Drag a Task to another Section.** `dnd.js` computes the new fractional position → `store` applies it optimistically (card moves, FLIP animation) → `sync` sends `POST /api/cmd {op:"task.place_move", …}` → server checks `can()`, writes, appends to `changes`, commits, publishes → the committing browser gets its own change back on the stream and drops its optimistic overlay; other browsers see it appear. If refused (`403`, `409`), the overlay is removed (card animates back) and a toast shows the reason.

**A reply arrives on a Linked email thread.** Google poller (user's token) → `threads` update → command-layer write as actor `google` → timeline row + `linked_threads` update + `changes` → hub → Followers' browsers update; a `low` notification is queued if the type is enabled.

**An Automation fires.** A command emits `task.status_changed` → after commit the engine finds enabled Automations for the Task's Projects → conditions → actions executed as commands with actor `automation:<id>` and chain context → each emits its own events (guarded by chain rules).
