# Google access is per-User OAuth with read-only scopes

Each User connects their own Google account once. BAsana stores their refresh token encrypted under `./data` and asks only for read-only scopes (`calendar.readonly`, `gmail.readonly`, `drive.readonly`). The Workspace consent screen is set to Internal, so no Google review is needed. The redirect needs a real HTTPS hostname behind Nginx Proxy Manager. BAsana never changes Drive sharing, sends mail, or writes to calendars. The picker, the Gmail thread search and the calendar all run with the User's own token.

## Considered Options

- A service account with domain-wide delegation: one admin step and no per-person consent, but it can read every person's mail, calendar and Drive, a leaked key exposes the whole company, and it cannot power the Google file picker.
- `drive.file` scope only: narrower, but other Users could not fetch previews for a file someone else picked.

## Consequences

If a User disconnects or leaves, the email threads they attached stop syncing and show a paused badge until someone re-attaches them. The encryption key for stored tokens must never change once data exists (app baseline section 3).
