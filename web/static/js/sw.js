// Service worker: only shows notifications. Pages always come from the
// server, so nobody ever sees old times.
self.addEventListener("install", function () { self.skipWaiting(); });
self.addEventListener("activate", function (e) { e.waitUntil(self.clients.claim()); });

// The language of the pages, left here by push.js.
function language() {
  return caches.match("/language").then(function (r) { return r ? r.text() : "en"; }).catch(function () { return "en"; });
}

self.addEventListener("push", function (e) {
  var m = {};
  try { m = e.data.json(); } catch (err) { /* shown without details */ }
  e.waitUntil(language().then(function (lang) {
    var text = (lang === "bn" && m.bn) || m;
    return self.registration.showNotification(text.title || "Booking update", {
      body: text.body || "",
      lang: lang,
      tag: m.tag,
      renotify: !!m.tag,
      icon: "/static/icon-192.png",
      data: { url: m.url || "/" },
    });
  }));
});

self.addEventListener("notificationclick", function (e) {
  e.notification.close();
  var url = new URL(e.notification.data.url, self.location.origin);
  if (url.origin !== self.location.origin) return;
  e.waitUntil(self.clients.matchAll({ type: "window" }).then(function (list) {
    for (var i = 0; i < list.length; i++) {
      if (list[i].url === url.href) return list[i].focus();
    }
    return self.clients.openWindow(url.href);
  }));
});
