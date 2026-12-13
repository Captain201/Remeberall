# Working on BAsana

Read this first in every session. BAsana (code name; the name people see in the app is **Remeberall**; lowercase `basana` for ids, paths, cookie and image names) replaces Asana for Captain's admin work.

## Read before coding
1. `CONTEXT.md`: the glossary. Use its terms in code, UI and docs. Do not invent synonyms (no "board" for Project, "card" for Task, "column" for Section).
2. `docs/README.md`, then the docs named by the work package in `docs/16-build-plan.md`, and `docs/adr/`.
3. `docs/standards/`: Captain's Tools standards. They win over these docs.
4. Reference implementations (read, copy patterns, never edit): quote-register (`auth.go`, `sqlite.go`, `web/` helpers and CSS, notifications, backups).

## Non-negotiables
- Go standard library only; `go.mod` has no `require`. SQLite through the cgo wrapper. No bundler, no npm, no build step except `docker build`.
- Vanilla ES modules, plain CSS, embedded with `embed`. Readable code: small files, plain names, comments that explain why.
- All data in `DATA_DIR` (`./data`). Config by environment variables; fail fast when required ones are bad.
- The server enforces every permission and visibility rule; the browser only mirrors them.
- The browser is the workhorse (ADR-0003): whole visible dataset local, writes as checked commands, changes by revision stream.
- No `alert`, `confirm`, `prompt`, `window.open`, `innerHTML` with data, `eval`. No new tabs except Google and Captain's Tools links (ADR-0009). Guard tests enforce this.
- Dark theme from quote-register tokens. Animations on `transform` and `opacity`; respect reduced motion.
- Dates are Brisbane `YYYY-MM-DD` text; timestamps UTC RFC 3339; `TZ=Australia/Brisbane`.
- Never log tokens, cookies or secrets. Never change `BASANA_SECRET_KEY` once data exists.
- Migrations only append; never edit a shipped migration.

## Working method
- Build one work package at a time; leave the tree compiling with `go vet ./...` and `go test ./...` green.
- Tests are part of done (`docs/15-testing.md`). Update the docs in the same change when behaviour changes.
- If a doc is unclear or wrong: choose sensibly, add a line to `docs/17-assumptions-and-open-items.md` section E, and say so in the hand-off note. Do not silently diverge.
- Update `CONTEXT.md` when a term is resolved; add an ADR only for hard-to-reverse, surprising, genuinely traded-off decisions.

## Delivery (owner's convention)
Deliver one zip of **changed files only**, in their relative directories so they can be copied over the repo, named `basana_changes_vX.Y.Z.zip` (semantic version from `basana/version.go`). Root-level files (`_build-docker.ps1`, `_Build.bat`) sit at the zip root; everything else under `basana/`. Include a short hand-off note: what was built, acceptance checks shown, deviations, next step. Assume the Australian market (AUD, AU English) for anything customer-facing.
