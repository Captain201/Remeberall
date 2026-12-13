# Inter-app notifications: contract v1

> **Standards set:** Captain internal apps · **Document:** `INTER-APP-NOTIFICATIONS.md` · **Contract version:** 1 · **Issued:** 2026-11-09 · **Updated:** 2026-11-11 (standards set 1.2: section 14)
> **Master copy:** `docs/standards/` in the Captain's Tools repository. Your app holds a copy. If the two differ, the master wins. See `README.md` for how to update your copy.

## 1. What this is

Any company app (Quote Register, Rack Builder, whatever comes next) can tell **Captain's Tools** that something happened. Captain's Tools decides who is told and how: it records the event, shows it in people's notification list, pops up a desktop alert, and sends an email through n8n.

Your app chooses only three things:

1. **What happened** (an event type and a short message).
2. **How important it is** (the level: Low, Medium or High).
3. **Who it concerns** (roles and/or specific people).

Your app does **not** choose the delivery channels, and it cannot be muted by the people it notifies. Those rules live in Captain's Tools so every app behaves the same. Your app **can** learn when someone has read a notification, and tell Captain's Tools when someone has opened the item in your app (read status sync, section 14).

This is the whole contract. If you are building an app, you need this file, `examples/` and the conformance script in `notify-conformance/`.

## 2. How it works

```
Your app ── signed POST /api/v1/notify ──► Captain's Tools
                                              1. verify the signature and the app
                                              2. validate the event, drop duplicates
                                              3. apply this app's level cap
                                              4. write to the inter-app log (always)
                                              5. deliver by level:
                                                   Low    → log only
                                                   Medium → log + in-app list + desktop alert
                                                   High   → log + in-app list + desktop alert + email (n8n)
```

Captain's Tools answers as soon as step 4 is done. Delivery (step 5) happens in the background.

## 3. The three levels

| Level | Use it when | Default action in Captain's Tools |
|---|---|---|
| `low` | Routine. Nobody needs to do or see anything now, but it should be on record. | Log only. |
| `medium` | Someone should see it soon. | Log, plus the in-app notification list, plus a desktop alert. |
| `high` | Someone needs to know now, or it has money, legal or safety weight. | Log, plus the in-app list, plus a desktop alert, plus an email via n8n. |

The actions are **settings in Captain's Tools** (Admin can change what each level does). Your app only picks the level.

Rules for choosing:

* Use the **lowest level that is honest**. If every event is High, High means nothing and people learn to ignore it.
* Do not use notifications for high-volume or telemetry events (every keystroke, every page view). Aggregate them or leave them out.
* Captain's Tools applies a **per-app cap**. A new app starts capped at `low`; an Admin raises it when the app has earned it. If you send above your cap the notification is accepted and **downgraded** to your cap (the response says so, and the log records both levels).

Example levels for a quote register:

| Event | Level | Why |
|---|---|---|
| `quote.draft_created` | `low` | Routine, for the record. |
| `quote.followup_due` | `medium` | Someone should chase it soon. |
| `quote.sent` | `high` | A quote has gone to a client. Management wants to know now. |
| `quote.accepted` | `high` | A job was won. |

## 4. Setting up an app

### 4.1 Register it in Captain's Tools

In **Admin › Tools** the app needs a link entry with an **SSO audience**, which is its **app id** (lowercase letters, digits and hyphens, for example `quoteregister`) and the same id as the app's `SSO_AUDIENCE`. Then, on **Admin › Inter-app log**, click **Register** next to that tool and set:

| Setting | Meaning | Default for a new app |
|---|---|---|
| Notifications | Whether Captain's Tools accepts notifications from this app. | Off |
| Highest level | The cap described in section 3. | `low` |
| Rate limit | Maximum notifications per minute. | 60 |

An app that is not registered, or whose notifications are off, cannot send.

### 4.2 Settings in your app (environment)

| Variable | Meaning |
|---|---|
| `SSO_SECRET` | The shared secret, the **same one** used for sign-in (64 hex characters, used as literal text, never decoded). |
| `SSO_AUDIENCE` | Your app id. It is sent as `iss` so Captain's Tools knows who is sending. |
| `CT_NOTIFY_URL` | Captain's Tools' notify address as reachable from your container, for example `http://captains-tools:3000/api/v1/notify`. |

Put the two containers on a shared Docker network and use the container address, not a public URL.

If `SSO_SECRET` is not set, notifications are **off**: your app must carry on working normally, skip sending, and log that once at start-up. A missing secret must never stop your app starting, and a notification problem must never break the action the user was doing.

## 5. The request

```
POST {CT_NOTIFY_URL}
Content-Type: application/x-www-form-urlencoded

t=<token>
```

