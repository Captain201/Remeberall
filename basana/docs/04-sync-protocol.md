# 04. Sync and command protocol

> The contract between the browser and the server (ADR-0003). It is the most important thing in BAsana to get right, because the browser trusts it for everything it shows. Read [`03-data-model.md`](03-data-model.md) first.

## 1. Model in one paragraph

The server keeps a monotonically increasing **revision** (`changes.rev`). Every committed write appends rows to `changes` saying "entity X, key K changed". A browser stores the last revision it has seen. To catch up it asks for everything that changed after that revision; to stay current it listens on a stream. For each changed (entity, key), the server decides **per User** whether the User may see it now: if yes it sends the current record (`put`), if no it sends a removal (`del`). That one rule handles creation, edits, deletions, Trash, and every change in visibility (someone added to or removed from a Private project, a Task placed in a Team project, and so on) with no special cases in the client.

## 2. Endpoints involved

| Endpoint | Purpose |
|---|---|
| `GET /api/bootstrap` | Full state for the signed-in User. Streamed as NDJSON so the browser can show progress |
| `GET /api/stream?since=N` | Server-Sent Events: first any pending delta since `N`, then live deltas |
| `GET /api/delta?since=N` | The same delta once, as JSON (used on `resync`, by tests, and as a fallback) |
| `POST /api/cmd` | One command (a checked write) |
| `POST /api/cmds` | Several commands in one transaction (atomic compound actions) |
| `GET /api/activity?task=ID` | Timeline change rows for one Task (lazy) |

All require a valid session cookie. `401` means signed out (the client reloads to the signed-out page). Write endpoints also require the header `X-Requested-With: basana` (CSRF defence, see [`13-security.md`](13-security.md)).

## 3. Revisions and the change log

- `rev` is `INTEGER PRIMARY KEY AUTOINCREMENT` in `changes`. One revision number per change row; a command that touches several entities writes several rows in one transaction and the response reports the **highest** `rev`.
- A `changes` row is written for **every** entity a command may have changed, including embedded data: adding a Follower writes `('tasks', taskId)`; adding a Collaborator writes `('projects', projectId)` **and the visibility fan-out** (section 6).
- `scope` is `''` for shared entities and a user id for per-User entities (My Tasks, notifications, preferences, Google). A per-User row is only ever sent to that User.
- **Coalescing:** a delta contains each (entity, key) at most once, with its **current** state. The browser never needs to replay history.
- **Pruning:** the scheduler deletes `changes` rows older than 90 days, but never so many that fewer than 10,000 remain, and records the lowest remaining revision in `kv.min_rev`. A client whose `since` is lower than `min_rev` gets `reset` (section 4) and re-bootstraps.
- **Consistency invariant:** the state obtained by bootstrapping at revision R and applying every later delta equals the state obtained by bootstrapping fresh at the latest revision. This is a required test (section 11).

## 4. Bootstrap

`GET /api/bootstrap` returns `application/x-ndjson`, gzip-compressed, one JSON object per line:

```
{"meta":{"rev":18273,"schema":1,"server":"0.1.0","user":{...me...},"counts":{"tasks":1439,"comments":5120,...},"est_bytes":1800000}}
{"e":"users","rows":[...]}
{"e":"statuses","rows":[...]}
{"e":"fields","rows":[...]}
{"e":"settings","rows":[...]}
{"e":"projects","rows":[...]}
{"e":"sections","rows":[...]}
{"e":"tasks","rows":[... up to 500 rows per line ...]}
{"e":"tasks","rows":[...]}
{"e":"placements","rows":[...]}
...
{"done":true,"rev":18273}
```

- The first line gives `counts`, so the progress bar is **rows received / rows total** with a stage label ("Projects", "Tasks", "Comments", …).
- Entities arrive in dependency order (people, configuration, projects and sections, tasks and placements, then comments, links, automations, per-User data). The UI may start to paint the Dashboard or My Tasks as soon as the entities it needs are in, without waiting for `done`.
- The server takes a read transaction at one revision, so the snapshot is consistent; `rev` in `meta` is the revision of that snapshot. The stream is then opened with `since = rev`.
- Only entities the User may see are sent (section 5).
- `schema` is the client/server protocol version. If the browser's cached `schema` differs, it discards its cache and bootstraps.
- Lazy items are not included (activity, run history, Trash, Storage).

## 5. Visibility rules per entity (server side)

`visible(user, entity, row)`:

| Entity | Visible to the User when |
|---|---|
| `me`, `users`, `statuses`, `fields`, `settings`, `snippets`, `library`, `templates` | always (everyone with access to BAsana) |
| `projects`, `sections` | the Project is `team`, or the User is its Owner or a Collaborator. Trashed Projects are visible only to the Owner |
| `placements` | the Placement's Project is visible |
| `tasks` | not trashed, and the User can see **any** Placement's Project, **or** it is a personal Task whose owner or Task Collaborator is the User, **or** it is a Subtask whose parent is visible |
| `comments`, `attachments`, `linked_files`, `linked_threads`, `activity` | the Task is visible |
| `automations` | the Project is visible |
| `my_sections`, `my_slots`, `stars`, `saved_filters`, `prefs`, `dashboard`, `notifications`, `google`, `gcal` | `scope == user.id` |

