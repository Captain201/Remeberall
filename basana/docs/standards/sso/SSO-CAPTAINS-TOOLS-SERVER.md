# Captain's Tools — implementing the sign-in server (the "issuer" side)

**For Claude (or a developer) working on Captain's Tools.** Today Captain's Tools just links to the other tools in a new tab. Goal: make each link open the tool **already signed in**, using a signed, short-lived, single-use token, and sign people out of the tools when they sign out of Captain's Tools.

Read `SSO-CLIENT-SPEC.md` first. It is the contract; this document is the work to do on the issuer side. Where they disagree, the client spec wins. The tools to connect: Rack Builder (`aud` = `rackbuilder`), Quote Register (`quoteregister`), and any future tool.

Stack-agnostic. Snippets are Go and Node; use whatever Captain's Tools is written in.

## 1. What to build

1. **Secret + app registry** (config).
2. **Per-person, per-app access** (data + a small admin UI): none / viewer / editor.
3. **Token minting** (a tiny function).
4. **Launch route**: `GET /launch/<app>` → checks login + access → returns a page that auto-POSTs the token to the tool in a **new tab**.
5. **Apps menu** that uses `/launch/<app>` instead of plain links.
6. **Logout fan-out**: on logout / disable / delete, call each tool's `/sso/logout`.
7. Audit log, tests.

Nothing else in Captain's Tools changes: its own login (password + 2FA) stays the only login.

## 2. Config

```
SSO_SECRET=<64 hex chars, generated once: openssl rand -hex 32>   # same value in every tool's container
SSO_TOKEN_TTL_SECONDS=60
SSO_APPS=<see below, or a config file / table>
```
One secret for all internal tools is fine. It is used **as the literal string bytes** (`[]byte(secret)` / `Buffer.from(secret)`), never hex-decoded, on both sides. Keep it in `.env` or a Docker secret, never in git or the image.

App registry (file, env or DB table):

| Field | Example | Use |
|---|---|---|
| `id` | `rackbuilder` | URL slug and the token `aud`. Must equal the tool's `SSO_AUDIENCE`. |
| `name` | `Rack Builder` | Menu label |
| `url` | `http://host:8080` | Where the **browser** opens it (public/LAN address). Used as the form `action` base. |
| `internalUrl` | `http://rackbuilder:8080` | Where the **Captain's Tools server** calls `/sso/logout` (Docker network name). Defaults to `url`. |
| `roles` | `["viewer","editor"]` | Which access levels the app understands (for the admin UI). |

Example:
```json
[
  {"id":"rackbuilder","name":"Rack Builder","url":"http://host:8080","internalUrl":"http://rackbuilder:8080","roles":["viewer","editor"]},
  {"id":"quoteregister","name":"Quote Register","url":"http://host:8888","internalUrl":"http://quoteregister:8888","roles":["viewer","editor"]}
]
```
Adding a tool later = adding one entry and giving the tool the same secret + its `SSO_AUDIENCE`.

## 3. Data: who may use what

Table (or column on the staff record), e.g. `app_access(staff_id, app_id, access)` with `access ∈ {viewer, editor}`; **no row = no access** (the menu hides it and `/launch` returns 403).

* Admin UI: on each staff member, a row per app with a dropdown *No access / Viewer / Editor*.
* Reasonable defaults when you first deploy: map from existing staff roles (e.g. Manager → editor on every app, other staff → viewer) so nothing changes for people on day one; managers can then tighten it.
* `sub` is the staff member's **stable id** (never reused, not their email or name). Send it as a string.
* Editing or removing someone's access should also trigger a logout fan-out for that person (section 7) so the change takes effect now, not at session expiry.

## 4. Minting a token

Exact format (see client spec section 3):

```
payload   = JSON {"v":1,"typ":"login","aud":"<app id>","sub":"<staff id>","name":"..","role":"<CT role>","access":"viewer|editor","email":"..","iat":<unix>,"exp":<unix now+60>,"jti":"<16 random hex bytes>"}
token     = b64url(payload) + "." + b64url(HMAC_SHA256(secretBytes, b64url(payload)))
```
`b64url` = URL-safe base64, **no padding**. Sign the **encoded** payload string. Seconds, not milliseconds, for `exp`/`iat`. A fresh random `jti` every time.