The body may also be JSON `{"t":"<token>"}` or the bare token. Maximum body size 32 KB. No cookies or other headers are needed.

### 5.1 The token

The token uses **exactly the same format as the sign-in tokens** in `sso/SSO-CLIENT-SPEC.md` section 3, so the same signing code works:

```
token     = base64url(payload) + "." + base64url(HMAC-SHA256(key = bytes(SSO_SECRET), message = base64url(payload)))
payload   = UTF-8 JSON object
```

base64url means the URL-safe alphabet with **no `=` padding**. The signature covers the **encoded** payload string, not the decoded JSON. Seconds, not milliseconds.

Envelope fields:

| Field | Required | Rules |
|---|---|---|
| `v` | yes | `1`. |
| `typ` | yes | Must be `"notify"`. Sign-in and sign-out tokens use `login` and `logout`; each endpoint refuses the others, so a notification can never log anyone in, and a login token can never send a notification. |
| `aud` | yes | Must be `"captainstools"`. |
| `iss` | yes | Your app id (your `SSO_AUDIENCE`). Must be a registered app. |
| `iat` | recommended | Unix seconds now. |
| `exp` | yes | Unix seconds. Use now + 60. Refused if expired (5 second skew allowed) or more than 600 seconds in the future. |
| `jti` | yes | A fresh random value for **every** token (for example 8 random bytes in hex). A token can be used once. |
| `event` | yes | The notification itself (section 5.2). |

Unknown envelope fields are ignored, never rejected.

### 5.2 The event

| Field | Required | Rules |
|---|---|---|
| `id` | yes | 8 to 64 characters from `A-Z a-z 0-9 . _ -`. Unique for each business event and **the same on every retry**. See section 7. A UUID is ideal. |
| `type` | yes | Lowercase dotted name, for example `quote.sent`. Letters, digits and underscores in each part, at least two parts, at most 60 characters. |
| `level` | yes | `low`, `medium` or `high` (lowercase). |
| `title` | yes | 1 to 100 characters, plain text, no line breaks. |
| `message` | no | Up to 500 characters, plain text. Line breaks allowed. |
| `to` | no | Who it concerns (section 5.3). |
| `link` | no | A **path inside your app**, starting with a single `/`, for example `/quotes/Q-1042`. Absolute URLs, `//` and backslashes are refused. |
| `at` | no | When it happened, RFC 3339 (for example `2026-11-09T10:15:00Z`). Defaults to when it was received. Refused if more than 5 minutes in the future. |
| `actor` | no | Who did it: `{"id":"7","name":"Noah"}`. `id` is the Captain's Tools user id from the sign-in token's `sub`. Use the verified session, never a value typed by the browser. |
| `ref` | no | The thing it is about: `{"kind":"quote","id":"Q-1042","label":"Smith Street fit-out"}`. `kind` is lowercase letters, digits and underscores (max 30), `id` up to 64, `label` up to 100. Used to group and filter the log later. |
| `meta` | no | Up to 10 small values for troubleshooting: keys are lowercase letters, digits and underscores; values are strings up to 100 characters, numbers or booleans. Never shown to people. **Never put secrets or personal data here.** |

Unknown event fields are ignored, never rejected.

Everything in `title` and `message` is shown as **plain text**. HTML and Markdown are not interpreted.

### 5.3 Who it concerns (`to`)

```json
"to": { "roles": ["project-manager", "director"], "users": ["7", "12"] }
```

* `roles`: role keys (up to 20). `users`: Captain's Tools user ids (up to 50), the same ids your app receives in the sign-in token's `sub`.
* Everyone named is notified: the people holding any listed role, plus the listed users, each counted once. Disabled accounts are skipped.
* People **cannot opt out or mute** an app. If they have not allowed desktop alerts on a browser, the notification still waits in their in-app list (section 8).
* Role keys (send these): `admin`, `director`, `hr-manager`, `project-manager`, `technical-bdm`, `estimator`, `sales`, `technician`, `apprentice`. Captain's Tools also accepts the display label ("Project Manager"), case-insensitively, but keys do not change when a label is reworded.
* Unknown roles or users are ignored for delivery and recorded in the log.
* If `to` is missing or names nobody who exists, a `medium` or `high` notification goes to **Admin** so it is never lost. The log says so.

### 5.4 Test vector

Use this to check your signing code before you send anything.

Secret (41 characters, taken literally): `test-secret-0123456789abcdef-test-secret`

Payload (one line, exactly as written):

