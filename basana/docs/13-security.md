# 13. Security

> Threat model and controls. Context: internal tool, LAN or VPN only, about 20 Users, behind Nginx Proxy Manager, identity from Captain's Tools. The user's guidance: security is already implied by hardware and layout, so do not let it block speed or usability, but do the sensible things below. The baseline in `docs/standards/APP-BASELINE.md` applies in full.

## 1. Assets and threats

| Asset | Main threats | Controls |
|---|---|---|
| Task data, comments, Private Projects | A User reading something they should not; a bug in visibility filtering | Server-side visibility (04, 06), leakage tests, no client-trusted filtering |
| Sessions | Theft, fixation, replay of SSO tokens | HttpOnly cookie, random 256-bit tokens, single-use `jti`, short life, logout from Captain's Tools |
| Google refresh tokens | Theft of the database or backups | AES-256-GCM, key only in environment, read-only scopes |
| `SSO_SECRET` | Forged logins or notifications | Env only, constant-time compare, never logged |
| Uploaded files | Malware, script injection through files, path traversal | Random stored names, downloads as attachments, size limits, content-type pinned |
| The browser cache | Another person using the same computer | Per-User database name; the OS account is the security boundary (accepted, ADR-0003) |
| Availability | Runaway automations, large payloads, bad clients | Chain guard and rate limits, body limits, command rate limit |

## 2. Authentication and sessions

- SSO per [`11-captains-tools-integration.md`](11-captains-tools-integration.md). No local passwords.
- Session token: 32 random bytes from `crypto/rand`, hex; stored server-side; cookie `basana_session` (`HttpOnly`, `SameSite=Lax`, `Secure` on https, `Path=/`).
- Session length `SSO_SESSION_HOURS`. Sessions are revoked on Captain's Tools logout. A User's sessions are also deleted when an Admin marks them inactive.
- On every request: look up the session, load the User's `access` from the session row (the value at sign-in). A User who loses access in Captain's Tools is blocked at the next sign-in or logout.
- All data and API routes require a session; the public set is in 11 section 2.

## 3. CSRF and cross-origin