Go:
```go
func mint(secret []byte, app string, u Staff, access string) string {
    now := time.Now().Unix()
    raw, _ := json.Marshal(map[string]any{
        "v": 1, "typ": "login", "aud": app, "sub": u.ID, "name": u.Name, "role": u.Role,
        "access": access, "email": u.Email, "iat": now, "exp": now + 60, "jti": randHex(16),
    })
    p := base64.RawURLEncoding.EncodeToString(raw)
    m := hmac.New(sha256.New, secret); m.Write([]byte(p))
    return p + "." + base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}
```
Node:
```js
const crypto = require('crypto');
const b64u = (b) => Buffer.from(b).toString('base64url');
function mint(secret, app, u, access, typ = 'login') {
  const now = Math.floor(Date.now() / 1000);
  const p = b64u(JSON.stringify({ v: 1, typ, aud: app, sub: String(u.id), name: u.name, role: u.role, access, email: u.email,
                                  iat: now, exp: now + 60, jti: crypto.randomBytes(16).toString('hex') }));
  return p + '.' + crypto.createHmac('sha256', Buffer.from(secret)).update(p).digest('base64url');
}
```
Check your implementation against the **test vector** in the client spec (use the vector's secret and payload; the signature must match byte for byte).

Rules: `exp` ≤ now + 600 (use 60). Never reuse a token. Never log a token. Include only the fields above; **never put anything secret in the payload** (it is signed, not encrypted).

## 5. Launch flow

Why a launch route and a form POST: the token never appears in a URL, browser history, proxy/server logs or Referer headers, and it is minted at the moment of the click so it is never stale.

```
GET /launch/<appId>        (requires Captain's Tools session; opened with target="_blank")
  1. look up the app in the registry            → 404 if unknown
  2. staff = current session user               → redirect to CT login if none
  3. access = app_access(staff, app)            → 403 page "You don't have access to <app>" if none
  4. token  = mint(secret, app.id, staff, access)
  5. respond 200 text/html, Cache-Control: no-store, with:
```
```html
<!doctype html>
<html><head><meta charset="utf-8"><title>Opening Rack Builder…</title>
<meta name="referrer" content="no-referrer"></head>
<body>
  <p>Opening Rack Builder…</p>
  <form id="f" method="POST" action="{{app.url}}/sso">
    <input type="hidden" name="t" value="{{token}}">
    <noscript><button>Continue</button></noscript>
  </form>
  <script>document.getElementById('f').submit()</script>
</body></html>
```
* HTML-escape the values (the token is base64url + `.`, safe, but escape anyway).
* In the menu use `<a href="/launch/rackbuilder" target="_blank" rel="noopener">`. The new tab loads this page, which immediately posts to the tool, which redirects to its home (`303 /`).
* The form must be a real HTML form `POST` (cross-origin form posts need no CORS). Do **not** use `fetch`.
* Do not follow with a Captain's Tools redirect that carries the token; keep it only in the page body.
* A tool that still only supports the old link (`GET /sso?t=`) can be launched with a 303 to `url + "/sso?t=" + token` **temporarily**; mark it for migration to the POST form.
* If the tool is unreachable the person sees the browser error in the new tab; Captain's Tools stays untouched.

## 6. Menu / UI changes

* Replace each plain link to a tool with `/launch/<id>` (new tab). Show only the apps the person has access to; show the access level as a small badge if useful.
* Optional: a "Signed in as / Viewer" hint on each tile.

## 7. Logout fan-out

Triggers: the person logs out of Captain's Tools; their session times out server-side; an admin disables/deletes them; an admin changes their access to an app (send only to that app); an admin does "sign everyone out" (`sub:"*"`).

For each app the person could have used (simplest and fine: every app in the registry), do a **server-to-server** call:
```
POST {app.internalUrl}/sso/logout
Content-Type: application/x-www-form-urlencoded
t=<mint(secret, app.id, {id: sub}, "", typ="logout")>
```
Payload for a logout token: `{"v":1,"typ":"logout","aud":"<app>","sub":"<staff id or *>","iat":..,"exp":now+60,"jti":..}`: same signing code, `typ` = `"logout"`, no name/access needed.

* Do it in the background with a short timeout (≈3 s) and 1–2 retries; **never block or fail the user's logout** on it. Log failures (app id, error), never the token.
* Expected response `200 {"ok":true}`; `401` means the token was rejected (wrong secret/aud/clock): fix config.
* Receivers keep a revocation timestamp per person; any session they started before it is dead on the next request. Signing in again later works normally.
* Idempotent: calling twice is harmless.

## 8. Audit and safety

* Log each launch and each logout fan-out: who, app, access level, time, result. Do not log tokens or the secret.
* Rate-limit `/launch` per user (a few per second is plenty).
* `/launch` must require a valid Captain's Tools session and must not be callable cross-site to mint tokens (it returns a page, and the session cookie should be `SameSite=Lax`; GET navigation from another site could open it, which at worst opens the tool in the person's own session, so also check `Sec-Fetch-Site`/`Referer` if you want to be strict).
* Keep the system clock correct (NTP). Tools reject expired and far-future tokens.
* The secret rotates by changing it in every container at once (brief outage, acceptable on an internal tool). If you later need zero-downtime rotation, add a `kid` field (additive, see section 9) and let tools accept two secrets.