```
{"v":1,"typ":"notify","aud":"captainstools","iss":"quoteregister","iat":1893455940,"exp":1893456000,"jti":"5d4c3b2a19080716","event":{"id":"3f2b8c1e-6a4d-4b7e-9c10-2d5e7a9b1c33","type":"quote.sent","level":"high","title":"Quote sent: Smith Street fit-out","message":"Quote Q-1042 was marked as sent to the client.","to":{"roles":["project-manager"],"users":["7"]},"link":"/quotes/Q-1042","at":"2029-12-31T23:58:30Z","actor":{"id":"7","name":"Noah"},"ref":{"kind":"quote","id":"Q-1042","label":"Smith Street fit-out"}}}
```

Token:

```
eyJ2IjoxLCJ0eXAiOiJub3RpZnkiLCJhdWQiOiJjYXB0YWluc3Rvb2xzIiwiaXNzIjoicXVvdGVyZWdpc3RlciIsImlhdCI6MTg5MzQ1NTk0MCwiZXhwIjoxODkzNDU2MDAwLCJqdGkiOiI1ZDRjM2IyYTE5MDgwNzE2IiwiZXZlbnQiOnsiaWQiOiIzZjJiOGMxZS02YTRkLTRiN2UtOWMxMC0yZDVlN2E5YjFjMzMiLCJ0eXBlIjoicXVvdGUuc2VudCIsImxldmVsIjoiaGlnaCIsInRpdGxlIjoiUXVvdGUgc2VudDogU21pdGggU3RyZWV0IGZpdC1vdXQiLCJtZXNzYWdlIjoiUXVvdGUgUS0xMDQyIHdhcyBtYXJrZWQgYXMgc2VudCB0byB0aGUgY2xpZW50LiIsInRvIjp7InJvbGVzIjpbInByb2plY3QtbWFuYWdlciJdLCJ1c2VycyI6WyI3Il19LCJsaW5rIjoiL3F1b3Rlcy9RLTEwNDIiLCJhdCI6IjIwMjktMTItMzFUMjM6NTg6MzBaIiwiYWN0b3IiOnsiaWQiOiI3IiwibmFtZSI6Ik5vYWgifSwicmVmIjp7ImtpbmQiOiJxdW90ZSIsImlkIjoiUS0xMDQyIiwibGFiZWwiOiJTbWl0aCBTdHJlZXQgZml0LW91dCJ9fX0._aui3T0PYyz42TaBb5gPQ2OQuGhAKhxvcvqA4js8-kw
```

Signature part: `_aui3T0PYyz42TaBb5gPQ2OQuGhAKhxvcvqA4js8-kw`

Its `exp` is in 2030, so a real receiver rejects it as "too far in the future". It is for testing the **signature step**. `go run . -offline` in `notify-conformance/` checks this vector, and the sign-in vectors, for you.

## 6. Responses

| HTTP | Body | Meaning | Retry? |
|---|---|---|---|
| 200 | `{"ok":true,"status":"accepted","id":"…","effective_level":"high","downgraded":false}` | Accepted. | No |
| 200 | `{"ok":true,"status":"duplicate",…}` | This event id was already received. Nothing more is done. | No |
| 400 | `{"ok":false,"error":"invalid_event","detail":"title"}` | The event breaks a rule. `detail` names the field. | **No**: fix the event |
| 401 | `{"ok":false,"error":"unauthorised"}` | The token was refused. The reason is deliberately not given. Check the secret, `iss`, `aud`, `typ`, expiry and your clock. | Slowly: usually a configuration problem someone will fix |
| 403 | `{"ok":false,"error":"app_disabled"}` | The app is known but its notifications are switched off in Captain's Tools. | Slowly |
| 413 | `{"ok":false,"error":"too_large"}` | Body over 32 KB. | **No** |
| 429 | `{"ok":false,"error":"rate_limited"}` plus `Retry-After` | Over this app's rate limit. | Yes, after `Retry-After` |
| 5xx, no answer | | Captain's Tools is down or busy. | Yes |

`effective_level` is the level after the cap. `downgraded` is `true` if it was lowered.

## 7. What your app must do

1. **Never block or fail the user's action.** Put the notification in a queue and send it in the background. If Captain's Tools is down, the user's save, status change or button click must still succeed.
2. **Keep a persistent queue** (a database table or a file, not memory), so a restart does not lose events.
3. **Make the event `id` come from the business event, not from the send attempt.** Create it once, when the thing happens (store a UUID with the status change, or derive it, for example `quote-Q-1042-sent-1`). Every retry reuses it, and Captain's Tools drops duplicates. Two different events must never share an id, and a retry must never invent a new one.
4. **Make a fresh token for every attempt** (new `jti`, new `iat`, new `exp`). Never retry with an old token.
5. **Time out after about 5 seconds** per attempt.
6. **Retry with backoff**, for these outcomes only:

   | Attempt | Wait before it |
   |---|---|
   | 1st retry | 5 seconds |
   | 2nd | 15 seconds |
   | 3rd | 1 minute |
   | 4th | 5 minutes |
   | 5th | 15 minutes |
   | 6th | 1 hour |
   | 7th | 3 hours |
   | 8th onwards | 6 hours |

   Give up when the event is more than **24 hours old**, and log that loudly in your own log. For `429`, wait at least `Retry-After`. Do not retry `400` or `413`.
