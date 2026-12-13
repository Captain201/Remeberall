# App baseline: the minimum for any app that works with Captain's Tools

> **Standards set:** Captain internal apps · **Document:** `APP-BASELINE.md` · **Version:** 1 · **Issued:** 2026-11-09
> Master copy: `docs/standards/` in the Captain's Tools repository. Read `README.md` first.

## 1. Purpose

Every internal app should be built, run, updated and secured the same way, so that one person can look after all of them and a new app does not bring a new set of surprises. This is the minimum. An app may do more, never less.

It applies to any new standalone app (a quoting register, a rack builder, a job tracker) and to existing apps when they are next changed. The words **must** and **must not** are meant literally. A checklist is at the end (section 13).

## 2. The repository

Every app's repository **must** contain:

* `README.md`: what the app is, how to run it locally, every environment variable, the port, where its data lives, how to back up and restore it, and how to release it.
* `docs/standards/`: an unmodified copy of this folder, including its `VERSION` file. Never edit the copy. Changes go into the master in the Captain's Tools repository (see `README.md`).
* `.env.example`: every environment variable with a comment and a **fake** value. Never a real secret.
* `.gitignore` covering at least `.env`, the data folder, image tar files, exports and recovery-code files.
* Tests, run before every release (section 11).

## 3. Configuration and secrets

* Configuration is by **environment variables** only. No config files with secrets, and no secrets in code.
* The app **must fail fast** with a clear message when a required setting is missing or malformed (for example a key of the wrong length), rather than starting half-configured.
* Optional features **must switch off cleanly** when their setting is empty. The clearest case: with no `SSO_SECRET`, sign-in and notifications are off and the app still runs.
* Use the **standard names** for the shared settings:

  | Variable | Meaning |
  |---|---|
  | `SSO_SECRET` | The shared secret for sign-in and notifications (64 hex characters, used as literal text). |
  | `SSO_AUDIENCE` | This app's id, for example `quoteregister`. Lowercase letters, digits and hyphens. |
  | `SSO_LOGIN_URL` | Captain's Tools' address, for the "sign in" button. |
  | `SSO_SESSION_HOURS` | Session length, default 12. |
  | `CT_NOTIFY_URL` | Captain's Tools' notify address, as reached from this app's container. |
  | `APP_URL` | The address people use to reach this app. |
  | `PORT` | The port the app listens on inside the container. |
  | `DATA_DIR` | Where all persistent data lives (section 7). |
  | `TZ` | `Australia/Brisbane`. |

* Secrets live in the container's environment or a secrets file on the machine. **Never** in Git, an image, a log, a chat, a ticket or a prompt.
* To generate a secret on Windows without `openssl`:
  ```powershell
  $b = New-Object byte[] 32; [Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($b); -join ($b | ForEach-Object { $_.ToString('x2') })
  ```
  Use a cryptographic generator, never `Get-Random` or a hand-typed value.
* An encryption key that protects stored data must **never be changed** once data exists, and a lost key means lost data. Say so in the app's README, and keep a copy of the production `.env` somewhere that is not the server.

## 4. Sign-in and permissions

* The app **must not** keep its own accounts or passwords. People sign in to Captain's Tools and arrive through single sign-on: follow `INTER-APP-SSO.md` and `sso/SSO-CLIENT-SPEC.md` exactly, and pass its test vector.
* With SSO switched off (no secret), the app may run open, as it did before, but **only** on the office network.
* Permissions are `viewer` and `editor` (more levels can be added later). **Enforce them on the server**: a viewer's write request is refused with 403 whatever the screen shows.
* The app **must** answer `POST /sso` and `POST /sso/logout` as the client spec says, so signing out of Captain's Tools signs people out of the app.
* Stamp changes with the verified session's `sub` and `name`, never a value the browser sent.

## 5. Notifications

If the app has events that management should hear about, it **must** send them through the contract in `INTER-APP-NOTIFICATIONS.md`: signed, from a persistent queue, with a stable event id, and never blocking the user's action. It **must not** send email, desktop alerts or messages to people by any other route. Captain's Tools decides who hears what.

An app that sends notifications about **items people open** (a quote, a job, a ticket) **should** also adopt read status sync (`INTER-APP-NOTIFICATIONS.md` section 14): it shows who has read a notification next to the item, and tells Captain's Tools when someone opens the item directly, so the two stay in step. It is optional for apps whose notifications have no item to open. The app's `POST /ct/receipt` endpoint is part of its public surface: it takes only signed `receipt` tokens, and answers nothing else.

## 6. Packaging and running

