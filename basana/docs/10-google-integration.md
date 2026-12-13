# 10. Google integration

> Read-only, per-User, optional (ADR-0006, ADR-0007). BAsana runs fully without any of it: with `GOOGLE_CLIENT_ID` unset the Google UI is hidden and `settings.google_enabled=false`. Google is built **last** (see [`16-build-plan.md`](16-build-plan.md)).

## 1. What is and is not included

| Feature | v0.1.0 |
|---|---|
| Link Drive **files** to a Task (Picker in a modal) | ✔ metadata only, open in new tab |
| Link an existing Drive **folder** to a Project | ✔ quick-access card, no folder creation |
| Preview linked file inside BAsana | ✔ thumbnail and embedded preview (see 6) |
| Attach a **Gmail thread** to a Task, kept in sync with new replies | ✔ one-way Gmail → BAsana, "Open in Gmail" new tab |
| Send email, create drafts, or turn email into Tasks | ✘ out of scope |
| Per-User **Calendar**, read-only, on Dashboard and Calendar page | ✔ one-way |
| Write to Calendar, show Tasks in Google Calendar, shared calendars sync | ✘ |
| Create Drive files or folders | ✘ |

## 2. Scopes (all read-only)

```
openid email
https://www.googleapis.com/auth/calendar.readonly
https://www.googleapis.com/auth/gmail.readonly
https://www.googleapis.com/auth/drive.readonly
```

`drive.readonly` is a **restricted** scope in Google's terms; because the consent screen is **Internal** (Workspace organisation only), no Google verification or security assessment is required. The Picker is used with this scope so the User chooses files, but the token can read any Drive file the User can; BAsana only ever fetches metadata and thumbnails for files linked by the User (never lists or scans Drive).

## 3. One-time Google Cloud setup (Admin does this once)

1. Open <https://console.cloud.google.com/> signed in as a Workspace admin. Create a project named **BAsana**.
2. **APIs & Services → Library**: enable **Google Calendar API**, **Gmail API**, **Google Drive API**, **Google Picker API**.
3. **APIs & Services → OAuth consent screen**: User type **Internal**. App name **BAsana**, support email, logo (`icon-192.png`). Add the four scopes in section 2. Save.
4. **Credentials → Create credentials → OAuth client ID**: type **Web application**, name BAsana. **Authorised JavaScript origins**: `https://<APP_HOST>` (needed by the Picker). **Authorised redirect URI**: `https://<APP_HOST>/google/callback`. Copy the Client ID and Client secret.
5. **Credentials → Create credentials → API key**: restrict it to **Google Picker API** and to HTTP referrer `https://<APP_HOST>/*`. Copy the key.
6. Note the **project number** (Dashboard → Project info), needed by the Picker as `appId`.
7. Put into `.env` (see [`14-operations.md`](14-operations.md)): `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET`, `GOOGLE_API_KEY`, `GOOGLE_PROJECT_NUMBER`, `APP_URL=https://<APP_HOST>`, and a freshly generated `BASANA_SECRET_KEY` (32 random bytes, base64; **never change it afterwards** or stored tokens become unreadable, and every User must reconnect).
8. Restart the container. **Admin → About** shows each check in green or with the fix.

