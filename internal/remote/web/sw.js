// Carrel's service worker: it shows push alerts, and opens the agent when
// one is tapped. An alert's buttons answer the agent's menu: the page opens
// and answers, only while the agent still shows that menu.

self.addEventListener("install", () => self.skipWaiting());
self.addEventListener("activate", (event) => event.waitUntil(self.clients.claim()));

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
          return client.navigate(url);
        }
      }
      return self.clients.openWindow(url);
    })(),
  );
});
