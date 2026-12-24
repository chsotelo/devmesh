// Service worker. It does one thing: when the panel is opened (as an installed app, say) and
// its server is not running, it shows a page that says so instead of a browser error.
// Pages and data are never cached: what the panel shows always comes from the server.

const CACHE = "dm-ui-offline-v1";
const OFFLINE = "/static/offline.html";
const SHELL = [
  OFFLINE,
  "/static/css/tokens.css",
  "/static/css/base.css",
  "/static/css/components/card.css",
  "/static/css/pages/signin.css",
  "/static/icons/icon.svg",
];

self.addEventListener("install", (event) => {
  event.waitUntil(
    caches
      .open(CACHE)
      .then((cache) => cache.addAll(SHELL))
      .then(() => self.skipWaiting()),
  );
});

self.addEventListener("activate", (event) => {
  event.waitUntil(
    caches
      .keys()
      .then((names) => Promise.all(names.filter((name) => name !== CACHE).map((name) => caches.delete(name))))
      .then(() => self.clients.claim()),
  );
});

self.addEventListener("fetch", (event) => {
  const request = event.request;
  if (request.method !== "GET" || new URL(request.url).origin !== self.location.origin) {
    return;
  }
  if (request.mode === "navigate") {
    event.respondWith(fetch(request).catch(() => caches.match(OFFLINE)));
    return;
  }
  if (SHELL.includes(new URL(request.url).pathname)) {
    event.respondWith(fetch(request).catch(() => caches.match(request)));
  }
});
