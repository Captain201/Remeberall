# 15. Testing

> Tests run before every release (baseline 11). Go tests need no third-party modules. Browser behaviour that cannot be unit-tested is covered by a written manual script. `go test ./...` must pass in the Docker build stage's environment (cgo and SQLite available).

## 1. Layers

| Layer | How | Where |
|---|---|---|
| Unit | Go `testing`, table-driven | `*_test.go` next to the code |
| Database | Real SQLite in a temp dir per test (`t.TempDir()`); schema via the real migrations | same |
| HTTP | `httptest.Server` running the real router, signed SSO tokens minted in-test | `server_test.go` |
| Protocol | Property-style random command sequences, replay equals fresh | `sync_test.go` |
| Frontend logic | Pure ES modules (store, search, fractional positions, filters, markdown, date maths) tested in the browser by `web/test.html` (see section 3) | `web/js/lib/`, `web/test.html` |
| Guards | Source scans (forbidden patterns) | `guards_test.go` |
| Performance | Seed stress profile, time server paths | `tests/perf` |
| Manual | Checklists in section 6 | this file |

## 2. Required Go tests

### Standards and security

1. SSO: standards test vectors (login, logout, receipt, ack, notify); failure cases (bad signature, wrong `typ`, wrong `aud`, expired, too far ahead, replayed `jti`, missing `sub`); `next` safety (`//evil.example`, `https://evil.example`, `/\evil`, 600 chars, control characters, valid `/?task=5`).
2. Every route without a session: 401 (pages: themed sign-in page with no app files; API: JSON 401). Public allow-list returns 200 without a session; nothing else does.
3. Viewer: every command except the personal-preference ops returns `readonly`/403. Table generated from the command registry; adding a command without a permission entry fails (06 section 7).
4. CSRF: missing `X-Requested-With` and wrong `Origin` rejected.
5. Notification sending: payload shape, token format, retry schedule and timing (injected clock), event id stable across retries, giving up after 24 h, bell entry and outbox row atomic (kill between = neither).
6. Receipts: signature and claims, idempotency, earlier `at` wins, `unknown_event`, bell entry marked read, `changes` row written.
7. Acks: once per person per event; ref ack at most once per hour; never for Low; never blocks the request.
8. Headers on HTML, JSON, static, SSE and error responses.
9. Upload: traversal names, size limit, SVG/HTML served as attachment, MIME allow-list.
10. Secrets: redaction test (logger never emits token-like strings); encrypted Google token not present in plaintext in the database file bytes.

### Data and commands

11. Every rule in [`03-data-model.md`](03-data-model.md) section 5 has a test, each with a failing example and a passing one.
12. Per-command tests: success, each error code, idempotent replay by `cid`, `changes` rows written, activity row written.
13. Positions: midpoint insert, many inserts in one gap trigger rebalance, concurrent moves keep distinct ordered positions.
14. Dependencies: cycles rejected (direct, indirect, through parents), done blocked, unblock event fires.
15. Subtasks: unlimited depth (test at 50), reparent cycle rejected, "complete subtasks" option, Trash cascades and restore.
16. Recurrence: on-done creates the next Task with correct date (month-end, weekdays, Brisbane date), schedule mode, no double creation on retry.
17. Placement: add/remove, last removal makes personal Task with an owner, Subtasks follow.
18. Trash: purge after `TRASH_DAYS` with injected clock, attachments' files deleted, `changes` tombstones.

### Sync

19. **Replay equals fresh:** generate random command sequences (several Users, Team and Private Projects, membership changes, placements, trashing); for each User compare bootstrap-at-R plus deltas against fresh bootstrap. Run with several fixed seeds in CI and a random seed logged on failure.
20. **Leakage:** for every entity type, a User with no access never sees any row, id, count or redaction hint for a Private Project, in bootstrap, delta, stream, search-related data, `blocked_by_hidden`, or errors (an error for a hidden id is identical to one for a non-existent id). After removal from a Project the User receives `del` for everything.
21. Fan-out completeness (04 section 6) for every event listed there.
22. Atomicity of `/api/cmds`; idempotency; `min_rev` pruning produces `reset`; schema mismatch produces `reset`.
23. Stream: pending delta on connect, live delta after commit, `resync` on oversize, ping, slow subscriber dropped without blocking others, closes on logout.

### Automations

24. Registry: every Def has label, params, `Needs`/`Provides` consistent; the generated registry JSON validates.
25. Validator: missing needs (action needs a Task but trigger provides none), unknown template tokens, nesting depth, counts, static loops, cross-Project rights.
26. Engine: chain depth limit, no repeat in a chain, rate auto-pause with notification, failure pause after five failures, atomic run (failing second action leaves nothing), actor shown as the Automation, dry run changes nothing.
27. Scheduler: date triggers once per (Automation, Task, kind, day) with `trigger_marks`; start-up catch-up; Brisbane date boundaries; batches of 50 over ticks.
28. Snippets and library: copy not link, reference remap by name, unmapped flagged and blocks enabling.

### Google (with a fake Google server in `httptest`)

29. OAuth: `state` and PKCE verified, scope check, encrypted storage, `invalid_grant` marks broken, disconnect revokes.
30. Calendar incremental sync with `syncToken`, 410 full resync, deleted events removed.
31. Gmail: history-based detection of replies, 404 history resets, snippets truncated to 200 chars, no body ever stored.
32. Per-User isolation: Users never receive each other's events (`scope`).
33. Google disabled: no Google routes, no UI flag, no CSP additions.

### Operations

