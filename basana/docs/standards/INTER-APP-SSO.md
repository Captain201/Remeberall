# Inter-app sign-in (SSO): overview and extensions

> **Standards set:** Captain internal apps · **Document:** `INTER-APP-SSO.md` · **Protocol version:** 1 · **Issued:** 2026-11-09
> Master copy: `docs/standards/` in the Captain's Tools repository. Read `README.md` first.

## 1. What is in this set

The sign-in protocol was written before this standards set and is already live in Captain's Tools. Its documents are kept here **unchanged** in `sso/`, so there is one place to find every inter-app rule. This file ties them together and records the notes and extensions that came after them.

| File | Who reads it | What it is |
|---|---|---|
| `sso/SSO-CLIENT-SPEC.md` | The developer (or Claude) of **any app** that accepts the sign-in | The contract: token format, test vector, the endpoints an app must provide, access levels, logout, sessions. **This is the authority.** |
| `sso/SSO-OPERATIONS.md` | Whoever runs Captain's Tools | The secret, adding a tool, the settings each tool needs, rollout order, how sign-out works, rotating the secret. |
| `sso/SSO-CAPTAINS-TOOLS-SERVER.md` | Historical | The original design brief for Captain's Tools' side. It has been built. Current behaviour is in the operations guide and `docs/SCOPE.md`. If it disagrees with the client spec, the client spec wins. |

## 2. How it works, in brief

1. A person signs in to Captain's Tools (password and 2FA). That is the only sign-in.
2. They click a tool on the Tools page. Captain's Tools checks their access, makes a short-lived (about 60 seconds), single-use **signed token**, and posts it to the tool's `POST /sso`.
3. The tool checks the signature, audience, expiry and one-time use, starts its own session, and redirects to its home page.
4. When the person signs out of Captain's Tools (or is disabled, loses access, or times out), Captain's Tools calls each tool's `POST /sso/logout` so the sessions end promptly.

The tool keeps no accounts or passwords.

## 3. One secret, six kinds of token

Sign-in, notifications and read status sync share **one secret** (`SSO_SECRET`) and one token format. What keeps them apart is the `typ` field. Each endpoint accepts only its own type and refuses the rest.

| `typ` | Sent by | Sent to | `aud` | Purpose |
|---|---|---|---|---|
| `login` | Captain's Tools | The tool: `POST /sso` | the tool's app id | Sign someone in. |
| `logout` | Captain's Tools | The tool: `POST /sso/logout` | the tool's app id | End someone's sessions. |
| `notify` | An app | Captain's Tools: `POST /api/v1/notify` | `captainstools` | Report an event. Carries an `iss` (the app's id) and an `event`. See `INTER-APP-NOTIFICATIONS.md`. |
| `ack` | An app | Captain's Tools: `POST /api/v1/notify/ack` | `captainstools` | Say a person opened an item, so their notification is marked read (`INTER-APP-NOTIFICATIONS.md` section 14). |
| `status` | An app | Captain's Tools: `POST /api/v1/notify/status` | `captainstools` | Ask which of the app's events were read (section 14). |
| `receipt` | Captain's Tools | The app: `POST /ct/receipt` | the app's id | Tell the app a notification was read (section 14). `iss` is `captainstools`. |

Rotating the secret therefore affects all of them at once (`sso/SSO-OPERATIONS.md` section 6).

## 4. Notes on the existing documents

These do not change the protocol. They flag where the older text has gone stale.

1. **Role labels.** The client spec's examples use the label `Manager`. In Captain's Tools that role is now **Project Manager**, and there are nine roles: Admin, Director, HR Manager, Project Manager, Technical BDM, Estimator, Sales, Technician, Apprentice. The `role` claim carries the label of the person's highest role in that order. **Apps must base permissions on the `access` claim (`viewer` or `editor`), not on `role`.** The fallback lists in the spec (`SSO_EDITOR_ROLES` and so on) only apply when a token has no `access` field, and an old list that says `manager` should be updated to `project manager`. People with the five newer roles get **no** tool access until an Admin grants it.
2. **The token's `role` is informational.** The spec says so, and apps should keep treating it that way, because role labels can be reworded.
3. **Cookie names** must be distinctive per tool, because cookies are shared across ports on one host (the spec says this; it is the usual cause of "I'm signed in to the wrong tool").

## 5. Deep links (`next`): additive extension, proposed

**Status: proposed for protocol version 1 (additive). Not yet implemented in Captain's Tools or in any tool.** Until it is, the Open button in the notification list lands on the tool's home page (`/`), which is safe.

**Why:** a notification such as "Quote Q-1042 was sent" should open that quote, not the tool's home page.

**What:** the `login` token gains one **optional** field.

| Field | Type | Notes |
|---|---|---|
| `next` | string | A path inside the tool where the person should land, for example `/quotes/Q-1042`. It is **signed**, so it cannot be tampered with. |

Rules (these follow the spec's rule that senders only **add optional fields**, and that old receivers **ignore unknown fields**, so a tool that does not know `next` still lands on `/`):

* **Captain's Tools** sets `next` only when it came from a notification's `link` (or an explicit launch request), and only after validating it: it must start with a single `/`, must not start with `//`, must contain no backslash or control characters, and be at most 500 characters. Anything else is dropped and the person lands on `/`. The launch route accepts it as `GET /launch/<app id>?next=<path>`.
* **A tool** that supports `next`, after it has verified the token and created the session, redirects (`303`) to `next` instead of `/`, **only if** it passes the same check (starts with a single `/`, no `//`, no backslash, no scheme, no control characters). Otherwise it redirects to `/`. The tool still enforces the person's permissions on the landing page.
* `next` is relative to the tool's own web address, including any path prefix.
* No other field changes meaning. `next` never grants access: the token's checks, `aud`, `exp` and `jti` all apply as before.

Checklist for a tool adding `next`: valid path lands there; a bad path (`//evil.example`, `https://evil.example`, `/\evil`, a very long path) lands on `/`; a token without `next` still lands on `/`.

## 6. Changing the protocol

Follow section 9 of the client spec: **add optional fields; never rename, remove, retype or reinterpret one; new token kinds get a new `typ`; keep `v` at 1 while changes are additive.** Record every change here and in the changelog below, and update the test vectors and `notify-conformance/` in the same change.

## 7. Changelog

| Version | Date | Change |
|---|---|---|
| 1 | 2026-11-09 | The existing SSO documents were brought into the standards set unchanged. Added the token-type table, notes on role labels, and the proposed `next` deep-link field. |
| 1 (set 1.1) | 2026-11-11 | Added the `ack`, `status` and `receipt` token types for read status sync. Additive. |