The `tasks` rule is evaluated on the **current** database state at delta time. A Subtask's visibility follows its parent chain. A Task visible only because of a Private project the User cannot see is simply not visible.

Redactions inside visible records:
- `blocked_by` on a Task lists only the ids of blockers the User can see **plus** a count `blocked_by_hidden`. The UI shows "blocked by a Task you can't see".
- A Task visible through a Team Placement that is **also** in a Private project the User cannot see: the Private Placement is not sent (no `placements` row), so the User does not learn that it exists (ADR-0004 warns the person who adds such a Placement).

## 6. Visibility fan-out

When the **meaning of access** changes without the entity itself changing, the command must write extra `changes` rows so affected Users' caches update. The server never relies on the browser noticing. Required fan-outs:

| Event | Extra `changes` rows |
|---|---|
| Collaborator added or removed | `projects` (the Project), plus every `sections`, `placements`, `tasks`, `comments`, `attachments`, `linked_files`, `linked_threads`, `automations` in that Project (for the newly visible/invisible), plus Subtasks of those Tasks |
| Project visibility switched | same as above |
| Ownership transferred | same as above, plus `projects` |
| Placement added or removed | the Task and its Subtasks, comments, attachments and links |
| Project trashed, restored, archived | same as the Project fan-out |
| Personal Task handed over, Task Collaborator added or removed | the Task, its Subtasks, comments, attachments, links |
| A User's `access` changes at next sign-in, or an Admin marks a User inactive | `me` (scope = that User) and `users` |

Fan-out can be large (one Project is at most a few thousand rows). It is written in the same transaction, using `INSERT … SELECT`, so it is one statement per entity type. The hub then sends each affected User a delta that contains either the records (`put`) or tombstones (`del`).

## 7. Stream

`GET /api/stream?since=N` returns `text/event-stream` with the headers quote-register uses (`Cache-Control: no-cache`, `X-Accel-Buffering: no` so Nginx Proxy Manager does not buffer it).

```
retry: 3000

event: delta
id: 18290
data: {"rev":18290,"put":{"tasks":[{...}],"placements":[...]},"del":{"comments":["412"]}}

: ping            (comment line every 25 seconds to keep proxies open)

event: resync
data: {"rev":18500}

event: reset
data: {}
```

- On connect the server first sends whatever is pending after `since` (in one or more `delta` events), then holds the connection and sends a `delta` after each commit that affects this User.
- A `delta` is built per subscriber: changed rows since that subscriber's last sent revision, filtered by section 5. Empty deltas are not sent, but the stream's revision still advances (the next `delta`'s `rev` is authoritative).
- **Size cap:** if a delta would exceed about 256 KB, the server sends `resync` with the target `rev`; the browser fetches `GET /api/delta?since=<its rev>` (also size-capped, paged with `more:true`). A pending delta larger than 5 MB degrades to `reset`.
- `reset`: the browser discards its cache and bootstraps (used after `min_rev` pruning, a schema change, or a restore from backup that rewinds revisions).
- The browser reconnects with `since = <its last rev>` using `EventSource` automatic retry; the server's `id` field is the revision so `Last-Event-ID` also works.
- A new SSE connection for the same User and browser tab replaces the old one on the client; the server tolerates several per User (several tabs, devices).
- When a User's session is revoked (Captain's Tools logout) the server closes their streams; the browser's next request gets `401` and reloads.

## 8. Applying a delta (browser)

```
for each entity in delta.put:  upsert rows by key into memory and IndexedDB
for each entity in delta.del:  remove keys from memory and IndexedDB
set meta.rev = delta.rev
then drop optimistic overlays whose command revision <= delta.rev
then notify subscribers (views patch themselves, keyed)
```

Persistence into IndexedDB happens in one transaction per delta, after memory is updated, so the screen never waits for disk.

## 9. Commands

### 9.1 Request

```
POST /api/cmd
{"cid":"c_9f2a…", "op":"task.update", "args":{"id":345,"patch":{"title":"New title"}}}
```

- `cid` is a client-generated unique id (UUID). The server stores `(cid, response)` in `cmd_log` for 24 hours. **A repeated `cid` returns the original response and does nothing else**, so a retry after a dropped connection is safe.
- `op` names a command (full list in [`05-api-reference.md`](05-api-reference.md)). `args` is op-specific.
- `POST /api/cmds` takes `{"ops":[{cid,op,args},…]}` and runs them in **one transaction**; all succeed or none do. Used for compound actions such as "create a Task, place it, set fields" and bulk actions.

