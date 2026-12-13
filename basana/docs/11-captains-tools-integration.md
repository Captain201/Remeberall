# 11. Captain's Tools integration

> BAsana follows Inter-app standards set 1.2 (copied unmodified to `docs/standards/`). Where this document and the standards disagree, **the standards win**; report the conflict. Reference code: quote-register `auth.go` (SSO) and its notification code in `main.go`/`notify` (bell, outbox, receipts, acks). Copy their patterns and rename.

## 1. Registration in Captain's Tools (an Admin does this once)

| Setting | Value |
|---|---|
| App id (`aud` / `iss`) | `basana` (lowercase; equals `SSO_AUDIENCE`) |
| Display name | `BAsana` |
| Tool address | `https://<APP_HOST>` (what Captain's Tools posts `/sso` and `/sso/logout` to, and what it opens) |
| Notification cap | start at `low`, raise to `high` once BAsana has earned it (standards 3) |
| Read receipts | switch **on only after** `POST /ct/receipt` works (standards 14.3) |
| Receipt address | the same tool address |
| Access per User | `editor` or `viewer` per person in Captain's Tools |

Environment (see [`14-operations.md`](14-operations.md)): `SSO_SECRET`, `SSO_AUDIENCE=basana`, `SSO_LOGIN_URL`, `SSO_SESSION_HOURS` (default 12), `CT_NOTIFY_URL`, `CT_URL`, `CT_API_TOKEN` (staff list), `APP_URL`.

With `SSO_SECRET` **unset**, BAsana switches SSO and notifications off and runs **open**, as the baseline allows (baseline 4), for office-network use and local development: every visitor is signed in as one built-in editor and Admin User `local` ("Local user") and a permanent banner says "Sign-in is off: everyone is the Local user". Open mode is **refused at start-up when `APP_URL` is https** (a public-facing address must have SSO), and `BASANA_DEV_USER=<id>:<name>:<editor|viewer>` can replace the Local user to test roles. Open mode exists mainly so the first build can be tried before Captain's Tools is wired up; production always sets `SSO_SECRET`. Google features require real Users, so they stay off in open mode.

**Shared password (standalone).** In open mode, `BASANA_PASSWORD` (8+ characters) puts a sign-in page in front of the app: `POST /login` (form field `password`, Origin-checked, wrong guesses cost one second each and are serialised) creates a normal `sessions` row for the Local user and sets `basana_session`; `POST /logout` (with `X-Requested-With: basana`) ends that browser's session. Ignored when `SSO_SECRET` is set. Code: `login.go`.

**Local accounts (standalone, v0.19.0).** Without `SSO_SECRET`, accounts created with `basana user add` (table `accounts`, migration 2, PBKDF2 hashes) take precedence over the shared password; `AUTH_MODE=accounts` requires them even before the first exists. The first account takes over the Local user. Sessions in every mode store only the SHA-256 of the token. Code: `accounts.go`, `passwords.go`, `sessions.go`, `login.go`; operator guide in `README.md`.

## 2. Sign-in (SSO)

Follows `INTER-APP-SSO.md` and `sso/SSO-CLIENT-SPEC.md` exactly.

- `POST /sso`: body field `t` (also JSON or bare token), ≤ 16 KB. Verify, in order: signature (constant time) → payload JSON → `typ == login` → `aud` contains `basana` → `exp` integer, not expired, not more than 600 s ahead (allow 5 s skew) → `sub` present → `jti` (or signature) unseen (in-memory set until `exp`). Any failure: HTTP 401 themed "link invalid or expired" page; never say which check failed; never log the token.
- Success: upsert the User (`id = sub`, `name`, `email`, `role`, `access`), create a session row, set cookie `basana_session`, then `303` to `next` if valid else `/`. If no `name`, use `sub`. A User whose `access` is neither `editor` nor `viewer` becomes `viewer`.
- **Access claim rules:** base permissions on `access`, never on `role`. If a token has no `access`, apply the fallback env lists (`SSO_EDITOR_ROLES`, `SSO_VIEWER_ROLES`, `SSO_DEFAULT_ROLE`) with defaults `editor,project manager,admin,director` and `viewer`.
- **Deep links (`next`):** BAsana supports the proposed `next` field. After verifying the token, redirect (303) to `next` only if it starts with a single `/`, does not start with `//`, has no backslash, scheme, or control characters, and is at most 500 characters; otherwise `/`. BAsana's own paths: `/?task=ID` and `/?project=ID` style links as listed in 3. Until Captain's Tools implements `next`, notification Open buttons land on `/` and the in-app bell handles the deep link itself (see 6).
- Cookie: `basana_session`, `HttpOnly`, `SameSite=Lax`, `Path=/`, `Secure` if `APP_URL` is https. The name is distinctive because cookies are shared across ports on one host.
- **Session lifetime** `SSO_SESSION_HOURS` (12 by default); a session that has expired makes the SPA's next request return 401 and the browser go to the signed-out page; the local data cache is kept (ADR-0003).
- `POST /sso/logout`: verify a `logout` token (same checks, `typ == logout`), delete every session for `sub` whose `iat` is not later than the token's `iat`, close that User's streams, reply `200 {"ok":true}`. Idempotent.
- **No-session responses:** page requests get the themed 401 page containing only the sign-in button (no app files); API requests get `401 {"error":"Sign in required"}` so the SPA reloads to the sign-in page. Public allow-list: `/api/health`, `/img/logo-*.png`, `/img/icon-*.png`, `/favicon.ico`, `/manifest.webmanifest`, `/sw.js`, `/sso`, `/sso/logout`, `/ct/receipt`, `/ct/status`. JS/CSS of the app shell are **session-gated** (a service worker pre-caches them after sign-in, so installed PWAs open instantly).
- The test vectors in the standards are part of the Go test suite (15).

## 3. Deep links BAsana understands

| Link (relative) | Opens |
|---|---|
| `/?task=ID` | Task panel (over the last view or My Tasks) |
| `/?project=ID` or `/p/ID` | Project |
| `/inbox` | Notifications page |
| `/my-tasks` | My Tasks |

If the target is not visible to the User: Home with the toast "That item is no longer available to you".

## 4. Staff list (provisional)

BAsana needs the list of people to mention, assign and show names before everyone has signed in once. Captain's Tools does not yet publish a staff-list API in the standards set. Plan:

1. **Primary:** Users appear on first sign-in (always works).
2. **Optional:** if `CT_URL` and `CT_API_TOKEN` are set, BAsana calls `GET {CT_URL}/api/staff` (Bearer token) at start and every 6 hours, expecting `[{id, name, email, role, access_for_basana?, active}]`, and upserts Users. **The endpoint shape is an assumption (see 17); confirm with the Captain's Tools owner.** If the call fails, BAsana carries on with signed-in Users only; Admin → About shows the check as amber.
3. Users from the staff list who have never signed in appear as selectable (non-Assignee-capable until their `access` is known to be `editor`).

## 5. Notification model

### 5.1 Two views of one event (standards 14.10)

BAsana has its **own bell** (fast, in-app, per User) **and** sends events to Captain's Tools. They are one event with two views:

- Every bell entry stores the `event_id` of the event sent to Captain's Tools (`notifications.event_id`).
- The bell entry and the Captain's Tools event are created in the **same database transaction** as the change that caused them (the entry and an `ct_outbox` row). A crash never loses one or sends one twice.
- Never create a second separate notification for the same thing.

### 5.2 Event types, levels and recipients

Levels are defaults. Each User can change levels for **their own** bell and desktop experience (5.4); the level sent to Captain's Tools is the **highest** level among the recipients' settings for that event, capped by the app's cap in Captain's Tools. `None` for every recipient means no event is sent.

| Type | Default level | Recipients | `ref` | Link |
|---|---|---|---|---|
| `comment.mentioned` | medium | the mentioned Users | `{kind:"task", id}` | `/?task=ID` |
| `task.assigned` | medium | the new Assignee (not if self-assigned) | task | `/?task=ID` |
| `task.due_soon` | high | the Assignee (and Task Collaborators) the day before and on the day | task | `/?task=ID` |
| `task.overdue` | high | the Assignee | task | `/?task=ID` |
| `project.added_private` | medium | a User added to a Private Project | `{kind:"project", id}` | `/?project=ID` |
| `project.ownership_received` | high | the new Owner | project | `/?project=ID` |
| `project.owner_reassigned` | medium | Collaborators of a Project whose Owner changed by Admin | project | `/?project=ID` |
| `comment.followed` | low | Followers of the Task when a comment is added | task | `/?task=ID` |
| `task.completed_by_other` | low | the Assignee/creator when someone else completes their Task | task | `/?task=ID` |
| `task.unblocked` | low | the Assignee when all blockers are done | task | `/?task=ID` |
| `email.thread_reply` | low | Followers of the Task | task | `/?task=ID` |
| `automation.paused` | medium | the Automation's creator and the Project Owner | `{kind:"project", id}` | `/?project=ID` |
| `automation.message` | per action (default medium) | recipients chosen in the action | task | `/?task=ID` |
| `google.broken` | medium | the User whose Google connection broke | `{kind:"user", id}` | `/settings` |

Rules:
- **Never notify the actor about their own action.**
- **De-duplicate:** a User who would receive several events for the same Task from one action (for example mentioned and follower) gets **one** event at the highest level.
- **Batching:** `task.due_soon` and `task.overdue` are one event per Task per day; if a User would receive more than five at once, send the first five and one summary event ("and 7 more tasks due") with `link=/my-tasks`.
- **Honest levels:** `low` is for routine items nobody must act on. Do not raise levels to make notifications louder.
- Event ids are UUIDs created when the event is queued and are **identical on every retry** (standards 7).

### 5.3 The event sent

```json
{ "id": "3f2b8c1e-…", "type": "task.assigned", "level": "medium",
  "title": "Noah assigned you: Book venue",
  "message": "Project: Conference 2027. Due Fri 20 Nov",
  "to": {"users": ["7"]},
  "link": "/?task=345", "at": "2026-11-13T04:05:06Z",
  "actor": {"id":"12","name":"Noah"},
  "ref": {"kind":"task","id":"345","label":"Book venue"},
  "meta": {"project":"12"} }
```

- `title` ≤ 100 chars (truncate with an ellipsis at a word boundary), plain text; `message` ≤ 500.
- `to.users` are Captain's Tools ids = BAsana `users.id`. No roles are used.
- `actor` comes from the verified session or the Automation's name (`{id:"automation:7", name:"Automation: Overdue ping"}`), never from the browser.
- Private Project content: titles of Tasks in Private Projects **do** appear in the notification to its members only (`to.users` lists only Users who can see the Task). The Captain's Tools inter-app log keeps titles, so the Admin of Captain's Tools can read titles of Private Tasks. **This is an accepted consequence of using Captain's Tools notifications (flagged in 17).** A per-Project switch "Send details to Captain's Tools" exists: when off, the title becomes "A task in a private project" and the message is empty (default **on** for Team, **off** for Private).

### 5.4 Per-User settings

Settings → Notifications lists each event type with `None / Low / Medium / High`. `None` suppresses both bell entry and event for that User. Levels above what an event type allows are not offered (for example `comment.followed` max `medium`). The bell always shows entries at any level other than None; Captain's Tools applies its own mapping from the level (low: log only, medium: list and desktop alert, high: plus email).

### 5.5 Sending (outbox)

- The `ct_outbox` table and sender loop follow quote-register: a signed `notify` token per attempt (fresh `jti`, `exp = now+60`, `typ: notify`, `aud: captainstools`, `iss: basana`), body `t=<token>` to `CT_NOTIFY_URL`, `Content-Type: application/x-www-form-urlencoded`, timeout 10 s.
- Responses (standards 6): 2xx → done (record `downgraded` info only in logs); 400/403 etc. permanent → drop and log; 401/429/5xx/network → retry. **Retry schedule** 5 s, 15 s, 1 min, 5 min, 15 min, 1 h, 3 h, 6 h, then give up after 24 hours since creation; each attempt gets a new token and the same event id.
- If `CT_NOTIFY_URL` or `SSO_SECRET` is unset, events are still written to the bell and the outbox row is marked `skipped` (no retries).
- Tokens and the secret never appear in logs.

## 6. Read status sync (standards 14, 14.10)

1. **Receipts in:** `POST /ct/receipt` verifies the token (signature, `typ == receipt`, `aud == basana`, `iss == captainstools`, `exp`, `jti`), then writes `ct_reads(event_id, user_id, name, at)` (earlier `at` wins) and marks that User's bell entry for the event read. Replies exactly as 14.3 (`recorded`, `duplicate`, `unknown_event`, `400`, `401`). The marking writes a `changes` row (`notifications`, scope = that User) so the bell updates live.
2. **Acks out, bell read:** when a User reads a bell entry (or "Mark all read"), mark it read at once (optimistic, no waiting), then queue an **ack by `event_id`** into `ct_outbox` (`kind = ack`) with `by.id = users.id` of the session. **Once per person per event** (guard table `ct_ack_sent(user_id, key=event_id)`). Never send acks for Low events (no inbox entry). After Captain's Tools replies `marked`, `already_read` or `not_found`, never ack that pair again.
3. **Acks out, item opened:** when a User opens a Task or Project panel that has a recent unread notification from BAsana, queue an **ack by `ref`** (`{kind, id}`), **at most once per person per item per hour** (guard `ct_ack_sent` key = `ref:<kind>:<id>`, `at` timestamp). This also marks the bell entries read in BAsana.
4. **Status catch-up:** every 10 minutes (and on start-up), for events whose bell entries are still unread and younger than 7 days, query `POST {CT_NOTIFY_URL}/status` in batches of up to 100 ids; mark read what is `read`. It is a safety net only.
5. **Display (14.7):** on a Task (when the Timeline or a "Notifications sent" popover is opened) show to the sender: **Sent**, **Read by Noah, 10:42**, **Read by 1 of 2**, or **Logged** for Low events. Never "Unread" for Low events.
6. A Captain's Tools outage never slows down any BAsana request: everything above is in the background queue.

## 7. Logout and session ends

Captain's Tools calls `POST /sso/logout` when a person signs out, is disabled, loses access or times out. BAsana deletes their sessions and closes their stream. The browser cache (IndexedDB) stays (ADR-0003); the next request gets 401 and the signed-out page, which offers Sign in. A User whose access dropped to viewer at next sign-in sees read-only UI after the new session starts; their cache is reconciled by the first delta.

## 8. Admin → About checks for this integration

- SSO secret configured (never shown), audience, login URL.
- Last notification sent (time, result), outbox depth, oldest pending, count dropped in the last 24 h.
- Receipts received count and last time.
- Staff list sync status and count of Users.
- A "Send test notification to me" button (low level) that exercises signing and delivery end to end and reports the response (accepted, downgraded, error).

## 9. Conformance and acceptance

1. Standards test vectors (login, logout, receipt, ack, notify) pass in unit tests, including bad signature, wrong `typ`, wrong `aud`, expired, too far ahead, replayed `jti`, and bad `next` values (`//evil.example`, `https://evil.example`, `/\evil`, 600-char path).
2. `notify-conformance/` from the standards set is run against BAsana (the build session documents the command used and the result in `docs/standards-conformance.md`).
3. End to end with a real Captain's Tools: sign in from the Tools page; a mention shows in the bell and in Captain's Tools list; reading in either place clears both; an assigned, overdue and due-soon event arrive with correct levels; logout from Captain's Tools ends the BAsana session within a minute.
4. Duplicate prevention: retrying with the same event id never creates duplicates in the log.
