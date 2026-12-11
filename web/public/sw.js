const CACHE = "carrel-web-v1";

self.addEventListener("install", (event) => {
  self.skipWaiting();
  event.waitUntil(
    caches.open(CACHE).then((c) => c.addAll(["/", "/index.html", "/manifest.json"])).catch(() => {})
  );
});

self.addEventListener("activate", (event) => {
  event.waitUntil(
    caches.keys().then((keys) => Promise.all(keys.filter((k) => k !== CACHE).map((k) => caches.delete(k))))
      .then(() => self.clients.claim())
  );
});

self.addEventListener("fetch", (event) => {
  const req = event.request;
  if (req.method !== "GET") return;
  const url = new URL(req.url);
  if (url.origin !== self.location.origin || url.pathname === "/ws") return;
  event.respondWith(
    fetch(req)
      .then((res) => {
        if (res && res.ok && res.type === "basic" && !url.pathname.startsWith("/assets/")) {
          const copy = res.clone();
          caches.open(CACHE).then((c) => c.put(req, copy)).catch(() => {});
        }
        return res;
      })
      .catch(async () => {
        const cached = await caches.match(req);
        if (cached) return cached;
        if (req.mode === "navigate") {
          const fallback = await caches.match("/index.html");
          if (fallback) return fallback;
        }
        return Response.error();
      })
  );
});

self.addEventListener("push", (event) => {
  let alert = {};
  try {
    alert = event.data ? event.data.json() : {};
  } catch {}
  const options = alert.prompt ? alert.prompt.options : [];
  const shown = options.length > 2 ? [options[0], options[options.length - 1]] : options;
  event.waitUntil(
    self.registration.showNotification(alert.title || "Carrel", {
      body: alert.body || "",
      tag: (alert.hostId || self.location.origin) + ":" + (alert.sessionId || alert.id || "carrel"),
      renotify: true,
      icon: "/icon-192-dark.png",
      data: {
        id: alert.sessionId || alert.id,
        hostId: alert.hostId,
        epoch: alert.serverEpoch,
        runId: alert.runId,
        fp: alert.prompt ? alert.prompt.fp : "",
      },
      actions: shown.map((o) => ({
        action: o.key,
        title: o.label.length > 24 ? o.label.slice(0, 23) + "…" : o.label,
      })),
    })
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
  const hash = "#" + params.toString();
  const url = new URL("/" + hash, self.location.origin).href;
  event.waitUntil(
    self.clients.matchAll({ type: "window", includeUncontrolled: true }).then(async (open) => {
      for (const client of open) {
        if (new URL(client.url).origin === self.location.origin) {
          await client.focus();
          if (typeof client.postMessage === "function") {
            client.postMessage({ type: "carrel-open", hash });
            return;
          }
          return client.navigate(url);
        }
      }
      return self.clients.openWindow(url);
    })
  );
});
