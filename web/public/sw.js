// Only cache public fallback assets. Sessions, redirects and analytics always use the network.
const cacheName = "uzip-offline-v1";
self.addEventListener("install", event => {
  event.waitUntil(caches.open(cacheName).then(cache => cache.addAll(["/offline.html", "/link-192.png"])));
});

self.addEventListener("activate", event => {
  event.waitUntil((async () => {
    for (const key of await caches.keys()) {
      if (key.startsWith("uzip-offline-") && key !== cacheName) await caches.delete(key);
    }
    await self.clients.claim();
  })());
});

self.addEventListener("fetch", event => {
  const request = event.request;
  const url = new URL(request.url);
  if (request.method !== "GET" || url.origin !== self.location.origin) return;
  if (url.pathname === "/link-192.png") {
    event.respondWith(caches.match(request, { cacheName }).then(hit => hit || fetch(request)));
  } else if (request.mode === "navigate" && /^\/(links|analytics|notifications|activity|keys)?$/.test(url.pathname)) {
    event.respondWith(fetch(request).catch(() => caches.match("/offline.html", { cacheName })));
  }
});
