// Remeberall service worker (served from the site root, so its scope is the whole app).
//
// - The static app shell (HTML, JS, CSS, icons) is precached in a cache named after the release, so every
//   release starts a fresh cache and the old ones are deleted when the new worker activates.
// - Pages and shell files are network-first: online you always get the current files; offline, the cached copy
//   (or offline.html when nothing is cached yet).
// - Data is never cached here: /api, downloads (/files), sign-in and Google calls go straight to the network.
//   Remeberall keeps its own working copy of the data in IndexedDB (docs/12), which Sign out deletes.

const VERSION = '__BASANA_VERSION__'; // filled in by the server from Version in version.go plus the files' hash (static.go)
const CACHE = 'basana-shell-' + VERSION;
const SHELL = __BASANA_SHELL__; // the app's static files, listed by the server
const OFFLINE = '/offline.html';
const NEVER = /^\/(api|files|google|sso|ct|login|logout|healthz)(\/|$)/;

self.addEventListener('install', e => {
  // One failed file (for example a session that expired mid-install) must not stop the rest being cached.
  e.waitUntil(caches.open(CACHE)
    .then(c => Promise.allSettled(SHELL.map(u => c.add(new Request(u, { cache: 'reload', credentials: 'same-origin' })))))
    .then(() => self.skipWaiting()));
});

self.addEventListener('activate', e => {
  e.waitUntil(caches.keys()
    .then(ks => Promise.all(ks.filter(k => k.startsWith('basana-') && k !== CACHE).map(k => caches.delete(k))))
    .then(() => self.clients.claim()));
});

self.addEventListener('fetch', e => {
  const r = e.request, u = new URL(r.url);
  if (r.method !== 'GET' || u.origin !== location.origin) return;
  if (NEVER.test(u.pathname)) return; // network only, never cached

  if (r.mode === 'navigate') {
    // Every page of the app is the same shell (client-side routing), cached under '/'. Only a real 200 HTML
    // shell is stored: the sign-in page (401) and errors never are.
    e.respondWith(fetch(r).then(res => {
      if (res.ok && (res.headers.get('Content-Type') || '').startsWith('text/html')) {
        const copy = res.clone();
        caches.open(CACHE).then(c => c.put('/', copy));
      }
      return res;
    }).catch(async () => (await caches.match('/')) || (await caches.match(OFFLINE)) || Response.error()));
    return;
  }

  if (!SHELL.includes(u.pathname)) return; // anything else: plain network, not cached
  e.respondWith(fetch(r).then(res => {
    if (res.ok) {
      const copy = res.clone();
      caches.open(CACHE).then(c => c.put(u.pathname, copy));
    }
    return res;
  }).catch(async () => (await caches.match(u.pathname)) || Response.error()));
});
