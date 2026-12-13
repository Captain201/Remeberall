# The browser holds the whole working set; the server supplies the UI, a change stream and checked writes

Speed is the main thing BAsana exists to fix compared with cloud task tools. Today's scale is small (about 1,400 Tasks across 26 Projects after a year), so each browser loads everything its User may see, including completed Tasks and comments, into memory and a persistent local cache (IndexedDB), and does filtering, sorting, grouping, Gantt layout, the command palette and all search locally. There is no lazy-loading of old Tasks and no server search. Every change gets a server-side revision number. On later visits the browser asks only for "changes since revision N" and then listens on a live stream (Server-Sent Events), so reopening the app an hour later does not reload anything. Removed or newly hidden items arrive as deletions in that stream. The first-ever load shows a progress bar with a stage label. Only the current view is drawn first; the other views are prepared in the background. Writes are small commands the server checks, applies and broadcasts; the UI updates optimistically and rolls back with a message if refused. Conflicts are resolved per field, last write wins.

The cache is not wiped on sign-out, because the hardware and layout are trusted and a warm cache is the speed feature. It is kept per signed-in User, so a different User on the same browser never sees the previous User's data. The server never sends a User anything they may not see; the cache only ever holds what the server sent that User.

The server still owns what must happen without a browser or must not be trusted to the browser: permission filtering (data from Private projects is never sent to people who cannot see it), Automations, Google sync, Captain's Tools notifications, and backups.

## Considered Options

- Server-rendered pages or a request per view: simplest to build, but it is the slow, refresh-driven experience we are replacing.
- Loading only recent Tasks first and fetching old ones on demand (with a server search fallback): unnecessary at this scale and would break the "all search is local" rule.
- Wiping the cache on sign-out: rejected by the owner because a warm cache is the point and the devices are trusted.
- Offline writes that queue and sync later: rejected for now because of conflict handling; the cache is read-only offline.
- Brotli for transfer: not in the Go standard library, so responses are gzip-compressed (static files precompressed once at start-up).

## Consequences

The first load is about one to two MB at today's scale, and the design is budgeted for ten times that. A revision log and delta protocol must be designed carefully, because the client trusts it. Anything that makes a Task invisible to a User (removed from a Project, Private project changes, deletion) must reach their cache as an explicit removal.
