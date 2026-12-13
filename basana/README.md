# Remeberall

Remeberall is the name people see; the code name is BAsana, and ids, paths, the binary and the Docker image stay `basana`.


Captain's in-house replacement for Asana: projects, tasks, board / list / timeline views, comments and automations. One Go binary (standard library only, SQLite through cgo), plain JS/CSS embedded in it, data in one folder. App id `basana`, default port 8880.

**Status:** see `CHANGELOG.md`. Start with `CLAUDE.md` and `docs/README.md`. Deviations from the docs are logged in `docs/17-assumptions-and-open-items.md` section E.

## Run with Docker

```
cp .env.standalone.example .env     # or .env.example for Captain's Tools sign-in; edit values
docker compose up -d --build
```

## Run natively (systemd or OpenRC, e.g. an Alpine LXC container)

1. Build a binary (see [Build for Alpine](#build-for-alpine-musl-static)) and copy it to `/usr/local/bin/basana`.
2. Create a user and a data folder:
   ```
   addgroup -S basana && adduser -S -D -H -h /var/lib/basana -s /sbin/nologin -G basana basana   # Alpine
   # Debian/Ubuntu: useradd --system --home /var/lib/basana --shell /usr/sbin/nologin basana
   install -d -o basana -g basana -m 750 /var/lib/basana
   ```
3. Create the first user (see [Users](#users)), then start the service (examples below).

Run it as the `basana` user. If it is started as root it prepares the data folder, opens the port and reads the TLS key, then drops to UID 10001 before opening the database. That's how the Docker image works; natively a dedicated user is simpler.

**OpenRC** (`/etc/init.d/basana`, then `chmod +x`, `rc-update add basana`, `rc-service basana start`):
```sh
#!/sbin/openrc-run
name="BAsana"
command="/usr/local/bin/basana"
command_user="basana:basana"
command_background=true
pidfile="/run/basana.pid"
output_log="/var/log/basana.log"
error_log="/var/log/basana.log"
directory="/var/lib/basana"
start_pre() { checkpath -f -o basana:basana /var/log/basana.log; set -a; . /etc/basana.env; set +a; }
```

**systemd** (`/etc/systemd/system/basana.service`, then `systemctl enable --now basana`):
```ini
[Unit]
Description=BAsana
After=network-online.target

[Service]
User=basana
EnvironmentFile=/etc/basana.env
WorkingDirectory=/var/lib/basana
ExecStart=/usr/local/bin/basana
Restart=on-failure
NoNewPrivileges=true
ProtectSystem=strict
ReadWritePaths=/var/lib/basana

[Install]
WantedBy=multi-user.target
```

Example `/etc/basana.env` for a LAN/WireGuard-only server with its own certificate:
```
DATA_DIR=/var/lib/basana
LISTEN_ADDR=:8443
TLS_CERT=/etc/basana/fullchain.pem
TLS_KEY=/etc/basana/privkey.pem
APP_URL=https://basana.home.lan:8443
AUTH_MODE=accounts
SESSION_HOURS=720
TZ=Australia/Brisbane
```

Stopping the service (SIGTERM, or Ctrl+C) shuts down gracefully: open requests get up to 10 seconds, live streams are closed, and the database is checkpointed and closed.

## Settings

Every setting is an environment variable. The ones you need for a standalone server are below. The rest (Captain's Tools, Google, housekeeping) are in [`docs/14-operations.md`](docs/14-operations.md) section 1 and `.env.example`. A flag, where there is one, overrides its variable.

| Variable | Flag | Default | What it does |
|---|---|---|---|
| `LISTEN_ADDR` | `-listen` | `:8880` (from `PORT`) | Address and port to listen on, e.g. `192.168.1.10:8443`. |
| `PORT` | `-port` | `8880` | Port, when `LISTEN_ADDR` isn't set. |
| `DATA_DIR` | `-data` | `./data` | Attachments (`attachments/`), automatic backups (`backups/`) and, by default, the database. |
| `DB_PATH` | `-db` | `DATA_DIR/basana.db` | The database file. |
| `TLS_CERT`, `TLS_KEY` | `-tls-cert`, `-tls-key` | empty | PEM certificate and key. When both are set BAsana serves HTTPS itself, and re-reads the files within a minute of a renewal. When neither is set it serves plain HTTP. |
| `APP_URL` | | empty | The address people use. Set it to `https://…` when HTTPS is provided by a reverse proxy. |
| `AUTH_MODE` | | `auto` | `accounts` requires a username and password even before the first account exists. Needed whenever BAsana is served over HTTPS without Captain's Tools. |
| `SESSION_HOURS` | | `12` | How long a sign-in lasts. Overrides `SSO_SESSION_HOURS`. On a phone, `720` (30 days) is comfortable. |
| `TRUST_PROXY` | | `false` | Behind a reverse proxy: take the client address (for sign-in rate limits) from the last `X-Forwarded-For` entry, and HTTPS from `X-Forwarded-Proto`. Turn it on only when every request comes through the proxy. |
| `LOG_FORMAT` | | `logfmt` | `logfmt` or `json`, one line per event on stdout; `plain` for the old style. |
| `LOG_LEVEL` | | `info` | `debug`, `info`, `warn` or `error`. |
| `BASANA_PASSWORD` | | empty | Older single shared password (everyone is the same user). Accounts replace it once one exists. |
| `TZ` | | `Australia/Brisbane` | Time zone for due dates and scheduled jobs. |

Run `basana help` for the command list.

### Sign-in modes

BAsana picks the strongest mode that's configured:
1. **Captain's Tools** (`SSO_SECRET`).
2. **Accounts:** `AUTH_MODE=accounts`, or as soon as any account exists.
3. **Shared password** (`BASANA_PASSWORD`).
4. **Open:** no sign-in. Only allowed over plain HTTP; serving HTTPS with no sign-in is refused at start-up.

## Users

Accounts are created on the server, never through the web:

```
basana user add morgan              # asks for the password twice (not echoed)
basana user add -viewer sam         # view-only
basana user add -admin alex         # extra Admin (the first account always is one)
basana user passwd morgan           # change a password: signs that account out everywhere
basana user disable sam             # pause an account and end its sessions; `enable` undoes it
basana user list
echo 'pass phrase here' | basana user add morgan   # from a script: one line on stdin
```

Pass the same settings as the service: load them first with `set -a; . /etc/basana.env; set +a`, or add `-data /var/lib/basana`. When run as root, `basana user` switches to the user that owns the database, so the files it touches stay readable by the service. In Docker: `docker exec -it basana /basana user add morgan`.

- **Passwords:** at least 10 characters, stored as PBKDF2-HMAC-SHA256 hashes (600,000 iterations, a random salt each).
- **The first account takes over the old "Local user"** from open or shared-password mode, so it keeps everything created before sign-in was turned on.
- **Sign-in protection:** after 5 failed attempts for one username, or 20 from one address, within 15 minutes, that username or address is locked for 15 minutes.
- **Sessions:** only a SHA-256 hash of each session token is stored. Sessions end on Sign out, on a password change and when an account is disabled.
- **Sign out** also deletes the browser's local copy of the data.

## Install on a phone (PWA)

Open the HTTPS address in Chrome on Android, sign in, then **⋮ → Add to Home screen / Install app**. Android installs only from an HTTPS address whose certificate the phone trusts:
- a certificate from a public CA for a domain you own (DNS-01 validation works for LAN-only names), or
- your own CA, installed on the phone under **Settings → Security → Encryption & credentials → Install a certificate → CA certificate**.

A self-signed certificate the phone doesn't trust lets you browse after a warning, but you can't install the app.

**Offline:** the service worker caches the app's own files (HTML, JS, CSS and icons) in a cache named after the release, and shows `offline.html` when the server can't be reached. API responses and downloads are never cached by the service worker.

**Icons and logo:** the anchor badge icons in `web/img/` and the wide `logo-dark.png` are made from the square and wide artwork with `go run ./tools/genicons icons SQUARE.png web/img` and `go run ./tools/genicons logo WIDE.png web/img/logo-dark.png`. To change them, run those again with new artwork, or replace `icon-64.png`, `icon-180.png`, `icon-192.png`, `icon-512.png`, `icon-maskable-512.png` (artwork inside the central 80%) and `logo-dark.png` yourself, then rebuild. An installed app shows a new icon only after a reinstall or Chrome's own refresh, which can take days.

## Data and backups

Everything persistent is in `DATA_DIR`: `basana.db` (unless `DB_PATH` points elsewhere), `attachments/` and `backups/`. The database uses WAL mode with a 5-second busy timeout.

- **Automatic:** a copy is made nightly at `BACKUP_TIME` into `DATA_DIR/backups` (keeping `BACKUP_KEEP`, default 14), and on demand from Admin → Backups. Restore from Admin → Backups.
- **From the command line, for a nightly job:**
  ```
  basana backup /var/backups/basana              # a folder: writes basana-YYYYMMDD-HHMMSS.db inside it
  basana backup -overwrite /var/backups/basana/latest.db
  ```
  The backup uses SQLite's `VACUUM INTO`, which gives a consistent snapshot even while the server is writing. The copy is checked with `PRAGMA quick_check` and only then renamed into place. It runs as whoever started it, so a root cron job can write to a root-only folder. Example `/etc/crontabs/root` (Alpine) entry, keeping 30 days:
  ```
  15 2 * * * set -a && . /etc/basana.env && set +a && /usr/local/bin/basana backup /var/backups/basana && find /var/backups/basana -name 'basana-*.db' -mtime +30 -delete
  ```
- **Attachments** are ordinary files: copy `DATA_DIR/attachments` alongside the database backup, for example with `rsync`.
- **Off the machine:** backups on the same disk don't survive that disk failing, so copy them elsewhere.
- **Google:** `BASANA_SECRET_KEY` must never change once Google is connected; keep a copy of the environment file off the server.

## Health and logs

- **`GET /healthz`** needs no sign-in. It answers `200 ok` only when the database responds, and `503` otherwise, with nothing else in the body. `basana healthcheck` checks the local server the same way (the Docker HEALTHCHECK uses it). `GET /api/health` still answers `{"ok":true}` without touching the database.
- **Logs** go to stdout, one event per line, for example:
  `time=2026-12-13T04:03:30Z level=warn component=login msg="failed sign-in from 192.168.1.23"`.
  Passwords, session tokens and cookies are never logged.

## Build for Alpine (musl, static)

The binary needs **Go 1.24 or later** (for `crypto/pbkdf2`) and the SQLite C library. A static build runs on any Linux, including Alpine.

On Alpine 3.22 or later (whose Go package is 1.24+):
```
apk add go gcc musl-dev sqlite-dev sqlite-static
CGO_ENABLED=1 go build -trimpath -ldflags "-s -w -linkmode external -extldflags '-static'" -o basana .
```

From any machine with Docker (run in this folder; on Windows PowerShell use `${PWD}`):
```
docker run --rm -v "$PWD":/src -w /src golang:1.24-alpine sh -c \
  "apk add --no-cache gcc musl-dev sqlite-dev sqlite-static && CGO_ENABLED=1 go build -trimpath -ldflags \"-s -w -linkmode external -extldflags '-static'\" -o basana ."
```

To build a dynamically linked binary instead, drop `-linkmode external -extldflags '-static'` and install `sqlite-libs` on the target. The Docker image (`Dockerfile`) uses the static build on a `scratch` base.

## Captain's Tools

Register app id `basana` in Admin > Tools, address `https://<host>`; start the notification cap at low and raise it; switch Read receipts on once `POST /ct/receipt` works. Events sent and their levels: `docs/11-captains-tools-integration.md` section 5.2. Standards copy: `docs/standards/`.

## Release

The version is in `version.go`. It also names the service worker's cache, so a new release always refreshes installed apps. Procedure: `docs/14-operations.md` section 7. Tests: `go test ./...`. Also open `/test.html` while signed in for the front-end logic tests, and see the manual checklist in `docs/15-testing.md`.
