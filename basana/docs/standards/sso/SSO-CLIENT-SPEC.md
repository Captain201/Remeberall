# Captain's Tools sign-in — spec for tools that accept it (the "client" side)

This is a complete, tool-agnostic specification. Give it to Claude (or any developer) working on **any internal tool** that should let people in via Captain's Tools instead of having its own accounts. Language, framework and storage do not matter; the wire format does.

Rack Builder (Node, no dependencies) is the reference implementation: `server.js`, the "SSO" section. Reading it next to this document is the fastest way to check an implementation.

## 1. How it works

```
Browser ── signs in to Captain's Tools (password + 2FA) ──► Captain's Tools
Browser ◄── small page that auto-POSTs a signed token ───── Captain's Tools   (opened in a new tab)
Browser ── POST  http://tool:port/sso   t=<token> ─────────► Tool
Tool: verify signature, audience, expiry, one-time use → set its OWN session cookie → 303 to /
```

* The tool has **no accounts or passwords**. Identity, staff list and roles live only in Captain's Tools.
* The token is a short-lived (about 60 s), single-use, signed introduction. The tool then runs its own session.
* Logging out of Captain's Tools tells every tool (server-to-server, section 6), so sessions end promptly.
* **Fallback:** when the shared secret is not configured, the tool runs open exactly as it did before SSO (Rack Builder does this). A tool that never had an open mode may instead show a "who are you?" picker.

## 2. Configuration (environment variables)