34. Backup: `VACUUM INTO` produces a database that opens and passes integrity check; retention prunes; restore on a fresh directory works and clients get `reset`.
35. Config: fail-fast messages for malformed `SSO_SECRET`, `BASANA_SECRET_KEY`, open mode with https `APP_URL`.
36. Privilege drop and `healthcheck` subcommand (unit-level; container-level in manual checks).

## 3. Frontend logic tests

There is no build step and no Node dependency in the project. Pure frontend logic is therefore kept in small **dependency-free ES modules with no DOM access** (`web/js/lib/`: store and indexes, delta apply, overlay, fractional position maths, filter engine, search scoring, markdown subset parser to a neutral tree, date helpers, Gantt scale maths). They are tested with a standalone test page `web/test.html` (served only when `BASANA_DEV_USER` is set) that imports the modules and runs assertions in the browser and prints a pass/fail summary. The manual release checklist includes opening `/test.html` and requiring zero failures. A guard test makes sure `web/js/lib/` has no `document`, `window` or `fetch` references so the modules stay testable.

## 4. Guard tests (source scans, run in `go test`)

- No `alert(`, `confirm(`, `prompt(`, `window.open(`, `target="_blank"` or `target: '_blank'` in `web/js` except in the single link helper that adds `rel="noopener noreferrer"` and is used only for Google and Captain's Tools origins.
- No `innerHTML`, `outerHTML`, `insertAdjacentHTML`, `document.write`, `eval(`, `new Function(`.
- No external URLs in `web` except the Google allow-list (script `https://apis.google.com/js/api.js`, which is loaded dynamically only when Google is enabled).
- No third-party Go imports (`go.mod` has no `require`).
- No SQL built with `fmt.Sprintf` and user input (regex scan of `Sprintf` calls whose format contains SQL keywords; allowed only with a `// sql-ok:` comment that lists the reason).
- The wording **BAsana** is spelled exactly in `web/` and `docs/` (case-sensitive scan for `Basana`, `BASana`, `basana` in visible text; ids and paths are allow-listed).
- Every command in the registry has a permission entry and documentation in `05-api-reference.md` (name present in the file).
- Every `changes`-affecting write goes through the helper that appends `changes` (scan for direct `INSERT/UPDATE/DELETE` on entity tables outside `cmd_*.go`/`store*.go` files).

## 5. Performance tests

`tests/perf/` Go tests (skipped unless `-run Perf`):

- Seed 15,000 Tasks / 150 Projects / 60,000 comments / 20 Users.
- Record: bootstrap time and compressed bytes for a User with access to everything and one with little; delta build time for 1, 100 and 1,000 changed rows with 100 subscribers; command throughput (create/update/move) single and concurrent; memory.
- Budgets in [`12-pwa-and-performance.md`](12-pwa-and-performance.md) section 1; fail if the server-side ones are exceeded by more than 50 % (hardware varies), print the numbers always.

## 6. Manual release checklist (browser)

Run on desktop Chrome, mobile Safari or Chrome (installed PWA), and one other desktop browser. Record the results in the release notes.

1. Sign in from Captain's Tools; deep link from a notification opens the Task.
2. First load shows a progress bar and then the Dashboard; second load is instant (warm cache); close the browser for an hour (or simulate by clearing the stream), reopen: no re-download.
3. Two devices: change a Task on one, see it on the other within a second, no refresh; Private Project hidden from a non-member; add them as Collaborator, it appears live; remove them, it disappears live.
4. Board: drag between Sections, reorder Sections, long-press drag on mobile, keyboard drag; animations smooth; reduced-motion setting respected.
5. List: inline edits, nested Subtasks to 5 levels, indent/outdent, bulk actions.
6. Gantt: drag, resize, create by dragging, dependency arrows, zoom levels, Today, mobile pan; overdue and warning visuals.
7. My Tasks: assigned items appear in Recently assigned; Sections; personal Task; handing a personal Task to someone else; filter chips.
8. Task panel: all fields, comments with @-mentions, mention of someone who cannot see it, dependencies and blocked Done explanation, mark all subtasks complete, files upload and download, recurrence.
9. Automations: build one of each category; test panel; chain guard (create two Automations that trigger each other and confirm they stop and report); snippet save and import; library import with remap flags; run history reasons.
10. Notifications: every event type reaches the bell and Captain's Tools at the right level; reading either side clears both; levels per User; Low shows "Logged".
11. Viewer account: everything readable, nothing writable, no dead buttons, personal preferences still work.
12. Offline: banner, read-only, commands refused, reconnect catches up.
13. Command palette (`Ctrl/Cmd+K`): projects, tasks, people, actions, prefix scopes, speed with the large data set.
14. No native dialogs or new windows anywhere (except Google/Captain's Tools links); browser Back and Forward behave; deep links reload correctly.
15. PWA: install, launch standalone, shortcuts, update toast after a new release, theme colour, safe-area padding on a phone.
16. Admin: Statuses, fields, People, Projects (orphan reassign), Storage cleanup, Backups (run, download), Trash purge.
17. Google (if configured): the checks in [`10-google-integration.md`](10-google-integration.md) section 10.
18. Backup restore into a scratch directory and open it.
19. Container checks: `docker inspect` shows non-root user, read-only root, capabilities dropped, healthy; `docker exec` is not possible (scratch) as intended.
20. `/test.html` shows zero failures.

## 7. Definition of done for a work package

Code compiles; `go vet` clean; new behaviour has tests from the sections above; guard tests pass; docs touched by the change are updated in the same change; the package's acceptance checks in [`16-build-plan.md`](16-build-plan.md) are demonstrated and listed in the hand-off note.