- Cookies are `SameSite=Lax`, so cross-site POSTs do not carry the session.
- Every state-changing request (`POST`, `PUT`, `DELETE`) must carry `X-Requested-With: basana`, which a cross-origin page cannot set without a CORS preflight, and BAsana sends **no CORS headers**, so the preflight fails.
- `Origin` is also checked when present: it must equal the origin of `APP_URL` (or the request host in open mode).
- The SSO endpoint `POST /sso` is cross-site by design (Captain's Tools posts a form); it is protected by the signed token, not the header. It never renders user content.
- `GET` requests never change data.

## 4. Input validation and output encoding

- Every command validates types, lengths ([`03-data-model.md`](03-data-model.md) section 6), enum values and referenced ids on the server. The browser's checks are convenience only.
- Free text is stored as typed. **All rendering is via DOM construction (`h()` / `textContent`)**, never `innerHTML` with user data. The markdown subset for comments and descriptions is parsed by a small in-house function that produces DOM nodes (bold, italic, code, lists, links, mentions) and never builds HTML strings. Links allow only `http:` `https:` `mailto:`; they open in a new tab with `rel="noopener noreferrer"` (they leave BAsana, which is allowed).
- A guard test fails the build if `innerHTML`, `outerHTML`, `insertAdjacentHTML`, `document.write` or `eval` appear in `web/js` outside an allow-listed, reviewed helper.
- SQL: parameterised statements only. A test greps for string-built SQL with user input.
- JSON bodies are decoded with a size limit (1 MB) and unknown fields rejected for commands.
- Dates are validated as `YYYY-MM-DD` real calendar dates; ids as positive integers.

## 5. Uploads and downloads

- Files are stored in `DATA_DIR/files/<random>`; the original name is a database field, sanitised for the `Content-Disposition` header (no path separators, no control characters, length limit).
- Size limit `MAX_UPLOAD_MB` enforced while streaming (`http.MaxBytesReader`); disk space check before accepting.
- Downloads: authenticated and visibility-checked; `X-Content-Type-Options: nosniff`; `Content-Disposition: attachment` by default. Any file may be shown in the browser with `?inline=1`, always with a server-determined content type (from the file extension, never the upload): images, PDF, audio and video get their own type; HTML, XML, scripts and other text are served as `text/plain`; everything else keeps its sniffed type and the browser downloads it if it cannot show it. Every file response carries `Content-Security-Policy: sandbox; default-src 'none'` (so even an SVG opened directly cannot run script); PDFs omit `sandbox` because the browser's PDF viewer needs it, but still have `default-src 'none'`. File responses use `X-Frame-Options: SAMEORIGIN` and `frame-ancestors 'self'` so the in-app viewer can frame a PDF; the app itself allows `frame-src 'self'`.
- No antivirus in v0.1.0 (documented in 17). An Admin can remove files (Storage page).
- Upload route is CSRF-protected like commands.

## 6. Security headers (set on every response by one middleware)

```
Content-Security-Policy: default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline';
  img-src 'self' data: blob:; font-src 'self'; connect-src 'self'; frame-src 'none';
  frame-ancestors 'none'; base-uri 'none'; form-action 'self' <CT origin>; object-src 'none'
X-Content-Type-Options: nosniff
Referrer-Policy: strict-origin-when-cross-origin
X-Frame-Options: DENY
Permissions-Policy: camera=(), microphone=(), geolocation=(), payment=()
Cache-Control: no-store            (on /api/*, /files/*, HTML)
Strict-Transport-Security: set by Nginx Proxy Manager, not the app
```

- `style-src 'unsafe-inline'` is needed for the animation code that sets inline `transform` and `height` styles; every other source stays `'self'`. Scripts have no inline allowance (no nonces needed because there are no inline scripts; the sign-in page uses no script).
- When Google is enabled, the origins in [`10-google-integration.md`](10-google-integration.md) section 6 are added to `script-src`, `frame-src`, `connect-src`, `img-src`. `form-action` allows the Captain's Tools origin for the sign-in button only if it is a form (it is a link, so not needed).
- The SSO login page is served with the same header set.
- `Referrer-Policy: strict-origin-when-cross-origin` sends third parties only the site address, never a Task URL path (cross-site requests carry the origin only). Google needs the origin to check the Picker API key's website restriction. Links to Google use `rel="noopener noreferrer"`, which sends nothing.

## 7. Secrets and cryptography

- Environment only; fail fast on missing or malformed required values: `SSO_SECRET` (when SSO is on) must be at least 32 characters; `BASANA_SECRET_KEY` (when Google is on) must decode to exactly 32 bytes.
- Google refresh tokens: AES-256-GCM, 12-byte random nonce, key derived with HKDF-SHA256 from `BASANA_SECRET_KEY` and a fixed info string; stored as `nonce|ciphertext`. A decryption failure marks the account broken (never crashes).
- OAuth `state`: 32 random bytes bound to the session, single use, 10 min; PKCE (S256) always.
- Constant-time comparison for signatures and `state` (`crypto/subtle`).
- Random numbers only from `crypto/rand`.
- Tokens, cookies, secrets, authorization codes and Google responses containing tokens are **never logged**; the logger has a redaction test.
- Backups contain the encrypted refresh tokens but not the key; a restore on a host without the right `BASANA_SECRET_KEY` leaves Google accounts "broken" until Users reconnect.

## 8. Process and container hardening

- Runs as UID/GID 10001 (privilege drop after chown, see [`02-architecture.md`](02-architecture.md)); `cap_drop: ALL` plus CHOWN, SETUID, SETGID only for start-up; `no-new-privileges`; read-only root filesystem; tmpfs `/tmp`; no shell in the `scratch` image; no published ports except `HOST_PORT:PORT` to the LAN.
- Only the data volume is writable.
- Outbound network: only Captain's Tools (and Google when enabled). The container does not need general internet.
- Logging: one line per event, bracketed component, no personal data beyond User ids and Task ids.

## 9. Rate limits and abuse controls

- Commands: 20/s sustained per User, burst 60 (04, 05).
- Uploads: 10 per minute per User.
- Sign-in endpoints: 10 failures per minute per IP, then a 1-minute block (the token is single-use; this only limits noise).
- Stream connections: 10 per User; the oldest is closed beyond that.
- Automations: chain guard and run limits (09 section 4).
- Gmail search endpoint: 30 per minute per User.

## 10. Privacy and data handling

- Gmail: store only subject, participants, count, last time and short snippets; never full bodies or attachments (10).
- Calendar events are visible only to their owner.
- Notifications to Captain's Tools carry Task titles unless the Project's "send details" switch is off (11 section 5.3). The default for Private Projects is off.
- Admins cannot read Private Projects (06); the Admin Project list shows only name and Owner.
- The audit trail: `activity` records who did what to a Task; Admin actions (status edits, Attachment removals, reassignments, purges) are also written to a small `admin_log` table-like activity series with actor and time, visible on the About page.
- Data export: Project CSV and JSON for anyone who can see the Project; no bulk export of everything in v0.1.0 apart from the backups.
- Data retention: Trash 30 days, `changes` 90 days, backups 14 nightly, `cmd_log` 24 hours, `automation_runs` last 50 per Automation.

## 11. Security test checklist (all automated unless noted)

1. Every non-public route returns 401 without a session; every command returns 403 for a Viewer except the personal-preference ops (06).
2. CSRF: a write without `X-Requested-With` returns 403; a wrong `Origin` returns 403.
3. SSO and notification token vectors (standards), including all failure cases.
4. Visibility leakage test (04 section 11, 15).
5. XSS: Task titles, descriptions, comments, field values, Project names, Section names, file names and Automation names containing `<img onerror>` and `<script>` render as text everywhere (DOM assertion with the in-repo browser-free renderer tests), and the guard test for `innerHTML`.
6. Upload: path traversal names, double extensions, oversize files, SVG with script (served as attachment).
7. Redirect: `next` values per standards; `safeNext` unit tests.
8. Encrypted tokens: the plain token never appears in the database file (a test scans the file bytes after a connection with a fake Google).
9. Headers present on every response type (HTML, JSON, static, SSE, error).
10. Container: a manual checklist runs `docker inspect` to confirm non-root, read-only, capabilities, healthcheck.
