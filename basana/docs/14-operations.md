# 14. Operations

> Build, deploy, configure, back up, restore, release. Follows `docs/standards/APP-BASELINE.md` and `CAPTAINS-TOOLS-DEVELOPMENT-RULES.md` section 10, with names adapted. Repo layout: root has `_changes/`, `_docker-build/`, `_test-files/`, `basana/`, `_Build.bat`, `_build-docker.ps1`.

## 1. Environment variables

All configuration is by environment variable. Required settings missing or malformed stop start-up with a clear message; optional features switch off cleanly when empty.

| Variable | Default | Required | Meaning |
|---|---|---|---|
| `PORT` | `8880` | | Port inside the container (plain HTTP) |
| `HOST_PORT` | `8880` | | Published host port (compose only) |
| `DATA_DIR` | `/data` | | All persistent data (database, files, backups) |
| `TZ` | `Australia/Brisbane` | | Time zone for all date logic |
| `APP_URL` | | yes for Google/https | Address people use, e.g. `https://basana.example.com.au`. Open mode is refused when https |
| `SSO_SECRET` | | prod | Shared secret (64 hex chars, literal text). Unset = SSO and notifications off, open mode (11) |
| `SSO_AUDIENCE` | `basana` | | App id |
| `SSO_LOGIN_URL` | | recommended | Captain's Tools address for the Sign in button |
| `SSO_SESSION_HOURS` | `12` | | Session length |
| `SSO_EDITOR_ROLES` `SSO_VIEWER_ROLES` `SSO_DEFAULT_ROLE` | see 11 | | Fallback when a token has no `access` |
| `CT_NOTIFY_URL` | | for notifications | Captain's Tools notify address as reached from this container |
| `CT_URL` `CT_API_TOKEN` | | optional | Staff list sync (provisional, 11 section 4) |
| `BASANA_ADMINS` | | recommended | Comma-separated Captain's Tools user ids who are always Admin |
| `BASANA_SECRET_KEY` | | with Google | 32 bytes, base64. **Never change** once Google tokens exist; lose it and Users must reconnect |
| `BASANA_DEV_USER` | | dev | `id:name:editor|viewer` for local role testing (refused when `APP_URL` is https) |
| `GOOGLE_CLIENT_ID` `GOOGLE_CLIENT_SECRET` | | for Google | OAuth client (10) |
| `GOOGLE_API_KEY` `GOOGLE_PROJECT_NUMBER` | | for Picker | Picker key and app id |
| `GOOGLE_ALLOWED_DOMAIN` | | optional | Required `hd` of connecting Google accounts |
| `GOOGLE_POLL_SECONDS` | `90` | | Polling interval |
| `BACKUP_KEEP` | `14` | | Nightly backups retained |
| `BACKUP_TIME` | `02:00` | | Local time of nightly backup |
| `MAX_UPLOAD_MB` | `25` | | Per-file upload limit |
| `TRASH_DAYS` | `30` | | Days before Trash is purged |
| `DUE_CHECK_TIME` | `06:00` | | Daily due/overdue evaluation time |
| `AUTOMATION_MAX_DEPTH` | `5` | | Chain depth limit |
| `AUTOMATION_RATE_PER_MIN` | `30` | | Runs per Automation per minute before auto-pause |
| `LOG_LEVEL` | `info` | | `info` or `debug` (never logs secrets either way) |

Build arguments (not runtime): `GIT_SHA` (baseline name) and, because the shared build script passes it, `GIT_COMMIT`; `BUILD_TIME`. The Dockerfile accepts all three and uses `GIT_SHA` if set, else `GIT_COMMIT`.

Generate `SSO_SECRET` (as in the baseline) and `BASANA_SECRET_KEY` on Windows without openssl:

```powershell
$b = New-Object byte[] 32; [Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($b); -join ($b | ForEach-Object { $_.ToString('x2') })   # SSO_SECRET (hex)
$b = New-Object byte[] 32; [Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($b); [Convert]::ToBase64String($b)                      # BASANA_SECRET_KEY
```

