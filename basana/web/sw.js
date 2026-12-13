// BAsana service worker: the app shell works offline (read-only). Data is never cached here; it lives in IndexedDB (docs/12).
const CACHE = 'basana-shell-v1';
const SHELL = ['/', '/css/app.css', '/js/main.js', '/img/logo-dark.png', '/img/icon-192.png'];
self.addEventListener('install', e => { e.waitUntil(caches.open(CACHE).then(c => c.addAll(SHELL)).then(() => self.skipWaiting())); });
self.addEventListener('activate', e => { e.waitUntil(caches.keys().then(ks => Promise.all(ks.filter(k => k !== CACHE).map(k => caches.delete(k)))).then(() => self.clients.claim())); });
self.addEventListener('fetch', e => {
  const r = e.request, u = new URL(r.url);
  if (r.method !== 'GET' || u.origin !== location.origin) return;
  if (/^\/(api|files|google|sso|ct)(\/|$)/.test(u.pathname)) return; // never cache data, downloads or auth
  e.respondWith(fetch(r).then(res => { if (res.ok) { const c = res.clone(); caches.open(CACHE).then(k => k.put(r.mode === 'navigate' ? '/' : r, c)); } return res; })
    .catch(() => caches.match(r.mode === 'navigate' ? '/' : r).then(m => m || Response.error())));
});