## 9. Changing the token later without breaking tools

You own the sender, so you control the upgrade path:

* **Add optional fields freely** (`groups`, `dept`, `locale`, `perms`, `kid`, …). Tools ignore fields they don't know. Don't rename, remove, retype or reinterpret existing fields.
* Keep `v: 1` while changes are additive. If you ever need a breaking change: add a per-app `tokenVersion` to the registry (default 1), mint with that version only for apps that have been upgraded, and flip them one at a time.
* New token kinds use a new `typ`; tools that don't know it reject it safely.
* Making a field required (like `aud`) = upgrade all tools first, then start enforcing/sending. Old tools that never checked `aud` keep working because extra fields are ignored. Quote Register's current Go verifier ignores unknown fields, so it accepts the new payload as-is.
* New access levels: add the value to that app's `roles` list **after** the app understands it. Tools map unknown `access` values to viewer.
* The Quote Register today receives `role` and the old `GET /sso?t=` form. It keeps working during migration; once it supports `POST /sso`, `aud` and `/sso/logout`, switch its launch to the POST form.

## 10. Tests to write

1. `mint` matches the client-spec test vector.
2. `/launch/<app>`: unknown app 404; not logged in → login redirect; no access 403; success → HTML containing a form with `action = app.url + "/sso"`, one hidden `t`, and a token whose payload has the right `aud`, `sub`, `access`, `exp` ≈ now+60 and a fresh `jti` each call.
3. Two launches give different tokens.
4. Logout: after logging out / disabling a user, a mock tool receives one `POST /sso/logout` per app with a valid logout token (`typ` logout, right `sub`/`aud`); a mock returning 500 does not break the user's logout.
5. End-to-end against Rack Builder: `SSO_SECRET=… SSO_AUDIENCE=rackbuilder`; launch → lands signed in with the right role; viewer is read-only; after logout the Rack Builder tab's next request is `401`.

## 11. Rollout order

1. Deploy the tools with `SSO_SECRET` **unset** (nothing changes).
2. Add the registry, access table and `/launch`; verify with `SSO_SECRET` set on **one** tool (Rack Builder), keeping the old plain link for the others.
3. Migrate the others one by one (give them `SSO_SECRET` + `SSO_AUDIENCE`, switch their menu entry to `/launch`).
4. Enable the logout fan-out once each tool has `/sso/logout`.
5. Lock down: with SSO on, a tool shows nothing without a Captain's Tools sign-in; direct visits show its "Sign in required" page whose button goes to Captain's Tools (`SSO_LOGIN_URL`).