* One image per app, built with `docker compose build`, named `<app>:latest` and also tagged `<app>:<version>`.
* The image **must** accept a `GIT_SHA` build argument, so the running commit can be shown.
* Run as a **non-root** user. Drop every Linux capability the app does not need.
* The app listens on `PORT` over plain HTTP inside the container. HTTPS is handled by the reverse proxy (Nginx Proxy Manager). Raise the proxy's upload limit if the app takes uploads (`client_max_body_size`).
* Expose ports to the office network only. Nothing is published to the internet.
* Containers that call each other (an app and Captain's Tools) share a Docker network and use container addresses, not public URLs.
* Include a Docker `HEALTHCHECK` that uses the health endpoint (section 8).
* The image can be moved with `docker save` and `docker load`, so it can be updated without a registry. Tars are never committed.

## 7. Data and backups

* **All** persistent data lives under `DATA_DIR`, mounted from the host (`./data`). Nothing important lives inside the container.
* If the app uses a database, take a nightly backup into `DATA_DIR/backups`, with a stated retention. Database dumps do **not** include uploaded files: back up the uploads folder too.
* Document the restore steps in the README and test them once.
* Copying `DATA_DIR` off the machine is a decision for the owner. State in the README that backups left on the same machine are not safe from that machine failing.
* No real data in the repository, in test fixtures, or in screenshots.

## 8. Health and version

* `GET /api/health` is **public** and returns `{"ok":true}` and nothing else. It reveals no version, configuration or data.
* The running **version and short commit** are shown to signed-in users (a footer or an Admin page) and printed in the start-up log line. If the app offers `GET /api/version`, it requires a session.
* The version number shown **must** equal the release tag.

## 9. Versioning and releases

* Semantic versions: a fix is `x.y.z`, a feature is `x.y`, a breaking change is `x`. Tags are annotated and named `vX.Y.Z`. A tag is never moved or deleted once pushed.
* The version has **one** source (for example `package.json`, a `VERSION` file, or a value set at build time from the tag), and a release sets it **before** building so the label matches the tag.
* Follow the release procedure in `CAPTAINS-TOOLS-DEVELOPMENT-RULES.md` section 10 (bump, tag, push, build with `GIT_SHA`, save the tar outside the repository, hash it, copy backups, tag the old image as the rollback, load, recreate, verify). Adapt only the names.
* Keep the previous image tagged `rollback-<version>` until the new release has been stable for a while.

## 10. Logging and time

* One line per event on standard output, with a bracketed component name (`[queue]`, `[sso]`, `[notify]`). Log the app version and commit at start-up.
* **Never** log tokens, cookies, secrets, passwords or personal data.
* For anything that talks to another app, log the app id, event id and result, so a problem can be traced from either side.
* Hosts keep correct time (NTP). A wrong clock makes every signed request fail. Set `TZ=Australia/Brisbane`.
* Dates people enter are **date-only** and are stored as entered. Times sent between apps are RFC 3339.

## 11. Security and testing

* Validate every input on the server. Return generic errors to the browser and keep detail in the log.
* Cookies are `HttpOnly`, `SameSite=Lax`, with a name **distinctive to the app** (cookies are shared across ports on one host), and `Secure` wherever the app is served over HTTPS.
* Compare secrets and signatures in constant time. Verify a signature **before** reading anything it protects.
* Pin dependencies and update them on purpose. Remove debug routes and verbose errors from production builds.
* Tests **must** cover permissions (a viewer cannot write, a signed-out request is refused with 401) and the contracts: the SSO test vector, and for apps that notify, the conformance script in `notify-conformance/`.

## 12. What the README must say

Besides the list in section 2: the app id; which Captain's Tools settings it needs (Admin › Tools entry, notifications on, the highest level); the events it sends and each one's level and why; how to run the standards' test scripts; and who to contact.

## 13. New-app checklist

- [ ] Repository has `README.md`, `.env.example`, `.gitignore`, tests and `docs/standards/` (unmodified, with `VERSION`).
- [ ] All settings are environment variables; bad or missing required settings stop start-up with a clear message; optional features switch off cleanly.
- [ ] No secrets in Git, the image or logs. The production `.env` has a safe copy outside the server.
- [ ] Sign-in through SSO per the client spec: `POST /sso`, `POST /sso/logout`, the test vector passes, viewer is enforced on the server.
- [ ] If the app shows items people can be notified about: read status sync is built to section 14 of the contract and its checklist is complete.
- [ ] Notifications (if any) follow the contract; the conformance script reports no failures (run it with `-cap low` so all 21 checks run; at other caps the cap check is skipped).
- [ ] Non-root container, `GIT_SHA` build argument, health check, `DATA_DIR` mounted from the host.
- [ ] `GET /api/health` is public and minimal; version and commit shown to signed-in users and in the start-up log.
- [ ] Backups run and the restore steps are written and tested; uploads are covered.
- [ ] Release procedure followed: version equals tag, annotated tag, tar saved outside the repository, rollback image kept.
- [ ] Registered in Captain's Tools (Admin › Tools) with the matching app id, access set per person, notifications and cap set by an Admin.

## 14. Changelog

| Version | Date | Change |
|---|---|---|
| 1 | 2026-11-09 | First version. |
| 1 (set 1.1) | 2026-11-11 | Section 5 and the checklist mention read status sync (optional). |
