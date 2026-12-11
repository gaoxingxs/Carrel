// Carrel's service worker: it shows push alerts, and opens the agent when
// one is tapped. An alert's buttons answer the agent's menu: the page opens
// and answers, only while the agent still shows that menu.

const SHELL_CACHE = "carrel-shell-v3";
const SHELL_FILES = [
  "/",
  "/index.html",
  "/style.css",
  "/xterm.css",
  "/manifest.json",
  "/icon.png",
  "/icon-dark.png",
  "/icon-192.png",
  "/icon-192-dark.png",
  "/icon-512.png",
  "/icon-512-dark.png",
  "/apple-touch-icon.png",
  "/apple-touch-icon-dark.png",
  "/dom.js",
  "/app.js",
  "/client.js",
  "/crypto.js",
  "/detail.js",
  "/device-scan.js",
  "/devices.js",
  "/md.js",
  "/noise.js",
  "/notification.js",
  "/push.js",
  "/qr.js",
  "/session-client.js",
  "/status.js",
  "/submission.js",
  "/terminal-viewport.js",
  "/view-state.js",
  "/words.js",
  "/xterm.js",
];

self.addEventListener("install", (event) => {
  self.skipWaiting();
  if (typeof caches !== "undefined") {
    event.waitUntil(caches.open(SHELL_CACHE).then((c) => c.addAll(SHELL_FILES)).catch(() => {}));
  }
});

self.addEventListener("activate", (event) => {
  event.waitUntil((async () => {
    if (typeof caches !== "undefined") {
      const keys = await caches.keys();
      await Promise.all(keys.filter((k) => k !== SHELL_CACHE).map((k) => caches.delete(k)));
    }
    await self.clients.claim();
  })());
});

self.addEventListener("fetch", (event) => {
  if (typeof caches === "undefined") return;
  const req = event.request;
  if (req.method !== "GET") return;
  const url = new URL(req.url);
  if (url.origin !== self.location.origin || url.pathname === "/ws") return;
  event.respondWith((async () => {
    try {
      const res = await fetch(req);
      if (res && res.ok && res.type === "basic") {
        const copy = res.clone();
        caches.open(SHELL_CACHE).then((c) => c.put(req, copy)).catch(() => {});
      }
      return res;
    } catch {
      const cached = await caches.match(req);
      if (cached) return cached;
      if (req.mode === "navigate") {
        const fallback = await caches.match("/index.html");
        if (fallback) return fallback;
      }
      return Response.error();
    }
  })());
});

self.addEventListener("push", (event) => {
  let alert = {};
  try {
    alert = event.data ? event.data.json() : {};
  } catch {}
  const options = alert.prompt ? alert.prompt.options : [];
  // Two buttons at most: the first choice and the last, as Yes and No.
  const shown = options.length > 2 ? [options[0], options[options.length - 1]] : options;
  event.waitUntil(
    self.registration.showNotification(alert.title || "Carrel", {
      body: alert.body || "",
      tag: (alert.hostId || self.location.origin) + ":" + (alert.sessionId || alert.id || "carrel"),
      renotify: true,
      icon: "icon-192.png",
      data: { id: alert.sessionId || alert.id, hostId: alert.hostId, epoch: alert.serverEpoch, runId: alert.runId, fp: alert.prompt ? alert.prompt.fp : "" },
      actions: shown.map((o) => ({ action: o.key, title: o.label.length > 24 ? o.label.slice(0, 23) + "…" : o.label })),
    }),
  );
});

self.addEventListener("notificationclick", (event) => {
  event.notification.close();
  const { id, fp, hostId, epoch, runId } = event.notification.data || {};
  const params = new URLSearchParams();
  if (id) params.set("a", id);
  if (hostId) params.set("h", hostId);
  if (epoch) params.set("epoch", epoch);
  if (runId) params.set("run", runId);
  if (event.action && fp) {
    params.set("key", event.action);
    params.set("fp", fp);
  }
  const url = new URL("/#" + params.toString(), self.location.origin).href;
  event.waitUntil(
    (async () => {
      const open = await self.clients.matchAll({ type: "window", includeUncontrolled: true });
      for (const client of open) {
        if (new URL(client.url).origin === self.location.origin) {
          await client.focus();
          if (typeof client.postMessage === "function") {
            client.postMessage({ type: "carrel-open", hash: "#" + params.toString() });
            return;
          }
          return client.navigate(url);
        }
      }
      return self.clients.openWindow(url);
    })(),
  );
});