Keep a copy of the production `.env` somewhere that is not the server.

## 2. Files

- `basana/Dockerfile`: multi-stage. Stage 1 `golang:1.24-alpine` plus `build-base sqlite-static`; `CGO_ENABLED=1 go build -trimpath -ldflags '-s -w -linkmode external -extldflags "-static" -X main.commit=$GIT_SHA -X main.built=$BUILD_TIME'`. Stage 2 `scratch` with the binary and `/etc/ssl/certs/ca-certificates.crt`. `EXPOSE 8880`, `HEALTHCHECK CMD ["/basana","healthcheck"]`. Runs as root only until the privilege drop (02).
- `basana/docker-compose.yml`: one service `basana`, `image: basana:latest`, `build` with the args, `ports: "${HOST_PORT:-8880}:8880"`, `volumes: ./data:/data`, `env_file: .env`, `restart: unless-stopped`, `read_only: true`, `tmpfs: /tmp`, `cap_drop: [ALL]`, `cap_add: [CHOWN, SETUID, SETGID]`, `security_opt: no-new-privileges:true`, `init: true`.
- `basana/.env.example`, `.dockerignore`, `.gitignore` (ignores `.env`, `data/`, `*.tar`, exports, recovery files).
- Root `_build-docker.ps1` (adapted from wg-manager), `_Build.bat` (existing pattern).

## 3. Building and deploying (the user's existing flow)

`_build-docker.ps1` with `$ImageName = "basana"`: builds `basana:latest` in `basana/` with `--build-arg GIT_COMMIT --build-arg BUILD_TIME`, saves `_docker-build/basana.tar` (previous kept as backup), optionally sends it to the server, loads it, and recreates the container, copying settings from the running container. **First deployment:** the script's redeploy step copies settings from an existing container, so create the container once in Dockhand (image `basana:latest`, port 8880, volume `/path/to/basana/data:/data`, environment from `.env`, the capability and read-only settings from the compose file), then use the script for updates. No other build step exists.

Local development: `docker compose up --build` in `basana/`, or `go run .` with `DATA_DIR=./data` (needs cgo and SQLite headers; Docker is the supported path).

## 4. Nginx Proxy Manager

- Proxy host `basana.<domain>` → `http://<docker host>:8880`, Websockets not required (SSE is plain HTTP) but **must not buffer**: add custom Nginx config `proxy_buffering off; proxy_read_timeout 1h; proxy_send_timeout 1h;` (the app also sends `X-Accel-Buffering: no`).
- `client_max_body_size 30m;` (above `MAX_UPLOAD_MB`).
- HTTPS certificate (needed for PWA install and Google). Restrict by NPM access list to LAN/VPN ranges.
- Compression is done by the app; do not enable extra compression that rewrites SSE.

## 5. Data directory

```
data/
  basana.db  basana.db-wal  basana.db-shm
  files/            uploaded Attachments (random names)
  backups/          basana-YYYYMMDD-HHMMSS.db  (nightly, keep BACKUP_KEEP)
```

Nothing important lives anywhere else. On first start the app creates the directory structure and chowns it to UID 10001 before dropping privileges.

## 6. Backups and restore

- **Nightly** at `BACKUP_TIME`: `VACUUM INTO` a temp file then rename into `data/backups/` (consistent, no downtime), integrity check on the copy (`PRAGMA integrity_check`), prune to `BACKUP_KEEP`. Result logged and shown in Admin → Backups. **Admin → Back up now** runs it on demand; Admin can download any backup.
- Database backups do **not** include `files/`. Back up `data/files` too (copy the folder).
- Backups on the same machine do not survive that machine failing: copy `data/backups` and `data/files` off the machine on a schedule you control (state this in the README).
- **Restore:** stop the container; move aside `basana.db*`; copy the chosen backup to `data/basana.db`; start the container. Revisions rewind, so the app detects `rev` lower than clients' revisions and sends `reset` to browsers (04). Google accounts need the **same** `BASANA_SECRET_KEY`. **Test the restore once** before relying on it (acceptance, 16 WP11).
- Restoring individual Projects is not supported in v0.1.0 (export gives CSV/JSON for reading).