### 9.2 Response

```
200 {"ok":true,"rev":18291,"result":{"id":346}}
4xx {"ok":false,"code":"forbidden","error":"Only the Owner can add Collaborators","detail":{...}}
```

`rev` is the highest revision the command wrote. The browser drops its optimistic overlay for the command once its stream has reached `rev` (so the authoritative state replaces the guess without flicker). `result` carries server-assigned ids for creations; the browser uses client-side temporary ids (`t:<cid>`) until then and swaps them.

### 9.3 Error codes (stable, machine-readable)

| `code` | HTTP | Meaning | Client reaction |
|---|---|---|---|
| `signed_out` | 401 | No valid session | reload |
| `readonly` | 403 | The User's access level is viewer | roll back; banner already explains |
| `forbidden` | 403 | The User may not do this here | roll back, toast the message |
| `not_found` | 404 | Target missing or not visible | roll back; the delta removes it |
| `invalid` | 400 | Bad argument; `detail.field` names it | roll back; show inline |
| `blocked` | 409 | Open blockers or other rule (`detail.blockers`) | roll back; open the explanatory modal |
| `cycle` | 409 | Dependency or parent cycle | roll back, toast |
| `limit` | 409 | A limit in [`03-data-model.md`](03-data-model.md) section 6 | roll back, toast |
| `conflict` | 409 | The target changed in a way that makes this meaningless (for example the Section was deleted) | roll back, toast; delta repairs |
| `too_large` | 413 | Body too large | toast |
| `rate_limited` | 429 | Too many commands | back off and retry |
| `internal` | 500 | Unexpected | roll back; toast "Something went wrong" |

### 9.4 Ordering and the optimistic overlay

- The browser sends commands **serially per tab** (a queue), so one User's actions apply in the order they were made.
- The optimistic overlay is a list of `{cid, patches}` applied on top of the authoritative store when reading. Removing a command's overlay (acknowledged or rejected) re-derives the view, so rollback is automatic and animated (FLIP).
- **Offline:** commands are **not queued**. If the browser is offline the command fails immediately with a toast ("You're offline: changes can't be saved") and the UI shows the offline banner (offline is read-only, ADR-0003).

### 9.5 Conflict rules

- **Per-field last write wins.** A command sets only the fields in its `patch`; two Users editing different fields of one Task never conflict. Two Users editing the same field: the later commit wins.
- **Text fields (title, description, comment edit):** the editor keeps the User's text while they type. If another User's change to the same field arrives meanwhile, the editor shows a small notice ("Sam changed this. Keep yours / Use theirs") instead of silently overwriting, and saves still win last-write.
- **Positions:** moves send the new neighbours (`before` / `after` ids) and the server computes `pos` itself as the midpoint, so two simultaneous moves into the same gap still produce distinct, ordered positions. If the gap is too small the server rebalances that Section's `pos` values (extra `changes` rows).
- **Deleted targets:** a command on a missing target returns `not_found` or `conflict`; it never recreates anything.
- **Idempotent intent commands** (`task.set_status`, `task.assign`, `follow`, `star`, `place`) succeed with no change if the state is already as requested.

## 10. Client cache (IndexedDB)

- Database name `basana-<userId>` (so two Users on one browser never share data, ADR-0003). Object stores: one per entity (`tasks`, `projects`, …) keyed by `id`/composite key, and `meta` holding `{rev, schema, savedAt}`.
- On start: open the database, load every store into memory (about 1,400 Tasks loads in a few milliseconds), paint, then open the stream with `since = meta.rev`.
- Not wiped on sign-out (ADR-0003). Wiped only on `reset`, schema mismatch, "Clear local data" in Settings, or when the signed-in User id differs from the database's.
- Cache size budget: tens of MB at most. If the browser denies storage (private mode), BAsana still works from memory and bootstraps each load.
- The service worker never caches `/api/*` (the data cache is IndexedDB only).

## 11. Required tests for this protocol

See [`15-testing.md`](15-testing.md). In short:

1. **Replay equals fresh:** random sequences of commands from several Users; for each User, bootstrap-at-R + deltas equals fresh bootstrap.
2. **Leakage:** for every entity type, a User with no access to a Private project never receives any row, id, count, title, or redaction hint that reveals it, in bootstrap, delta, or stream, including after the User is removed (they receive `del`).
3. **Fan-out completeness:** adding or removing a Collaborator, changing visibility, adding or removing a Placement produce the right puts/dels for affected and unaffected Users.
4. **Idempotency:** replaying a `cid` returns the same response and writes nothing.
5. **Atomicity:** `/api/cmds` with one failing op leaves no change and no `changes` rows.
6. **Reset paths:** pruned revisions and schema mismatch cause `reset`, never a wrong state.
7. **Order:** commands from one tab apply in order; two tabs' interleaving still yields identical final state in all browsers.