7. **Never log tokens or the secret.** Log the event id, type, level and the result.
8. **Assume the message is read over someone's shoulder.** It appears on desktops and in emails. Keep passwords, tokens, and personal or financial details out of `title`, `message` and `meta`.
9. **Stay under your rate limit.** Combine chatty events into one notification.

The files in `examples/` do the signing, the single attempt, the outcome classification and the backoff schedule for you. You supply the queue.

## 8. What Captain's Tools does

Normative, so apps and the receiver agree. For each accepted notification, in order:

1. **Verify** the token: signature (constant time) first, then JSON, `typ`, `aud`, `exp`, `iss`, one-time `jti`. Any failure is `401`, with the reason in the log only.
2. **Check the app** is enabled (`403 app_disabled` if it is registered but switched off; an unregistered `iss` already failed step 1 with `401`) and under its **rate limit** (`429` if not).
3. **Validate the event** (`400` if invalid).
4. **De-duplicate** on the pair (`iss`, `event.id`). A repeat gets `200 duplicate` and is not delivered again.
5. **Apply the cap**: the effective level is the lower of the requested level and the app's cap.
6. **Resolve the recipients** (section 5.3).
7. **Write the log entry**, then reply to the sender.
8. **Deliver**, in the background, by the effective level's actions:
   * **In-app list** (Medium and High): a notification for each recipient, unread until they **open it** (click it in the list, or arrive through a desktop alert). A badge shows the unread count. This is the safety net: it works even if desktop alerts do not.
   * **Desktop alert** (Medium and High): a Web Push notification to each recipient's enrolled browsers. It works with the Captain's Tools tab closed, as long as the browser is running. Each person enrols a browser once by clicking Allow. Clicking an alert opens the **Captain's Tools notification list** (not the sending app directly), where the person can read it and press Open.
   * **Email** (High): Captain's Tools sends n8n a `notification.email` event naming each recipient, and an n8n workflow sends the emails. The recipients are the same people as the alert.
   * **Low**: nothing beyond the log.
9. **Log each delivery result** (in-app created, alert sent, alert failed, no browser enrolled, email requested).

Recipients cannot turn off apps or levels. An Admin can see which people have no browser enrolled for desktop alerts.

Your app cannot see delivery status (whether an alert popped up or an email went out). It can learn **read status** if read receipts are switched on for the app (section 14). Apart from receipts, Captain's Tools does not call you back.

### The open button and deep links

`link` is a path inside your app. The **Open** button in the notification list signs the person into your app (the normal sign-in described in `sso/SSO-CLIENT-SPEC.md`) and passes the path as an optional `next` field, so they land on the item. An app that does not support `next` lands on `/` instead. See `INTER-APP-SSO.md`, section "Deep links".

## 9. The inter-app log

Every interaction between an app and Captain's Tools is recorded, not only notifications: notifications received (accepted, duplicate, downgraded, rejected), each delivery result, and sign-in launches and sign-out calls. Each entry stores the time, app id, direction, kind, event id, event type, requested and effective level, actor, a reference to the thing it concerned, recipient count, outcome, and a small detail field. These are separate fields so the log can be filtered by app, event type, level or outcome.

Tokens and the secret are never stored. By default only Admin can read the log, and entries are removed after a retention period that an Admin sets (default 12 months).

Outcome names used in the log (v1): `accepted`, `duplicate`, `downgraded`, `invalid_event`, `rejected` (token refused; no app is trusted yet, so this is counted and sampled, not stored per request), `app_disabled`, `rate_limited`, `in_app_created`, `desktop_sent`, `desktop_failed`, `no_desktop_enrolled`, `email_requested`, `no_recipients_fallback_admin`, and, for read status sync (section 14): `receipt_sent`, `receipt_failed`, `receipt_dropped`, `ack_marked`, `ack_already_read`, `ack_not_found`, `status_query`.

## 10. Examples

A quote marked as sent:

```json
{
  "id": "3f2b8c1e-6a4d-4b7e-9c10-2d5e7a9b1c33",
  "type": "quote.sent",
  "level": "high",
  "title": "Quote sent: Smith Street fit-out",
  "message": "Quote Q-1042 was marked as sent to the client.",
  "to": { "roles": ["project-manager"], "users": ["7"] },
  "link": "/quotes/Q-1042",
  "at": "2026-11-09T10:15:00Z",
  "actor": { "id": "7", "name": "Noah" },
  "ref": { "kind": "quote", "id": "Q-1042", "label": "Smith Street fit-out" }
}
```