**Restore (Admin → Backups → Restore).** The chosen backup is copied aside, integrity-checked and migrated to this version, then a safety backup of the current data is taken, and every table is replaced in a single transaction (all or nothing). Sessions, admins and Google connections are kept; current users missing from the backup are added back; the notification outbox is cleared; every browser is told to reload. Uploaded files in `data/files` are never changed, so files uploaded after the backup remain on disk but are not linked to a task. To undo, restore the safety backup it names.

## 7. Releasing

Follows the Captain's Tools release rules adapted to Go:

1. Everything merged, tested locally (`go vet ./...`, `go test ./...`), docs and `CHANGELOG.md` updated, `git status` clean.
2. **Version:** one source, `basana/version.go` (`const Version = "0.1.0"`). Bump it **before** building so the label matches the tag. Admin → About and `/api/version` show it with the commit.
3. Commit, **annotated** tag `vX.Y.Z` (never moved or deleted), `git push origin main --follow-tags`, check `git ls-remote --tags origin`.
4. Build: `_build-docker.ps1` (it passes the commit and time) or `$env:GIT_SHA=(git rev-parse --short HEAD); docker compose build; docker tag basana:latest basana:$ver`.
5. Save the tar outside the repository (`_docker-build/` is git-ignored), note its SHA-256, copy to the server, compare.
6. On the server: copy `data/backups` and `data/files` aside; `docker tag basana:latest basana:rollback-<previous>` **before** loading; `docker load`; recreate the container with the same environment and data volume. Add any new environment variables first (`git diff <prev> <new> -- .env.example`).
7. Verify: container healthy; logs show the new migrations applied; sign in; Admin → About shows the version and commit; open one item for each area the release touched; test as editor and viewer.
8. Record: `CHANGELOG.md` and handoff notes. Keep the rollback image until the release has been stable.
9. **Rollback:** recreate the container on `basana:rollback-<previous>`; if the new release ran a migration, restore the pre-release backup (migrations only append, but old code may not understand new columns).

Version rules: fix `x.y.z`, feature `x.y`, breaking `x`. The deliverable convention for development sessions is `basana_changes_vX.Y.Z.zip` in `_changes/` containing only changed files under their relative paths, so they can be copied over the repo.

## 8. Monitoring and troubleshooting

- **Health:** `GET /api/health` returns `{"ok":true}`; Docker `HEALTHCHECK` runs `basana healthcheck` (an HTTP GET to localhost, exit code 0/1).
- **Logs:** one line per event on stdout, bracketed components: `[boot] [db] [sso] [sync] [cmd] [auto] [sched] [notify] [google] [backup] [files]`. Start-up logs version, commit, schema version, data size, enabled features. No secrets or tokens.
- **Admin → About:** version, commit, build time, uptime, DB size, current `rev`, connected stream clients, outbox depth, last backup, config checks for SSO, notifications, Google, staff list, each with the plain-language fix.
- Common issues: all signed-out loops → clock skew (NTP) or wrong `SSO_SECRET`; stream stalls → proxy buffering; Google redirect mismatch → `APP_URL` vs the Cloud Console URI; Google tokens unreadable → `BASANA_SECRET_KEY` changed.

## 9. Disk and hygiene

Docker images and old tars grow; follow `CAPTAINS-TOOLS-DEVELOPMENT-RULES.md` section 12. The Admin Storage page (08 section 12) shows `files/` and backups usage and offers cleanup of large or old Attachments.

## 10. README contents (required by the baseline)

`basana/README.md` states: what BAsana is, app id `basana`, how to run locally, every environment variable (link here), the port, data location, backup and restore, release steps, the Captain's Tools settings needed (Admin → Tools entry, notifications on, cap), the events sent with levels and reasons (11 section 5.2), how to run the standards test scripts, and contact. Template is in [`16-build-plan.md`](16-build-plan.md) WP0.
