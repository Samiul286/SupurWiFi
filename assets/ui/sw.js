// Dashboard service worker: makes the dashboard an installable app and opens it even when the
// router is briefly unreachable. App files are network-first with a cached fallback (the router
// is on the LAN, so fresh files win). The API is never cached: it is live router data.
const CACHE = 'bago-dash-v41';
const SHELL = ['/', '/app.css', '/app.js', '/fas.css', '/fas.js', '/i18n.js', '/i18n/bn.js', '/print-land.css', '/print-port.css', '/manifest.json',
  '/fonts/cairo-latin-400.woff2', '/fonts/cairo-latin-700.woff2', '/fonts/hind-siliguri-bengali-400.woff2', '/fonts/hind-siliguri-bengali-700.woff2', '/icons/icon-192.png', '/icons/icon-512.png', '/icons/favicon.png'];

self.addEventListener('install', (e) => {
  e.waitUntil(caches.open(CACHE).then((c) => c.addAll(SHELL)).then(() => self.skipWaiting()));
});
self.addEventListener('activate', (e) => {
  e.waitUntil(caches.keys().then((keys) => Promise.all(keys.filter((k) => k !== CACHE).map((k) => caches.delete(k)))).then(() => self.clients.claim()));
});
self.addEventListener('fetch', (e) => {
  const url = new URL(e.request.url);
  if (e.request.method !== 'GET' || url.origin !== location.origin) return;
  if (url.pathname.startsWith('/admin/api/') || url.pathname === '/bago-ca.crt' || url.pathname === '/fas-config.json') return; // live data, never cached
  const key = e.request.mode === 'navigate' ? '/' : url.pathname;
  e.respondWith(fetch(e.request).then((res) => {
    if (res.ok) { const copy = res.clone(); caches.open(CACHE).then((c) => c.put(key, copy)); }
    return res;
  }).catch(() => caches.match(key).then((hit) => hit || Response.error())));
});
