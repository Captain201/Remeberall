# Captain's Tools: development rules

> **Standards set:** Captain internal apps · **Document:** `CAPTAINS-TOOLS-DEVELOPMENT-RULES.md` · **Version:** 1 · **Issued:** 2026-11-09
> Master copy: `docs/standards/` in the Captain's Tools repository.

## 1. Who this is for

Anyone who changes Captain's Tools: the owner, another developer, or Claude Code working from a prompt. It is written so that Claude Code can follow it. `CLAUDE.md` in the repository must point here, and where `CLAUDE.md` or `docs/SCOPE.md` disagree with the **code**, the code is right and the document gets fixed in the same change.

Captain's Tools holds sensitive staff information. The rules in section 2 exist because a mistake here is not just a bug: it can expose someone's personal or employment record.

## 2. The non-negotiables

1. **Enforce access on the server.** Hiding a button is cosmetic. Every page, action, API route, export and PDF checks permission on the server, through the central authorisation helper.
2. **Deny by default.** A new role, capability or feature has **no access** until it is granted explicitly. Feature code asks `can(user, capability)`. It never compares role names. Beware any check that says "any signed-in user" or "anyone except X": new roles slip through those.
3. **Staff data never leaves the office server.** No real staff, HR or issue data in prompts, chats, tickets, screenshots, test fixtures, seed files or Git. Test with invented data.
4. **No secrets in Git, images, logs, chats or prompts.** `.env` is never committed. Recovery-code files, tar files and exports stay out of the repository (keep them in `.gitignore`). `STAFF_FILE_ENCRYPTION_KEY` and `TOTP_ENCRYPTION_KEY` can never be recovered if lost and must never be changed once data exists. `SSO_SECRET` is shared across apps.
5. **Never edit or delete a migration that has been applied or pushed.** Add a new one. A new migration folder must sort after the newest existing one.
6. **Never force-push `main`, rewrite pushed history, or move or delete a pushed tag.** A wrong release is fixed by a new, higher version.
7. **Nothing is committed until a person has tested it** on the local Docker build. Claude Code must not commit or push until told to.
8. **Records are archived, never hard-deleted.** The audit log is append-only. Meaningful actions are audit-logged. Never log secrets, tokens or the contents of "the vent" (which is never stored, logged, exported or sent).
9. **Dates are date-only values on the Australia/Brisbane calendar**, stored as entered and never recalculated or shifted through UTC.
10. **A change is not finished without tests and a `docs/SCOPE.md` update.**

## 3. Environments and data

| | Local (testing) | Office (production) |
|---|---|---|
| Where | The developer's Windows PC, Docker Desktop | The office server (DietPi), Docker managed in Dockhand |
| Address | `http://localhost:3000` | The office HTTPS address, behind Nginx Proxy Manager |
| Data | **Fake data only.** Throwaway keys | Real staff data. Real keys |
| Persistent data | `./data` next to the repo | `./data` next to the compose file |

* Code reaches the office in two steps: **Git** (source of record) and an **image tar** built locally and loaded on the server. The office does not build from source.
* `./data` holds `postgres/`, `attachments/` and `backups/`. The nightly backup is `pg_dump` into `data/backups` and covers the **database only**. Uploaded files live in `data/attachments`, so any off-machine copy must include the whole `data` folder.
* Trial data is never copied to production, and production data is never copied to a developer machine.
* The old home Proxmox VM is legacy (v0.5). Do not use it for new work.

## 4. How a change is made

1. **Branch from `main`**: `git switch -c feature/<name>`.
2. **Write a prompt** for Claude Code: what to build, what not to touch, how it must be tested, what docs change. Start it with the standard preamble (section 5).
3. **Plan mode first.** Claude Code shows a plan and waits. Read it against the checklist in section 6. Ask for changes, or approve.
4. **Implement without committing.**
5. **Rebuild and test locally**, as a person, signed in as each role that matters:
   ```powershell
   $env:GIT_SHA = (git rev-parse --short HEAD)
   docker compose up -d --build
   ```
   `docker compose up -d --build` recreates the container from the new image. Data in `./data` survives. Check `docker compose ps` shows a fresh `CREATED` time and `healthy`.
6. **Run the automated tests** listed in `CLAUDE.md` / `package.json`.
7. **Commit** on the branch with a clear message, merge to `main`.
8. **Release** (section 9) when a set of changes is ready. Do not deploy half-tested work.
9. **Update the handoff notes** (the project handoff document) with what changed.

## 5. Standard prompt preamble

Paste this at the start of every prompt:

```
Plan mode first. Show me your plan and wait for approval before editing anything. Don't commit or push until I've tested the change and told you to.

Read CLAUDE.md and docs/SCOPE.md, but trust the actual code where they disagree. Only change what this task needs.

Database changes: any new Prisma migration folder must sort after the latest existing one. Read docker/entrypoint.sh first to see how migrations are applied in the container, and make sure each new migration works that way.

Every access rule must be enforced on the server through the existing authorisation helper, not just hidden in the UI. Audit-log meaningful actions. Add or update tests, and update docs/SCOPE.md for any behaviour change.
```