| Variable | Required | Meaning |
|---|---|---|
| `SSO_SECRET` | yes, to turn SSO on | Shared secret. One value for all internal tools is fine. Use its bytes **exactly as written** (UTF-8 of the string; do **not** hex- or base64-decode it). Recommended: 32 random bytes, hex-encoded, so it is 64 plain characters. |
| `SSO_AUDIENCE` | yes | The name this tool answers to, e.g. `rackbuilder`. Tokens whose `aud` does not include it are rejected. Pick a short lowercase id and tell Captain's Tools the same id. |
| `SSO_LOGIN_URL` | recommended | Where the "Sign in" button on the unauthorised page points (Captain's Tools address). Hide the button if unset. |
| `SSO_SESSION_HOURS` | optional, 12 | Session length. |
| `SSO_EDITOR_ROLES` / `SSO_VIEWER_ROLES` / `SSO_DEFAULT_ROLE` | optional | Fallback role mapping when a token has no `access` field (section 5). Defaults: editors `editor,manager,admin`, viewers `viewer`, default `viewer`. |
| `SSO_ALLOW_GET` | optional, off | `1` also accepts the legacy `GET /sso?t=…` link. Off by default because the token would travel in the URL (history, proxy logs, Referer). |

Without `SSO_SECRET`: SSO is off and nothing below applies.

## 3. The token

```
token   = base64url(payload) + "." + base64url(signature)
payload = UTF-8 JSON object
signature = HMAC-SHA256(key = bytes(SSO_SECRET), message = the base64url(payload) string exactly as it appears in the token)
```

* base64url = RFC 4648 §5 alphabet (`-` and `_`), **no `=` padding**. Be lenient decoding, strict encoding.
* The signature covers the **encoded string**, not the decoded JSON. Verify before parsing anything.
* Split on the **last** `.`.
* Compare signatures in constant time.

### Payload fields

| Field | Type | Login token | Notes |
|---|---|---|---|
| `v` | int | optional (default 1) | Protocol version. Receivers accept any version they understand (section 9). |
| `typ` | string | optional (default `"login"`) | `"login"` or `"logout"`. Reject a token whose `typ` is not what the endpoint expects. A logout token must never log anyone in. |
| `aud` | string or string[] | **required** | Which tools the token is for. Receiver requires its `SSO_AUDIENCE` to be in it. This is what stops a token for tool A being replayed against tool B when all tools share one secret. |
| `sub` | string | **required** | Stable staff id. Never reuse an id for a different person. Treat as an opaque string (accept numbers by converting to string). |
| `exp` | int, unix **seconds** | **required** | Reject if `now > exp`. Also reject if `exp > now + 600` (a token that lives long is a bug or an attack). Senders use now+60. |
| `name` | string | recommended | Display name. If missing, use `sub`. |
| `role` | string | optional | The person's role in Captain's Tools (e.g. `Manager`). Informational, and the fallback for access. |
| `access` | string | optional | The access level **for this tool**: `editor` or `viewer` (see section 5). |
| `email` | string | optional | Display only. |
| `jti` | string | recommended | Unique token id for replay detection. If absent, use the signature string as the id. |
| `iat` | int | optional | Issued-at. Not required by receivers. |

**Unknown fields must be ignored, never rejected.** That is how the format grows (section 9).

### Checks, in order

1. Contains a `.`; signature decodes; HMAC matches. Else **bad signature**.
2. Payload decodes to a JSON object.
3. `typ` (default login) equals the expected type.
4. `aud` contains this tool's audience.
5. `exp` is an integer; not expired; not more than 600 s in the future. (Optionally allow ~5 s clock skew.)
6. `sub` present and non-empty.
7. `jti` (or signature) not seen before; remember it until its `exp`, then forget. In-memory is enough because tokens live under a minute; a restart only reopens a window of at most the token's remaining life.

Any failure: **do not reveal which**. Log the reason server-side (never log the token itself) and show the generic "link invalid or expired" page with HTTP 401.

### Test vector

Secret (the 41 characters, taken literally): `test-secret-0123456789abcdef-test-secret`

Payload:
```
{"v":1,"typ":"login","aud":"rackbuilder","sub":"7","name":"Noah","role":"Manager","access":"editor","email":"noah@example.com","exp":1893456000,"jti":"f3a9c1d2e4b50617"}
```
Token:
```
eyJ2IjoxLCJ0eXAiOiJsb2dpbiIsImF1ZCI6InJhY2tidWlsZGVyIiwic3ViIjoiNyIsIm5hbWUiOiJOb2FoIiwicm9sZSI6Ik1hbmFnZXIiLCJhY2Nlc3MiOiJlZGl0b3IiLCJlbWFpbCI6Im5vYWhAZXhhbXBsZS5jb20iLCJleHAiOjE4OTM0NTYwMDAsImp0aSI6ImYzYTljMWQyZTRiNTA2MTcifQ.LRRXDNt_iEcBXliPY6sjaKPamiNkOPixvm4hRj0VcsA
```
Signature part: `LRRXDNt_iEcBXliPY6sjaKPamiNkOPixvm4hRj0VcsA`.
(Its `exp` is in 2030, so a real receiver would reject it as "too far in the future": use it to test the **signature step** and inject the clock for the rest.)

Logout token for the same secret, `{"v":1,"typ":"logout","aud":"rackbuilder","sub":"7","exp":1893456000,"jti":"0a1b2c3d4e5f6071"}`:
```
eyJ2IjoxLCJ0eXAiOiJsb2dvdXQiLCJhdWQiOiJyYWNrYnVpbGRlciIsInN1YiI6IjciLCJleHAiOjE4OTM0NTYwMDAsImp0aSI6IjBhMWIyYzNkNGU1ZjYwNzEifQ.eAcS1gf_wTYeMngSF97Celmi1AcqSx7_4roOoDWftcA
```

## 4. Endpoints the tool must provide

### `POST /sso` — sign in
* Body: `application/x-www-form-urlencoded`, field `t` = the token. Also accept JSON `{"t": "..."}` or the bare token as the body (lenient). Limit the body to ~16 KB.
* Success: verify (section 3) → create a session (section 7) → `Set-Cookie` → **`303 See Other` to `/`** (a 303 so the browser turns the POST into a GET; never return the app from the POST itself).
* Failure: `401` with the "sign in required / link expired" page. No cookie.
* Never put the token in a redirect URL, a log line or a cookie.
* Optional legacy: `GET /sso?t=…` behaves identically, only when explicitly enabled.

### `POST /sso/logout` — Captain's Tools says "this person signed out"
Described in section 6. Server-to-server; carries no cookie.

### Everything else
If SSO is on and the request has no valid session: browser page requests get the unauthorised page (HTTP 401, themed, with the configurable link, **no app files**); API/XHR requests get `401` JSON (`{"error":"Sign in required"}`) so the front end can reload to the sign-in page. A tiny allow-list of public assets (logo, favicon) is fine so the unauthorised page can be branded. Keep the health-check endpoint public if the container platform needs it, and make it reveal nothing beyond "ok".

## 5. Access levels (roles)

Captain's Tools decides, per tool, what each person may do and sends it as `access`:

| `access` | Meaning |
|---|---|
| `editor` | Everything the tool allows. |
| `viewer` | Read everything, change nothing: no create, edit or delete anywhere. Hide editing UI that would be dead buttons. |

Receiver algorithm:
1. If `access` is present: `editor` → editor, `viewer` → viewer, **anything else → the default role** (viewer unless configured otherwise). Compare case-insensitively.
2. If `access` is absent (older senders): map `role` case-insensitively with the fallback lists (`SSO_EDITOR_ROLES`, `SSO_VIEWER_ROLES`), anything not listed → default role.
3. Default role is `viewer` ("fail closed"). A tool can make it `editor` through config only on purpose.

A tool may define extra levels later (e.g. `admin`); it then maps any it does not understand to its default. Keep `editor`/`viewer` meaning stable.

**Enforce on the server, not only in the UI.** For a viewer, reject every request that is not a safe read (anything other than GET/HEAD, or any specific write route) with `403`, whatever the front end does. The UI should additionally hide creation/editing controls and open records read-only.

## 6. Logout from Captain's Tools

Sessions are stateless signed cookies, so a logout needs a small revocation list.

Captain's Tools, when someone logs out (or is disabled/removed), calls **each tool server-to-server**:

```
POST http://<tool-internal-host>:<port>/sso/logout
Content-Type: application/x-www-form-urlencoded

t=<logout token>          // typ "logout", aud = that tool, sub = staff id (or "*" = everyone)
```
Receiver:
1. Verify exactly as section 3 but with expected `typ = "logout"`. A login token must not work here and vice versa.
2. Store `revokedBefore[sub] = now` (**milliseconds**, same unit as the session's `iat`). `sub "*"` stores `revokedBefore["*"]`. Persist it (a small JSON file on the data volume is fine) so a restart does not resurrect sessions. Entries older than the session lifetime can be dropped.
3. A session is valid only if `session.iat > max(revokedBefore[sub], revokedBefore["*"])`. The very next request after logout fails with 401; the person signing in again gets a fresh session that is newer than the revocation.
4. Reply `200 {"ok":true}`. Invalid token → `401`. Do not require a cookie.

If a tool cannot be reached the person is simply signed out when its session expires. Captain's Tools should log failures and not block the logout.

## 7. The tool's own session

* Create a session only after a successful `/sso`. Cookie name must be **distinctive per tool** (cookies are shared across ports on one host!). Rack Builder uses `rb_session`.
* Attributes: `Path=/; HttpOnly; SameSite=Lax; Max-Age=<session seconds>`; add `Secure` when served over HTTPS.
* Stateless design (recommended, no database): cookie = `base64url(sessionJSON) + "." + base64url(HMAC-SHA256(sessionKey, base64url(sessionJSON)))` where `sessionKey = HMAC-SHA256(secret, "<tool>-session-v1")`. This guarantees a sign-in token can never be accepted as a session cookie. Session JSON holds `sub, name, role, access, email, iat (ms), exp (ms)`. Re-derive the effective role from `access`/`role` on every request so a config change applies at once.
* A server-side session table works equally well; then `/sso/logout` just deletes that person's rows.
* Sessions are fixed length (no sliding renewal). Expiry → 401 → the front end reloads → unauthorised page → person re-opens the tool from Captain's Tools.

## 8. What the tool should show

* **Unauthorised page** (no session, bad/expired link): short title, one sentence, a button "Sign in" to `SSO_LOGIN_URL` (hidden when unset), no tool data. HTTP 401.
* **Who am I**: show the signed-in name and role somewhere unobtrusive, a "Sign out" (clears the local cookie, reloads) and a link back to Captain's Tools.
* **Viewer mode**: a clear "view-only" banner; hide create/edit/delete.
* **Attribution** (nice to have): stamp changes with `sub`/`name` (e.g. "last saved by Noah") using the verified session, never a value sent by the browser.

## 9. Evolving the token without breaking anything

Rules for **senders** (Captain's Tools):
* Only **add optional fields**. Never rename, remove, or change the meaning or type of an existing field.
* Old receivers ignore fields they do not know, so an added field is safe the moment it ships.
* Keep `v` at `1` while changes stay additive. Bump `v` only for a breaking change, and then support the old version on the sender side until every tool has upgraded (send the version the target tool announces, or send both formats during a rollout).
* New token types use a new `typ` value; receivers that do not know it reject it, which is the safe behaviour.
* If a field **must** become required (as `aud` did), deploy the receivers first, then the sender. Receivers should reject only for fields the spec lists as required.

Rules for **receivers** (tools):
* Ignore unknown fields. Treat unknown `typ`, unsupported `v` or a missing required field as an invalid token.
* Accept `v` missing as 1, and any `v ≤` the highest you implement.
* Never branch on fields that are not in this spec; optional new fields (e.g. `dept`, `groups`, `locale`, per-tool permission lists) are for the tool to read **if it wants them** and fall back gracefully when absent.
* Roles: grow by adding `access` values that old tools map to their default (viewer). Never repurpose `editor`/`viewer`.

Possible additive fields later: `groups` (string[]), `tenant`, `locale`, `perms` (object keyed by tool), `kid` (key id, for secret rotation with two accepted secrets), `iat`.

## 10. Security notes

* Constant-time compare for every signature; verify the signature **before** parsing JSON or trusting any field.
* Token lifetime ≤ 60 s from the sender, receivers cap at 600 s; one-time use via `jti`/signature.
* One shared secret for all internal tools is acceptable here: `aud` stops cross-tool replay, and the stateless session key is derived per tool. Anyone who holds the secret can mint tokens for any tool, so keep it in the container environment / secrets file, not in the repo or images.
* Host clocks must agree (same Docker host does). Allow ≤ 5 s skew if you ever span hosts.
* The `POST /sso` handoff keeps the token out of URLs, history, server logs and Referer headers. Do not enable the GET form unless you accept those exposures.
* Do not log tokens, cookies or the secret. Do not echo the reason for a rejection to the browser.
* Serve over HTTPS if the tool is ever reachable outside the LAN, then add `Secure` to cookies.

## 11. Implementation checklist

- [ ] Reads `SSO_SECRET`, `SSO_AUDIENCE`, `SSO_LOGIN_URL`, session length; SSO off when no secret
- [ ] Token verify: signature (constant time) → JSON → typ → aud → exp (+600 cap) → sub → one-time id
- [ ] `POST /sso` (form `t`) → session cookie → `303 /`; failure → themed 401 page
- [ ] Gate for **every** other route; API 401 JSON; tiny public allow-list
- [ ] Session cookie with a distinctive name; `iat` in ms; fixed expiry
- [ ] `access` / `role` → editor | viewer with default `viewer`; server-side write blocking for viewers
- [ ] `POST /sso/logout` with revocation list persisted; session check uses `iat`
- [ ] UI: who-am-I, sign out, back-to-Captain's-Tools, viewer banner, hidden editing controls
- [ ] Unknown token fields ignored; test vector passes; replayed, expired, wrong-audience, wrong-type, tampered and future-dated tokens are rejected
- [ ] A way to mint test tokens locally (Rack Builder: `node server.js mktoken --sub 1 --name Noah --access viewer --html test.html`)