A routine record (log only):

```json
{ "id": "9c1d0e7a-2b34-4f56-8a90-1c2d3e4f5a6b", "type": "quote.draft_created", "level": "low",
  "title": "Draft quote created", "ref": { "kind": "quote", "id": "Q-1043" } }
```

Sending from Go (`examples/go/notify.go`):

```go
c := &notify.Client{URL: os.Getenv("CT_NOTIFY_URL"), Secret: os.Getenv("SSO_SECRET"), App: os.Getenv("SSO_AUDIENCE")}
outcome, status, err := c.Send(ctx, notify.Event{ID: eventID, Type: "quote.sent", Level: "high", Title: "Quote sent: Smith Street fit-out"})
// outcome: notify.Delivered, notify.Retry (use notify.Backoff) or notify.Drop
```

Sending from Node (`examples/node/notify.js`):

```js
const { send, backoffSeconds } = require('./notify');
const r = await send({ url: process.env.CT_NOTIFY_URL, secret: process.env.SSO_SECRET, app: process.env.SSO_AUDIENCE },
                     { id: eventId, type: 'quote.sent', level: 'high', title: 'Quote sent: Smith Street fit-out' });
// r.outcome: 'delivered', 'retry' (use backoffSeconds) or 'drop'
```

## 11. Testing and going live

1. **Signing:** `cd notify-conformance && go run . -offline`. It checks your signing against the published vectors with no network. Do this first.
2. **Without Captain's Tools:** `node reference-receiver.js` runs a small stand-in receiver on port 3999. Point `CT_NOTIFY_URL` at `http://localhost:3999/api/v1/notify` and try your app. It is for testing only and delivers nothing.
3. **Conformance:** with the app registered in a Captain's Tools you can test against, at cap `low`:
   ```
   SSO_SECRET=<secret> go run . -url http://<host>:3000/api/v1/notify -app <your app id> -cap low
   ```
   It sends 21 checks (valid, duplicate, replay, wrong secret, wrong type, expired, bad fields, over-cap), then 12 checks of the ack and status endpoints (section 14). Every test event is `conformance.test` at level `low`, so it creates log entries only: no alerts or emails. All must pass. Apps that adopt read status sync also run the `-receipt-url` checks against their own receipt endpoint; see `notify-conformance/README.md`.

Go-live checklist for a sending app:

- [ ] Reads `SSO_SECRET`, `SSO_AUDIENCE`, `CT_NOTIFY_URL`; notifications off (not a crash) when the secret is unset.
- [ ] Signing matches the test vector (`-offline` passes).
- [ ] Sends from a **persistent queue** in the background; the user's action never waits on it.
- [ ] Event `id` created once per business event and reused on every retry.
- [ ] Fresh `jti`, `iat`, `exp` on every attempt; `exp` is now + 60.
- [ ] Retries only on network errors, 5xx, 429, 401 and 403, with the backoff table, giving up after 24 hours; never retries 400 or 413.
- [ ] Levels chosen honestly; no telemetry-style events; no secrets or personal data in `title`, `message` or `meta`.
- [ ] `link` is a path inside the app, or omitted.
- [ ] Tokens and the secret never appear in logs.
- [ ] Conformance script passes with no failures (run with `-cap low` so every check runs) against a test instance.
- [ ] Registered in Captain's Tools (Admin › Inter-app log, after setting the SSO audience in Admin › Tools), notifications on, cap set by an Admin.
- [ ] If the app uses read status sync: the checklist at the end of section 14 is complete.

## 12. Security notes

* **One shared secret.** Notifications reuse the sign-in secret, so anyone holding it can mint a sign-in for any tool **and** send notifications as any app. The per-app level cap and rate limit are only as strong as that trust, because an app holding the secret could claim another app's id. Keep the secret in each container's environment or secrets file, never in a repository, an image, a chat or a ticket. If it may have leaked, rotate it everywhere (`sso/SSO-OPERATIONS.md` section 6).
* **Purpose is tagged.** `typ` keeps notifications, sign-ins and sign-outs apart even though they share a key. Each endpoint refuses the others.
* **Links cannot lead off-site.** Only paths inside the registered app are accepted, so a notification cannot be used to send people to another site.
* **Plain text only.** `title` and `message` are never interpreted as HTML.
* **Clocks.** Hosts must agree on the time (5 second skew allowed). A wrong clock causes `401` on every send.
* **Do not log tokens or the secret.** Do not echo the reason for a `401` to anyone.

## 13. Changing the contract

The same rules as the sign-in token:

* **Add optional fields freely.** Receivers and senders ignore fields they do not know. Never rename, remove, retype or reinterpret an existing field.
* Keep `v` at `1` while changes are additive. Bump it only for a breaking change, and then support both versions until every app has moved.
* New kinds of token use a new `typ`. Anything that does not recognise it refuses it, which is the safe result.
* If a field must become **required**, upgrade the senders first, then the receiver.
* Master copy changes go into Captain's Tools' `docs/standards/` first, with an entry below, and are then copied into each app.

## 14. Read status sync (added in standards set 1.1)

This section is an **additive extension** of contract v1: nothing above changes, and an app that ignores it keeps working exactly as before. Use it when people should see, in your app, that a notification has been read, and when opening an item in your app should clear the notification in Captain's Tools.

### 14.1 What it does

* A person reads a notification in Captain's Tools (they click it in the list or arrive from a desktop alert). Captain's Tools marks it read and tells your app (a **receipt**). Your app shows the event as **Read by Noah, 10:42** next to the thing it was about, and the sender sees it.
* A person opens the item in your app directly (without going through Captain's Tools). Your app tells Captain's Tools (an **ack**), and that person's notification about the item is marked read in Captain's Tools too.
* If your app was offline for a while, it can ask Captain's Tools what was read (a **status** query) to catch up.

Read is **one-way and permanent**: a notification never goes back to unread.

Only notifications that created an **in-app list entry** have a read state. By default that means events whose effective level is Medium or High. A Low event is log-only: it has no read state, and your app should show it as "Logged" rather than "Unread".

### 14.2 Three new token types

All use the **same token format and secret** as section 5.1. Each endpoint accepts only its own `typ`.

| `typ` | Sent by | Sent to | `iss` | `aud` | Carries |
|---|---|---|---|---|---|
| `receipt` | Captain's Tools | Your app: `POST <app address>/ct/receipt` | `captainstools` | your app id | `receipt` object (14.3) |
| `ack` | Your app | `POST /api/v1/notify/ack` (the notify address plus `/ack`) | your app id | `captainstools` | `ack` object (14.4) |
| `status` | Your app | `POST /api/v1/notify/status` (the notify address plus `/status`) | your app id | `captainstools` | `status` object (14.5) |

Envelope rules are the same as for `notify`: `v` is 1, `exp` is now + 60 (refused if expired or more than 600 seconds ahead), `jti` is fresh for every token and single use, unknown fields are ignored.

### 14.3 Receipts: Captain's Tools to your app

```
POST <your app address>/ct/receipt
t=<token>        (form, JSON {"t":"…"} or bare token, as in section 5)
```

`receipt` object:

| Field | Meaning |
|---|---|
| `event_id` | The `event.id` your app sent. |
| `state` | `"read"`. Your app **ignores states it does not know**, so more can be added later. |
| `by` | `{"id":"7","name":"Noah"}`: who read it. `id` is the Captain's Tools user id (the sign-in token's `sub`). |
| `at` | When they read it, RFC 3339. |
| `via` | `"captainstools"`. (An ack from your own app is never echoed back to you.) |
| `recipients` | How many people have an in-app entry for this event. |
| `read` | How many of them have now read it. |

Your app **must**:

1. Verify the token as it verifies a sign-in token: signature first (constant time), then `typ` is `receipt`, `aud` is your app id, `iss` is `captainstools`, `exp`, and a single-use `jti`. Failure is `401` with no detail.
2. Record `(event_id, by.id, at)`. **Idempotent**: the same receipt twice is the same result, and an earlier `at` wins.
3. Reply as follows.

| Your reply | Meaning to Captain's Tools |
|---|---|
| `200 {"ok":true,"status":"recorded"}` | Stored. Done. |
| `200 {"ok":true,"status":"duplicate"}` | Already had it. Done. |
| `200 {"ok":true,"status":"unknown_event"}` | You have no such event (for example, you deleted it). Done: no retry. |
| `400` | The receipt is malformed. Done: no retry. |
| `401`, `403`, `404`, `429`, `5xx`, no answer | Captain's Tools retries (14.6). |

Receipts reach your app only if an Admin has switched **Read receipts** on for it in Captain's Tools. Switch it on **after** your endpoint works: it is off by default, so an app without the endpoint is never sent failing requests.

### 14.4 Acks: your app to Captain's Tools

When a signed-in person opens an item in your app that you sent a notification about, tell Captain's Tools.

```
POST <CT_NOTIFY_URL>/ack
t=<token>
```

`ack` object:

| Field | Required | Meaning |
|---|---|---|
| `ref` | one of `ref` or `event_id` | `{"kind":"quote","id":"Q-1042"}`: the same `kind` and `id` you used as `ref` when sending. Marks that person's unread notifications **from your app about that thing**. Use this: you do not need to track event ids. |
| `event_id` | one of `ref` or `event_id` | Marks one specific event. |
| `by` | yes | `{"id":"7"}`: the person who opened the item. Take it from the **verified session** (the sign-in token's `sub`), never from the browser. |
| `at` | no | When they opened it, RFC 3339. Defaults to when received. |

Captain's Tools only ever marks notifications that **belong to that person and to your app**. Anything else is simply not found.

Responses:

| HTTP | Body | Meaning |
|---|---|---|
| 200 | `{"ok":true,"status":"marked","marked":1,"events":["…"]}` | Marked. `events` lists the event ids now read, so your app can update its own record. |
| 200 | `{"ok":true,"status":"already_read","marked":0,"events":[]}` | Nothing was unread. |
| 200 | `{"ok":true,"status":"not_found","marked":0,"events":[]}` | No notification from your app about that, for that person. Not an error. |
| 400, 401, 403, 413, 429, 5xx | as in section 6 | Same retry rules as sending. |

Your app **should**: send acks from its **persistent queue** in the background (a slow or offline Captain's Tools must never slow down opening the page); skip the call unless your app really did send a notification about that item recently; and send **at most one ack per person per item per hour** (the example code includes a small guard). An ack by `event_id`, for an app's own bell, is sent once per person per event instead (14.10). Acks count towards the app's rate limit.

### 14.5 Status: catching up

```
POST <CT_NOTIFY_URL>/status
t=<token>      status object: {"events":["<event id>", …]}  (1 to 100 ids)
```

Response `200`:

```
{"ok":true,"events":[
  {"id":"…","state":"read","recipients":2,"read":1,"readers":[{"id":"7","at":"2026-11-09T10:42:10Z"}]},
  {"id":"…","state":"unread","recipients":1,"read":0,"readers":[]},
  {"id":"…","state":"no_inbox"},
  {"id":"…","state":"unknown"}
]}
```

`state` is `read` if at least one recipient has read it, `unread` if none has, `no_inbox` if it was log-only, and `unknown` if Captain's Tools has no such event from your app. Use this after downtime, or on a schedule (every few minutes at most, in batches), for events your app still shows as unread. It is a safety net, not a replacement for receipts.

### 14.6 What Captain's Tools does

1. **Receipts** are created when a notification is marked read (by the person in Captain's Tools, or by an ack from a **different** source). They are sent from a persistent outbox by the worker, never in the person's request. Retries follow the same schedule as section 7 (5 s, 15 s, 1 min, 5 min, 15 min, 1 h, 3 h, then 6 h) for up to 24 hours. Each attempt has a new token.
2. An ack marks the person's notification read **in Captain's Tools**, so the unread badge and list change for them (live, when live updates are on), and it does **not** send a receipt back to the app that made the ack.
3. Everything is logged (section 9) with the outcome names listed there. Tokens are never stored.
4. Registry settings per app, on Admin › Inter-app log: **Read receipts** (off by default) and the app's **address** for receipts (the same address Captain's Tools already uses to reach the app for sign-out).

### 14.7 What your app shows

* On the thing the notification was about (and in any "sent notifications" view): **Sent**, then **Read by Noah, 10:42** (or **Read by 1 of 2** when several people were notified). **Logged** for Low events. Never "Unread" for an event that has no in-app entry.
* The sender sees the same. Showing who has **not** read it is allowed but should be factual ("Not read yet"), not a nag.
* Show times in the person's local time, as in the rest of the app.

### 14.8 Test vectors

Secret as in section 5.4: `test-secret-0123456789abcdef-test-secret`. Both tokens have `exp` in 2030, so a real receiver rejects them as too far in the future: they test the **signature step** (`go run . -offline` checks them).

Receipt payload:

```
{"v":1,"typ":"receipt","aud":"quoteregister","iss":"captainstools","iat":1893455940,"exp":1893456000,"jti":"a1b2c3d4e5f60718","receipt":{"event_id":"3f2b8c1e-6a4d-4b7e-9c10-2d5e7a9b1c33","state":"read","by":{"id":"7","name":"Noah"},"at":"2029-12-31T23:59:10Z","via":"captainstools","read":1,"recipients":2}}
```

Receipt token:

```
eyJ2IjoxLCJ0eXAiOiJyZWNlaXB0IiwiYXVkIjoicXVvdGVyZWdpc3RlciIsImlzcyI6ImNhcHRhaW5zdG9vbHMiLCJpYXQiOjE4OTM0NTU5NDAsImV4cCI6MTg5MzQ1NjAwMCwianRpIjoiYTFiMmMzZDRlNWY2MDcxOCIsInJlY2VpcHQiOnsiZXZlbnRfaWQiOiIzZjJiOGMxZS02YTRkLTRiN2UtOWMxMC0yZDVlN2E5YjFjMzMiLCJzdGF0ZSI6InJlYWQiLCJieSI6eyJpZCI6IjciLCJuYW1lIjoiTm9haCJ9LCJhdCI6IjIwMjktMTItMzFUMjM6NTk6MTBaIiwidmlhIjoiY2FwdGFpbnN0b29scyIsInJlYWQiOjEsInJlY2lwaWVudHMiOjJ9fQ.fcMLp29275mQzqDzy3wtcKMzFWq1QNXMy8UqSiMY898
```

Ack payload:

```
{"v":1,"typ":"ack","aud":"captainstools","iss":"quoteregister","iat":1893455940,"exp":1893456000,"jti":"7e6d5c4b3a291807","ack":{"ref":{"kind":"quote","id":"Q-1042"},"by":{"id":"7"},"at":"2029-12-31T23:59:20Z"}}
```

Ack token:

```
eyJ2IjoxLCJ0eXAiOiJhY2siLCJhdWQiOiJjYXB0YWluc3Rvb2xzIiwiaXNzIjoicXVvdGVyZWdpc3RlciIsImlhdCI6MTg5MzQ1NTk0MCwiZXhwIjoxODkzNDU2MDAwLCJqdGkiOiI3ZTZkNWM0YjNhMjkxODA3IiwiYWNrIjp7InJlZiI6eyJraW5kIjoicXVvdGUiLCJpZCI6IlEtMTA0MiJ9LCJieSI6eyJpZCI6IjcifSwiYXQiOiIyMDI5LTEyLTMxVDIzOjU5OjIwWiJ9fQ.8LoaL4EM5sLpyJBxhwAKGrEtlsuvZplnouwn0uwVLSk
```

### 14.9 Checklist for an app that adopts read status sync

- [ ] `POST /ct/receipt` verifies signature, `typ` `receipt`, `aud` (this app), `iss` `captainstools`, `exp` and single-use `jti`; replies exactly as in 14.3.
- [ ] Receipts are idempotent; unknown events get `200 unknown_event`; unknown `state` values are ignored.
- [ ] Read status is shown on the item and to the sender (14.7); Low events show **Logged**.
- [ ] Opening an item that had a notification sends an ack by `ref` from the persistent queue, using the verified session's `sub`, at most once per person per item per hour.
- [ ] Optional: a status query on a schedule for events still shown as unread.
- [ ] Receipt and ack tokens and the secret never appear in logs.
- [ ] `go run . -offline` passes with the receipt and ack vectors; the ack checks and `-receipt-url` in `notify-conformance/` pass.
- [ ] If the app has its own bell or inbox: the rules in 14.10 are followed (event id stored on each bell entry, ack by `event_id` once per person per event, a receipt clears the bell entry, no duplicate notifications).
- [ ] Only then: an Admin switches **Read receipts** on for the app.

### 14.10 Apps that keep their own bell or inbox

Some apps show their own notification list (a bell) to their own users, as well as the one in Captain's Tools. That is fine, but it is **one event with two views**, not two notifications. Read in either place must clear both.

1. **Store the event id** against every bell entry you create for an event you also send to Captain's Tools (the same `event.id`, section 5.2). That is the link.
2. **Read in your bell:** mark it read in your app at once, then queue an **ack by `event_id`** (14.4) for that person, from the persistent queue, in the background. Send it **once per person per event** (not once an hour): after Captain's Tools answers `marked`, `already_read` or `not_found`, never send it again for that pair. Use the verified session's `sub` as `by.id`. Reading in the bell must never wait on Captain's Tools.
3. **Read in Captain's Tools:** the receipt (14.3) names the event and the person. Mark the bell entry for that person read, so your badge clears too. If you have no bell entry for that person (they were notified through a role you do not track), just record the read for display (14.7).
4. **Do not ack Low events.** They have no entry in Captain's Tools, so the answer would be `not_found`. (If your app does not know its cap, an ack for an event that turns out to be log-only is harmless: it answers `not_found`.)
5. **Do not make two notifications.** If a person is tagged, send one event to Captain's Tools and show your own bell entry for the same event. Do not create a second, separate notification for the same thing.
6. If your bell shows entries for events you **did not** send to Captain's Tools, they are yours alone: nothing in this section applies to them.

## 15. Changelog

| Version | Date | Change |
|---|---|---|
| 1 | 2026-11-09 | First version: three levels, per-app cap and rate limit, signed `notify` token, persistent-queue rules, inter-app log. |
| 1 (set 1.1) | 2026-11-11 | Added read status sync (section 14): `receipt`, `ack` and `status` token types. Additive: no existing field or behaviour changed. |
| 1 (set 1.2) | 2026-11-11 | Added 14.10 (apps with their own bell or inbox: ack by `event_id`, receipts clear the bell). Clarification only: no token, field or endpoint changed. |
