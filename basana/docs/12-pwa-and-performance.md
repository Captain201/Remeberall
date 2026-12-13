# 12. PWA and performance

> Speed is the main reason BAsana exists (the user's own words: "speed is the main issue we want to fix with current cloud-based solutions"). This document is the budget, the techniques, and how to check them. The data side is [`04-sync-protocol.md`](04-sync-protocol.md) and ADR-0003.

## 1. Budgets

Measured on a mid-range laptop and a mid-range phone over the office LAN (no throttling), with the real size of the data: **1,439 Tasks, 26 Projects, about 5,000 comments, 20 Users**, and a stress profile of **15,000 Tasks, 150 Projects**.

| Moment | Budget |
|---|---|
| Cold first visit (no cache): app shell visible | < 1.0 s |
| Cold first visit: bootstrap of the real data set, progress bar until ready | < 3 s on LAN; progress bar shown if > 400 ms |
| **Warm start** (cache present): first meaningful paint with data | **< 300 ms** |
| Warm start: stream connected and caught up | < 1 s |
| Route change between views (Board, List, Gantt, My Tasks, Dashboard) | < 100 ms to first paint, then animate |
| Layout switch inside a Project | < 100 ms |
| Open Task panel | first paint < 50 ms (data already local), animation 320 ms |
| Command palette open and first results | < 50 ms (15,000 Tasks) |
| Optimistic edit visible | next frame (< 16 ms) |
| Round trip to server acknowledgement | < 100 ms typical on LAN |
| Remote change appearing on another device | < 500 ms |
| Scroll, drag, pan | 60 fps with 500 Board cards or 2,000 Gantt bars |
| Transferred JS+CSS on first load (gzip) | < 250 KB; fonts < 120 KB |
| Memory with the stress profile | < 150 MB in the tab |
| Go server memory | < 100 MB idle with the real data set |

A build is **not releasable** if the warm-start, view-switch or palette budgets are missed (see 9 for how they are measured).

## 2. Loading strategy

1. **First byte:** Go serves `index.html` from an in-memory precompressed (gzip) copy, with `Cache-Control: no-cache` and an `ETag`. It contains `<link rel="modulepreload">` for every JS module the first view needs, injected by Go at start-up from the embedded file list, so the browser fetches them in parallel with no import waterfall.
2. **Assets:** there is no build step, so no hashed file names. Instead the Go server appends `?v=<version>-<commit>` to every asset URL it injects into `index.html` (and the JS modules' own imports are rewritten the same way at start-up when they are loaded into memory), and serves assets with `Cache-Control: public, max-age=31536000, immutable`. A new release changes the query string, which busts the cache.
3. **Cache first, network second:** on start, the app reads IndexedDB, loads all entities into memory, paints the last route, then connects the stream with `since = savedRev`. The user sees their work before any network call completes.
4. **Bootstrap only when needed:** first sign-in on a browser, `reset`, or schema change. It is streamed as NDJSON so the progress bar moves and the first views can render as soon as their entities arrive (04 section 4).
5. **Whole data set in memory** (ADR-0003): all Tasks including completed ones, all comments, so any view, filter or search is a local computation with no round trips.
6. **Lazy, small things only:** Task activity rows, automation run history, the Trash list, Storage page data, and attachment bytes.
7. **Preloading other views:** after first paint, `requestIdleCallback` imports the remaining view modules (Board, List, Gantt, Calendar, Admin) so switching never waits for code. Google's Picker script loads only when its modal opens.
8. **No layout shift:** skeletons only for lazy parts. Cached data is never replaced with a skeleton.
9. **Compression:** gzip (stdlib has no brotli). Static assets and `index.html` are compressed once at start-up and served from memory with `Content-Encoding: gzip` when accepted. The bootstrap and delta responses are compressed on the fly with `compress/gzip` at level 5 using a pooled writer. SSE is not compressed (proxy buffering issues).
10. **HTTP/2:** terminated by Nginx Proxy Manager. The Go server speaks HTTP/1.1; the number of requests per view is already small.

## 3. Rendering strategy

- **Keyed DOM patching** (`fill(parent, items, keyFn, renderFn)`), never innerHTML rebuilds of lists (07 section 4).
- **One store, derived indexes:** the store maintains indexes updated incrementally on each delta: tasks by project/section, by assignee, by parent, by due date; children map; blockers map; search index. Views read from indexes, not by scanning 15,000 rows.
- **Batching:** deltas and optimistic overlays are applied in one animation frame; views re-render once per frame at most (`requestAnimationFrame` scheduler with dirty flags per view).
- **Virtualisation:** Board columns beyond 100 cards, List beyond 300 rows, Gantt always (viewport plus overscan).
- **Animation costs:** only `transform` and `opacity`; `will-change` set only during a drag or transition; heights measured once per transition.
- **Event delegation:** one listener per view for clicks, keys, and drags (not one per card).
- **Images and icons:** inline SVG sprite; avatars are initials on coloured circles (no image fetches).
- **Fonts:** `font-display: swap`, `woff2`, only the weights used (Inter 400/500/600, Oswald 500/600), preloaded.

## 4. Server performance

- SQLite in WAL mode, `synchronous=NORMAL`, `busy_timeout=5000`, one writer (a `sync.Mutex` around write transactions), many readers; prepared statements cached.
- Indexes in [`03-data-model.md`](03-data-model.md); `EXPLAIN QUERY PLAN` checked for the bootstrap and delta queries in tests (no full scans of `tasks` for delta).
- **Bootstrap** queries stream rows straight from SQLite to the gzip writer in chunks of 500 rows; no whole-data buffering.
- **Delta building** takes `changes` rows since `rev`, groups by entity, loads current rows by primary key in batches, and filters by visibility using in-memory per-User access sets (Project membership map rebuilt on membership changes).
- **Hub:** one goroutine fans out commit notifications to subscribers through buffered channels; a slow subscriber is dropped (and reconnects) rather than blocking others.
- **Visibility sets:** `map[userID]map[projectID]struct{}` for "can see Project", rebuilt incrementally when `projects`, `project_collaborators` change.
- Commands are small transactions, typically under 5 ms.
- Go GC is fine at this size; no tuning needed. `GOMEMLIMIT` is set from the container memory when a limit exists.

## 5. PWA

### Manifest (`/manifest.webmanifest`)

```json
{
  "name": "BAsana", "short_name": "BAsana",
  "description": "Captain projects and tasks",
  "start_url": "/?source=pwa", "scope": "/", "display": "standalone",
  "orientation": "any",
  "background_color": "#161514", "theme_color": "#161514",
  "icons": [
    {"src":"/img/icon-192.png","sizes":"192x192","type":"image/png"},
    {"src":"/img/icon-512.png","sizes":"512x512","type":"image/png"},
    {"src":"/img/icon-maskable-512.png","sizes":"512x512","type":"image/png","purpose":"maskable"}
  ],
  "shortcuts": [
    {"name":"My Tasks","url":"/my-tasks"},
    {"name":"New task","url":"/?new=task"}
  ]
}
```

`index.html` also sets `<meta name="theme-color">`, `apple-mobile-web-app-capable`, `apple-touch-icon` (`icon-180.png`), `viewport-fit=cover`, and uses `env(safe-area-inset-*)` padding.

### Installability

Requires HTTPS (served via Nginx Proxy Manager on the LAN/VPN hostname with a certificate; on plain HTTP the app works fully but cannot be installed, apart from `localhost`). The Settings page shows an Install button when `beforeinstallprompt` fires, and iOS guidance ("Share → Add to Home Screen") otherwise.

### Service worker (`/sw.js`, served with `Cache-Control: no-cache`, scope `/`)

- **Precache** the app shell (HTML, JS modules, CSS, fonts, icons) at install, named cache `basana-shell-<version>-<commit>`; delete old shell caches on activate; `skipWaiting` is **not** automatic: a new version waits and the app shows a small toast "Update ready. Reload" (reloading never loses data; it is one tab).
- **Navigation requests:** network-first with the cached `index.html` as fallback **only when the network fails** (offline). A 401 from the network is passed through to the signed-out page.
- **Never cache** `/api/*`, `/sso*`, `/ct/*`, `/google/*`, `/files/*`, or any POST. IndexedDB is the only data cache.
- **Offline:** the app opens from the shell and IndexedDB and is **read-only** (banner). Commands fail immediately with a clear toast.
- **Updates:** the shell version is the server version string; the SW compares `GET /api/version` once a day and on each start.
- No push notifications (notifications go via the bell and Captain's Tools).
- Background sync is not used.

### Mobile specifics

- Pull to refresh is disabled (`overscroll-behavior: none`); the live stream already keeps data current.
- Foreground resume: on `visibilitychange` to visible, reconnect the stream with `since` and catch up; a "Back online" blip, no reload.
- Long-press drag, bottom tab bar and full-screen task sheet as in 07.
- Prevent zoom on input focus (font-size ≥ 16 px on inputs on mobile).
- Status bar colour matches `--bg`.

## 6. IndexedDB details

- Database `basana-<userId>`, version = protocol `schema`. Stores per entity plus `meta`.
- Writes after each delta in one transaction (04 section 8). Reads at start in one transaction per store using `getAll`.
- If IndexedDB is unavailable or errors, fall back to memory only and bootstrap each load; show nothing alarming (a note in Settings → About).
- **Encryption at rest:** the user said local security is implied by hardware and layout and must not block. v0.1.0 stores the cache **unencrypted** in IndexedDB. A documented later option is WebCrypto encryption with a non-extractable key in IndexedDB (not a real secret store, only obfuscation), deferred.
- Storage persistence: call `navigator.storage.persist()` after install so the browser does not evict the cache.

## 7. Network resilience

- Stream reconnect with backoff 1, 2, 4, 8 up to 15 s, resets after a good message.
- Commands retried automatically **only** on network failure before a response (safe thanks to `cid`), up to 3 times over 10 s, then fail with a toast.
- A small connection dot in the top bar: green (live), amber (reconnecting), grey (offline).
- Large payload guards: `resync`/`reset` per 04 section 7.

## 8. What not to do (performance guard rails)

- No synchronous layout reads inside loops (measure first, write second).
- No per-card `ResizeObserver` or `IntersectionObserver` instances beyond virtualisation needs.
- No `JSON.parse` of the whole bootstrap in one go; parse line by line.
- No polling from the browser (the stream is the only live channel).
- No third-party scripts except Google's Picker when Google is enabled.
- No console logging of data in production.

## 9. Measuring

A small built-in **performance HUD** (Settings → About → "Show performance overlay", off by default) shows: warm-start time, bootstrap duration, delta apply time, last view switch time, store sizes, stream latency. Marks use `performance.mark/measure` with names `bs:start`, `bs:cache-loaded`, `bs:first-paint`, `bs:live`, `view:<name>`.

A script `tests/perf/` (Node-free: a Go test harness plus a documented manual Chrome DevTools procedure, see [`15-testing.md`](15-testing.md)) seeds the stress profile and records the server-side numbers (bootstrap time and bytes, delta build time with 100 subscribers, command throughput). Client-side numbers are recorded manually with the HUD during release verification and written into the release notes.