## 6. Plan review checklist

Before approving a plan, check that it:

- [ ] Touches only what the task needs. No unrelated refactors or "while I'm here" changes.
- [ ] Enforces access on the server, and says how every role is treated (all nine: Admin, Director, HR Manager, Project Manager, Technical BDM, Estimator, Sales, Technician, Apprentice).
- [ ] Lists any place that grants access to "any signed-in user", and justifies it.
- [ ] Handles every channel that could leak data: pages, server actions, API routes, Dashboard queries, search, exports, PDFs, n8n payloads, notifications.
- [ ] Has a migration that sorts last, runs with the psql-based runner, preserves data, and has no destructive step without a backup.
- [ ] Adds no new environment variable without `.env.example` and the docs.
- [ ] Names its audit-log entries and its tests (including a permission test for denied roles).
- [ ] Documents any new n8n event in `docs/N8N.md`.
- [ ] Leaves the Issue Log, Reports and exports unchanged unless the task says otherwise.

## 7. Architecture facts to respect

Verify these against the code before relying on them. They are here so a new developer starts in the right place.

* **Stack:** Next.js (App Router, TypeScript strict), Prisma with PostgreSQL, Tailwind and shadcn/ui, Zod, Argon2id and TOTP for sign-in, pdfkit, Vitest and Playwright.
* **One container** runs the web app, the background worker and PostgreSQL (database on a Unix socket inside the container, no network access). `docker/entrypoint.sh` applies migrations with `psql` into the usual `_prisma_migrations` table, and starts everything. The worker is bundled separately.
* **Sign-in** is local accounts with password and mandatory authenticator-app 2FA. It stays the only sign-in; other apps accept it through SSO (`docs/SSO.md`, `docs/standards/INTER-APP-SSO.md`).
* **Naming:** in code and the database an issue is a **case**. On screen it is an **issue** (`CASE-0012`).
* **Forms** are defined in code, one file per form, and each submission stores the form version it was made with. Changing a form bumps its version, and old records must still display.
* **Access** goes through the authorisation helper and the capability registry. Per-document and per-asset access grids sit on top.
* **Settings** that an Admin changes live in the database (the app settings table), not in environment variables.
* **n8n** receives signed webhook events from a retrying outbox. Events and payloads are documented in `docs/N8N.md`. The app emits events; the workflows are built in n8n.
* **Other apps** talk to Captain's Tools only through the contracts in `docs/standards/` (sign-in and notifications).

## 8. Migrations

* One migration per logical change, with a descriptive name. The folder name sorts after every existing one.
* Never edit a migration that has been committed and pushed, or one that has run anywhere. Fix forward with a new migration.
* Data-changing migrations (renames, backfills) must preserve existing rows and must be safe to run on a database that has never had the old data. Test them with a user and records created **before** the migration.
* The container applies migrations with `psql` at start-up, so check how enum changes and transactions behave there. (For example, a new enum value cannot be used in the same transaction that adds it.)
* Take a copy of `data/backups` and `data/attachments` before any release that includes a migration. Migrations only go forward: rolling back the code after one has run may need a database restore.

## 9. Testing rules

* Every feature ships with tests. Every bug fix ships with a test that fails without the fix.
* **Permissions are tested table-style:** every role against every capability, plus a direct request to the page, action or API route for each denied role, to prove the server refuses it and the response carries no forbidden data.
* Test migrations with pre-existing data, not just an empty database.
* Test Dashboard and list views for **leakage**: what the server returns, not just what the screen shows.
* Use invented data. Never real staff, HR or issue data.
* Run the whole suite before committing. A red test is not "probably fine".

## 10. Releasing

**Version numbers (semantic):** `x.y.z`. A fix is `z` (1.2.0 → 1.2.1), a new feature is `y` (1.2.1 → 1.3.0), a breaking or architectural change is `x`. The Admin page shows the running version and the short commit.

**A. Prepare.** Everything for the release is merged to `main`, tested locally, and documented. `git status` is clean.

**B. Bump and tag.** The version in `package.json` must match the tag, or the Admin page shows the wrong number.
```powershell
npm version 1.3.0 -m "v1.3.0: short description"
```
That edits `package.json` and `package-lock.json`, commits, and makes an annotated tag `v1.3.0`. If `npm` is not installed, have Claude Code make the same change: both files to the new version (the lockfile has it in two places), one commit, an **annotated** tag, **no push**.

**C. Push.**
```powershell
git push origin main --follow-tags
git ls-remote --tags origin
```
Check that the new tag appears (an annotated tag shows an extra `^{}` line pointing at the commit).

**D. Build the image** from that commit:
```powershell
git status
$ver = (Get-Content package.json | ConvertFrom-Json).version
$env:GIT_SHA = (git rev-parse --short HEAD)
docker compose build
docker tag captains-tools:latest captains-tools:$ver
docker images captains-tools
```

