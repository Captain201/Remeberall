# Single sign-on to the other company tools: operations

Captain's Tools is the place people sign in (password and 2FA). Each company tool (Rack Builder, Quote Register, ...) can
accept that sign-in instead of keeping its own accounts. Clicking **Open in new tab** or **Open here** (the same tab) on a Tools card opens the tool
already signed in, with the person's name and access level (Viewer or Editor). Signing out of Captain's Tools (or being
disabled, losing access, or timing out) signs them out of the tools too. What it does in detail is in SCOPE.md ("Tools" ›
Single sign-on). The contract the tools follow is in `SSO-CLIENT-SPEC.md`, the server side in `SSO-CAPTAINS-TOOLS-SERVER.md`.

## 1. Generate the secret

One shared secret for all tools: 64 hexadecimal characters.

```bash
openssl rand -hex 32
```

It is used as the **literal text** (all 64 characters), never decoded. Keep it in each machine's `.env` (or Docker secret), never in
git or an image, and never in a chat or ticket. Captain's Tools refuses to start if `SSO_SECRET` is set but is not exactly 64 hex
characters. Leave it empty and single sign-on is off everywhere: the Tools links stay plain links.

In Captain's Tools' `.env`:

```
SSO_SECRET=<the 64 characters>
SSO_TOKEN_TTL_SECONDS=60        # optional, 1-600; how long a sign-in or sign-out token is valid
```

Restart the container after changing `.env`. The Admin page's Tools section then says **SSO: enabled**.

## 2. Add a tool

1. Give the tool the same secret and its own audience name (below) and restart it.
2. In Captain's Tools: **Admin › Tools › Add link** (or edit the existing card).
   - **Name, description, web address**: what people see and the address their browser opens (the public or office-LAN address).
   - **Sign-in mode**: **POST form (recommended)**. **Legacy GET** is only for a tool that cannot accept the POST form yet; the token then
     travels in the address bar (history, proxy logs), so move the tool off it as soon as you can.
   - **App id**: lowercase letters, digits and hyphens, e.g. `rackbuilder`. It **must equal the tool's `SSO_AUDIENCE`**. Changing it later
     (on either side) breaks sign-in until both match again.
   - **Internal address** (optional): where *this server* reaches the tool for the sign-out calls, e.g. `http://rackbuilder:8080` on the Docker
     network. Blank = the web address. Only `/sso/logout` on this address is ever called.
3. Everyone starts as **Editor**. Change it per person in **Admin › Users › (row menu) › Tool access** (No access, Viewer, Editor). No access hides the
   link from that person and refuses the launch.

## 3. What each tool needs (environment)

| Variable | Meaning |
|---|---|
| `SSO_SECRET` | The same 64 characters as Captain's Tools. Unset = the tool runs open, as before. |
| `SSO_AUDIENCE` | The app id you typed in Captain's Tools (e.g. `rackbuilder`). Tokens for another audience are rejected. |
| `SSO_LOGIN_URL` | Captain's Tools' address; the "Sign in" button on the tool's "sign-in required" page points there. |
| `SSO_SESSION_HOURS` | Optional, default 12: how long the tool's own session lasts. |
| `SSO_EDITOR_ROLES` / `SSO_VIEWER_ROLES` / `SSO_DEFAULT_ROLE` | Optional fallback role mapping when a token carries no access level. Match the token's `role` text, which is the label of the person's highest role, in this order: Admin, Director, HR Manager, **Project Manager** (called "Manager" before Captain's Tools 1.3.4: update any list that says `Manager`), Technical BDM, Estimator, Sales, Technician, Apprentice. The `access` claim (viewer or editor) is unchanged, and people with one of the five newer roles get no default access to any tool until an admin grants it in Admin › Users › Tool access. |
| `SSO_ALLOW_GET` | Optional, off. `1` also accepts the legacy `GET /sso?t=` link. |

The tool must provide `POST /sso` (sign in) and `POST /sso/logout` (sign out); see the client spec.

## 4. Rollout order

1. Deploy the tools with `SSO_SECRET` **unset**: nothing changes for anyone.
2. Set `SSO_SECRET` in Captain's Tools, add the link for **one** tool (Rack Builder), give that tool the secret and `SSO_AUDIENCE`, and test it.
   Keep plain links for the others.
3. Migrate the other tools one at a time (secret + audience on the tool, then switch their Captain's Tools link to POST mode).
4. A tool must have `POST /sso/logout` before its link is switched on: until it does, sign-out calls to it fail (404) and are logged.
5. Lock down: with SSO on, a tool shows nothing without a Captain's Tools sign-in; opened directly it shows its "sign-in required" page.

## 5. Signing people out of the tools

Captain's Tools queues a sign-out call for **every SSO tool** (hidden ones too; plain links never) when:

- a person signs out;
- their Captain's Tools session times out (8 hours idle; checked every 5 minutes), unless they are still signed in on another browser;
- an admin disables them, or resets their password, 2FA or email;
- an admin changes or removes their access to a tool (that tool only);
- an admin presses **Admin › Tools › Sign everyone out of all tools** (asks to confirm; people are not signed out of Captain's Tools itself).

The worker sends each call within seconds: `POST <internal address>/sso/logout`, form field `t` = a signed logout token, 3 second timeout,
redirects not followed, answers never shown. A tool that is down is retried twice (after 30 seconds and 2 minutes). A person's own sign-out never waits
for or fails because of a tool. Calls are safe to repeat. If a tool is unreachable the person is simply signed out there when its own session expires.

**Reading the results:** each finished call is in **Admin › Audit log** as "Signed a person out of a tool" (`sso.logout_result`: tool, person, why, result
sent / failed / skipped, attempts, HTTP status). The worker log has one line per attempt (`[sso-logout] tool=... status=...`). Tokens and the secret are never logged.

| Result | Meaning and fix |
|---|---|
| `HTTP 401` | The tool rejected the token. Check that its `SSO_SECRET` is identical, its `SSO_AUDIENCE` equals the app id, and that both clocks are right. |
| `HTTP 404` | The tool has no `/sso/logout` yet. Upgrade it (rollout step 4). |
| `timed out` / `connection failed` | The tool is down or the internal address is wrong. Fix it; people are signed out there when its session expires, or press "Sign everyone out". |
| `skipped` | The link was switched back to a plain link before the call was sent. |
| `SSO_SECRET is not configured` | The secret was removed while calls were waiting. |

## 6. Rotating the secret

1. Generate a new one (`openssl rand -hex 32`).
2. Put it in `.env` of **Captain's Tools and every tool**, then restart them all together (a short outage is fine for internal tools). Until a tool has the new
   secret it answers 401 to sign-in and sign-out, and people cannot open it from Captain's Tools.
3. Press **Sign everyone out of all tools** so no session started under the old secret lingers, and check the audit log shows `sent` for every tool.
4. Remove the old secret everywhere it was written down.

If the secret may have leaked, rotate straight away and sign everyone out: anyone holding it can mint a sign-in for any tool.