**Hostname requirement.** Google requires an HTTPS redirect URI on a real domain (not a bare LAN IP; `localhost` is only allowed for development). BAsana can stay LAN/VPN-only: create an internal DNS name (for example `basana.<yourdomain>`) pointing at Nginx Proxy Manager, with a certificate (DNS-challenge Let's Encrypt works without exposing the host). Only the User's **browser** is redirected to Google and back; Google never connects to BAsana. This is the answer to "if we can block all else, allow just Google": nothing needs to be reachable from the internet for v0.1.0, because polling is outbound from BAsana (ADR-0007). If Nginx Proxy Manager access lists are used, no Google IP allowance is required.

**Outbound access from the container:** HTTPS to `oauth2.googleapis.com`, `www.googleapis.com`, `gmail.googleapis.com`, `www.google.com` (token revocation). Fully documented so a firewall can allow exactly these.

## 4. Connect flow (per User)

1. Settings → Google → **Connect**. The browser navigates (same tab) to `GET /google/connect`.
2. Server creates `state` (random, bound to the session, 10 min expiry, stored in memory) and PKCE verifier, redirects to Google with `access_type=offline`, `prompt=consent`, `include_granted_scopes=true`, `login_hint=<the User's email>`, and the four scopes.
3. Google consent. Because the app is Internal and the User is in the Workspace, consent is a single click.
4. Google redirects to `/google/callback?code&state`. Server verifies `state` and the session, exchanges the code (client secret + PKCE), checks that the granted scopes include all required ones and that the Google account's hosted domain matches the Workspace (`hd` claim) if `GOOGLE_ALLOWED_DOMAIN` is set.
5. Refresh token is **encrypted** (AES-256-GCM, random nonce, key derived from `BASANA_SECRET_KEY` with HKDF) and stored in `google_accounts`. Access tokens are cached in memory only, refreshed on demand.
6. Redirect to `/?google=connected`; the SPA toasts "Google connected" and starts the first sync.
7. **Disconnect** (`POST /google/disconnect`): revoke the token at Google, delete the row, calendar cache, and mark that User's linked threads `paused` ("owner disconnected Google"). Linked **files** remain (metadata only).

Errors: user denied → `/?google=error` with "Google access wasn't granted". `invalid_grant` later (revoked, password reset, 6 months unused) → account `broken`, banner "Reconnect Google", polling for that User stops, their linked threads show "Paused: reconnect Google".

## 5. Polling (ADR-0007)

A **Google sync manager** goroutine runs a loop every `GOOGLE_POLL_SECONDS` (default 90) with small random jitter per User. Jobs are small functions (`syncCalendar(user)`, `syncThreads(user)`, `refreshFile(task, drive_id)`) so that a future push mechanism can call them directly.

| Job | Method | Notes |
|---|---|---|
| Calendar | `calendarList.list` once per hour; per selected calendar `events.list` with `syncToken` for incremental updates; the first sync uses `timeMin = now-30d`, `timeMax = now+120d`, `singleEvents=true` | Token expired (410) → full resync. Results into `gcal_events`, `changes` rows with `scope = user` |
| Gmail threads | `users.history.list` from the stored `historyId`, filtered by the linked thread ids; on new messages `threads.get?format=metadata` (headers From/To/Subject/Date) plus a short snippet | Updates `linked_threads`, creates a `changes` row and the `email.reply` domain event (Automation trigger and notification). History expired (404) → refetch all of that User's linked threads |
| Drive file metadata | on link only; refreshed lazily when a Task is opened and at most daily | name, mime, thumbnail link, `modifiedTime`; a 404/403 marks the link "No longer accessible" |

Rules:
- Only Users with `state=ok` and at least one selected calendar or linked thread are polled.
- Each request has a 15 s timeout; failures back off exponentially (to a max of 15 min) per User and never block other Users.
- Quota safe: at 20 Users and 90 s, about 800 calls per day per Google API per User is far below limits.
- Gmail data stored: subject, participants (name and address), message count, last-message time, up to the last 5 snippets of 200 characters each, thread url. **Never** bodies or attachments.
- The thread is synced with the token of the **User who attached it** (`attached_by`). Other Users see the stored metadata. If that User disconnects, the thread pauses; another User may "Take over sync" (re-attach) if the thread is in their mailbox.
- "Open in Gmail" is `https://mail.google.com/mail/u/<attached_by email>/#all/<threadId>`, opened in a new tab. A User who is not a participant sees Gmail's own access error; the UI says "Only people on this email can open it".

## 6. Linked files, Picker and previews

### Picker (modal)

- "Link file" opens the BAsana modal that loads the Google Picker (`https://apis.google.com/js/api.js`, `gapi.load('picker')`) in an overlay iframe within the page, using the token from `GET /google/picker-token` (a fresh access token, plus API key and project number). View: My Drive, Shared with me, Shared drives (`setEnableDrives(true)`), Recent; multi-select. Folder mode for the Project folder (`DocsView(FOLDERS).setSelectFolderEnabled(true)`).
- Result per file: `{id, name, mimeType, url, iconUrl}` sent in `link.add_file`. Nothing else is stored.
- A **BAsana-built Drive browser** (in-modal list using `files.list`) is a documented fallback **if the Picker proves unsuitable** in the deployment (for example blocked third-party scripts). Not built in v0.1.0 unless the Picker fails the acceptance check.

### Content Security Policy

When Google is enabled the CSP is extended (see [`13-security.md`](13-security.md)):

```
script-src  'self' https://apis.google.com
frame-src   https://docs.google.com https://drive.google.com https://content.googleapis.com https://accounts.google.com
connect-src 'self' https://www.googleapis.com https://content.googleapis.com
img-src     'self' data: blob: https://*.googleusercontent.com https://drive.google.com https://*.gstatic.com
```

With Google disabled none of these origins are added.

### Previews

- Linked file card: icon, name, type, "Open" (new tab), and where possible a **thumbnail**. Drive `thumbnailLink` needs the viewer's own authorisation; the browser fetches it with the signed-in User's Google access token only if that User has connected Google (token from the picker-token endpoint), converts to a blob URL, and shows it. Fallback: type icon. **To verify at build time:** whether thumbnails fetched this way render for the User; if not, use the icon (acceptance check in 16).
- "Preview" opens a modal with an iframe of `https://drive.google.com/file/d/<id>/preview`. Users who are not signed in to Google in that browser, or lack access, see Google's own message in the frame.
- BAsana never proxies file contents through the server, and never stores them.

### Folder

Project Overview shows the Linked folder as a card (name, "Open in Drive" new tab). Only Collaborators and the Owner may link or change it.

## 7. Calendar

- Settings lists the User's calendars with checkboxes (default: primary only). Selections are stored (`gcal_calendars.selected`) and synced.
- Dashboard widget shows today and the next 7 days; the Calendar page shows month/week/agenda. Read only; clicking an event opens a popover with details and "Open in Google Calendar" (new tab).
- All-day events use dates; timed events are shown in Brisbane time.
- Events are **per User and private**: never sent to other Users (`scope = user`).

## 8. Errors and states shown to the User

| Condition | UI |
|---|---|
| Google not configured | Google section hidden; Admin → About shows what is missing |
| Not connected | Prompts in widgets and Link dialogs: "Connect Google" |
| Account broken | Top banner on Dashboard and Settings; thread cards "Paused: reconnect Google" |
| Quota or network failure | Small "Google sync delayed" badge in Settings, silent elsewhere; retries automatically |
| File inaccessible | Card shows "No longer accessible" with Open still available |
| Thread not found (deleted) | Card shows "Thread no longer in Gmail" and stops syncing |

## 9. Security notes

See [`13-security.md`](13-security.md): tokens encrypted at rest, never sent to the browser except the short-lived access token for the Picker and thumbnails (scope-limited, 1 hour), `state` and PKCE on OAuth, no refresh tokens in logs, no Google data in notifications to Captain's Tools beyond the Task title and the sender's name.

## 10. Acceptance checks (used by WP9 and WP10 in 16)

1. Connect Google as an editor; row exists, token not readable in the database; Disconnect revokes.
2. Attach a Gmail thread; reply from another account; within 2 polls the Task shows the new reply, a notification fires, `email.reply` Automations run.
3. Link a Drive file with the Picker inside a modal in the same tab; Open launches a new tab.
4. Link a folder to a Project; card shown to members.
5. Calendar events appear on the Dashboard for the chosen calendars within 90 s; deleting an event removes it on the next poll.
6. Revoke access in the Google account page; BAsana shows "Reconnect Google" within one poll and nothing crashes.
7. With Google variables unset the app is fully usable and shows no Google UI.