**E. Save the tar** outside the repository, and note its hash:
```powershell
docker save captains-tools:latest captains-tools:$ver -o G:\Downloads\captains-tools-$ver.tar
Get-FileHash G:\Downloads\captains-tools-$ver.tar -Algorithm SHA256
```
Copy it to the office server, then compare with `sha256sum` there. They must match.

**F. Update the office server.**
```bash
cp -r /path/to/data/backups     ~/captains-backups-pre-<ver>
cp -r /path/to/data/attachments ~/captains-attachments-pre-<ver>
docker tag captains-tools:latest captains-tools:rollback-<previous version>
docker load -i /tmp/captains-tools-<ver>.tar
docker images captains-tools
```
Then recreate the container in Dockhand on `captains-tools:latest`, keeping the same environment and data volume. Tag the old image **before** loading, because loading a new `latest` takes the name from the old image. If the release adds environment variables, add them first. Check `git diff <previous tag> <new tag> -- .env.example`.

**G. Verify.** Container `healthy`; logs show the new migrations applied with no errors; sign in with an existing account; the Admin page shows the new version and the right commit; open one record of each kind that the release touched; test as each role the release affected.

**H. Record it.** Update the handoff notes: version, date, what changed, anything left to do.

## 11. Rolling back

* **Code only (no migration ran):** point the container back at `captains-tools:rollback-<previous version>` and recreate it.
* **A migration ran:** the old code may not read the new database. Restore the pre-release backup (the `pg_restore` instructions are in the README) **and** run the old image. Do not improvise: stop, and work out which case applies first.
* Never delete the rollback image or the pre-release backup copies until the release has been stable for a while.
* A bad release is never fixed by moving or deleting its tag. Release a new, higher version.

## 12. Disk space and Docker hygiene

* Docker Desktop's single virtual disk file holds every image, container, volume and build cache, and **never shrinks on its own**. Keep at least 10 GB free on the system drive before building.
* Run `docker builder prune -f` and `docker image prune -f` now and then. Check `docker system df` before pruning volumes: volumes can hold real data.
* If space is not returned to Windows after pruning, quit Docker Desktop and compact the virtual disk (`wsl --shutdown`, then `diskpart` → `select vdisk file=…` → `attach vdisk readonly` → `compact vdisk` → `detach vdisk`).

## 13. Working with Claude Code

* **Plan mode, every time.** Read the plan. Paste it somewhere for a second opinion when it touches sign-in, permissions or migrations.
* **One feature per prompt.** Big prompts hide mistakes. Order work so each step can be tested alone.
* **Tell it what not to touch**, and what must not change (for example "the Issue Log and Reports are unaffected").
* **No commit or push** until you have tested. Check `git status` and `git log` before and after it works.
* **Never ask it to run destructive Git commands** (`reset --hard`, `push --force`, `clean -f`, deleting tags or branches you have not reviewed).
* **Never paste real staff data, secrets or recovery codes** into a prompt. Describe the problem with invented data.
* Keep generated files (tars, exports, recovery codes) out of the repository.
* When a document and the code disagree, tell Claude Code to trust the code and fix the document.
* If it adds an environment variable, a setting, an event or a role, it must also update `.env.example`, `docs/N8N.md`, `docs/SCOPE.md` or this folder as appropriate.

## 14. Checklists for common additions

**A new form**: one file in code with a version; who may submit and view; whether it opens a case; n8n events; the fields; tests; `docs/ADDING_A_FORM.md` followed.

**A new role or capability**: add it to the capability registry with its default roles (none, unless justified); table-driven permission test for every role; the read-only role overview updates itself from the registry; update the SSO role order and `docs/standards/INTER-APP-SSO.md` if the role label is sent to other apps; new roles get **no** default tool access.

**A new Tools link or SSO app**: Admin › Tools › Add link; app id equals the tool's `SSO_AUDIENCE`; the tool gets `SSO_SECRET`, `SSO_AUDIENCE`, `SSO_LOGIN_URL`; test it; add per-person access; see `docs/SSO.md`.

**A new Dashboard widget**: add it to the widget registry with its capability; never fetch its data for a user who cannot see it; update the layout tests.

**A new n8n event**: emit it through the outbox; document the event and payload in `docs/N8N.md`; contain no secrets; the workflow is built in n8n.

**A new app that talks to Captain's Tools**: follow `docs/standards/APP-BASELINE.md` and `INTER-APP-NOTIFICATIONS.md`; register it in Admin › Tools; pass the conformance script before it goes live.

## 15. Documentation rules

| Document | What it is for | Update when |
|---|---|---|
| `docs/SCOPE.md` | What the app does and why | Any behaviour change |
| `CLAUDE.md` | Instructions for Claude Code in this repo | Commands, conventions or rules change |
| `docs/N8N.md` | n8n events, payloads and the inbound API | An event is added or changed |
| `docs/SSO.md` | Running single sign-on: secret, tools, rollout | SSO operation changes |
| `docs/standards/` | Rules for apps that work with Captain's Tools | A contract changes (additive only; see its README) |
| Handoff notes | Current state for the next person or session | Each release |

## 16. Changelog

| Version | Date | Change |
|---|---|---|
| 1 | 2026-11-09 | First version. |
