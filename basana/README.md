# BAsana

Captain's in-house replacement for Asana. App id `basana`, port 8880, data in `./data`.

**Status:** v0.1.0 built. Start with `CLAUDE.md` and `docs/README.md`. Deviations from the docs are logged in `docs/17-assumptions-and-open-items.md` section E.

## Run

```
cp .env.example .env     # edit values
docker compose up --build
# open http://localhost:8880  (open mode when SSO_SECRET is empty)
```

Production: build with `_build-docker.ps1` (repo root), configure the container in Dockhand from `.env`, put Nginx Proxy Manager in front with HTTPS (needed for the installable app and Google sign-in; see `docs/14-operations.md` section 4).

## Configuration
Every environment variable is listed with defaults in [`docs/14-operations.md`](docs/14-operations.md) section 1 and commented in `.env.example`.

## Data, backups, restore
Everything persistent is in `DATA_DIR` (`./data`): `basana.db`, `files/`, `backups/`. A backup runs nightly (keeps 14) and on demand from Admin. Backups on the same machine do not survive that machine failing: copy `data/backups` and `data/files` elsewhere. Restore from Admin → Backups (details: `docs/14-operations.md` section 6). `BASANA_SECRET_KEY` must never change once Google is connected; keep a copy of the production `.env` off the server.

## Captain's Tools
Register app id `basana` in Admin > Tools, address `https://<host>`; start the notification cap at low and raise it; switch Read receipts on once `POST /ct/receipt` works. Events sent and their levels: `docs/11-captains-tools-integration.md` section 5.2. Standards copy: `docs/standards/`.

## Release
Version lives in `version.go`. Procedure: `docs/14-operations.md` section 7. Tests: `go test ./...`, open `/test.html` while signed in for frontend logic tests, and the manual checklist in `docs/15-testing.md`.

## Contact
Captain (add the team contact before release).
