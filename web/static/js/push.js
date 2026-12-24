// "Get updates on this phone": turns web push on or off for one page. Hidden
// where the browser can't do it.
(function () {
  var OWNER = "/account/push";

  function isOn(url) {
    try { return localStorage.getItem("push:" + url) === "1"; } catch (e) { return false; }
  }
  function remember(url, yes) { // one browser can follow several bookings
    try { yes ? localStorage.setItem("push:" + url, "1") : localStorage.removeItem("push:" + url); } catch (e) { /* private mode */ }
  }
  function send(url, sub, stop) {
    var j = sub.toJSON();
    var form = new URLSearchParams({ endpoint: j.endpoint, p256dh: j.keys.p256dh, auth: j.keys.auth });
    if (stop) form.set("stop", "1");
    return fetch(url, { method: "POST", body: form, credentials: "same-origin" }).then(function (res) {
      if (!res.ok || res.redirected) throw new Error("refused");
    });
  }
  function current() {
    return navigator.serviceWorker.getRegistration("/").then(function (reg) {
      return reg && reg.pushManager.getSubscription();
    });
  }

  // The owner's side, on every page with a log out button. Logging out turns
  // notifications off here first: the phone may be shared.
  if (isOn(OWNER) && "serviceWorker" in navigator) {
    document.querySelectorAll('form[action="/logout"]').forEach(function (logout) {
      logout.addEventListener("submit", function (e) {
        if (!isOn(OWNER)) return;
        e.preventDefault();
        var leave = function () { remember(OWNER, false); HTMLFormElement.prototype.submit.call(logout); };
        var wait = new Promise(function (done) { setTimeout(done, 3000); });
        Promise.race([current().then(function (sub) { return sub && send(OWNER, sub, true); }), wait]).then(leave, leave);
      });
    });
    // A password change makes the server forget every browser, so one that is
    // on signs up again.
    if (/^\/(account|dashboard\/news)$/.test(location.pathname) && window.Notification && Notification.permission === "granted") {
      current().then(function (sub) { return sub && send(OWNER, sub, false); }).catch(function () {});
    }
  }

  var box = document.querySelector("[data-push]");
  if (!box) return;
  var button = box.querySelector("[data-push-button]");
  var note = box.querySelector("[data-push-note]");
  var section = box.closest("[data-push-section]");
  var url = box.dataset.url;

  function reveal() {
    box.hidden = false;
    if (section) section.hidden = false;
  }

  if (!("serviceWorker" in navigator) || !("PushManager" in window) || !("Notification" in window)) {
    var iphone = /iPhone|iPad/.test(navigator.userAgent) || (navigator.platform === "MacIntel" && navigator.maxTouchPoints > 1);
    if (iphone && !navigator.standalone) {
      button.hidden = true;
      note.textContent = say("To get updates on an iPhone, tap Share, then Add to Home Screen, and open this page from there.");
      reveal();
    }
    return;
  }

  // The service worker shows notifications in the language used last. It can't
  // read cookies, so the language is left in the cache for it.
  if (window.caches) {
    caches.open("settings").then(function (c) {
      return c.put("/language", new Response(document.documentElement.lang));
    }).catch(function () { /* English then */ });
  }

  function show() { button.textContent = isOn(url) ? button.dataset.on : button.dataset.off; }

  function bytes(s) {
    var raw = atob(s.replace(/-/g, "+").replace(/_/g, "/"));
    return Uint8Array.from(raw, function (c) { return c.charCodeAt(0); });
  }
  function subscribe(reg) {
    var options = { userVisibleOnly: true, applicationServerKey: bytes(box.dataset.key) };
    return reg.pushManager.subscribe(options).catch(function (err) {
      // Subscribed before with an older key: start again.
      return reg.pushManager.getSubscription().then(function (old) {
        if (!old) throw err;
        return old.unsubscribe().then(function () { return reg.pushManager.subscribe(options); });
      });
    });
  }

  button.addEventListener("click", function () {
    var stop = isOn(url);
    button.disabled = true;
    note.textContent = "";
    (stop ? Promise.resolve("granted") : Notification.requestPermission()).then(function (answer) {
      if (answer !== "granted") {
        note.textContent = say("Notifications are blocked for this site. Allow them in your browser's settings first.");
        return;
      }
      return navigator.serviceWorker.register("/sw.js").then(function () {
        return navigator.serviceWorker.ready;
      }).then(function (reg) {
        // The browser's subscription stays: other bookings may use it too.
        return stop ? reg.pushManager.getSubscription() : subscribe(reg);
      }).then(function (sub) {
        return sub && send(url, sub, stop);
      }).then(function () {
        remember(url, !stop);
        note.textContent = stop ? say("Turned off.") : say("Done. You'll get updates here.");
      });
    }).catch(function () {
      note.textContent = say("That didn't work. Please try again.");
    }).then(function () {
      button.disabled = false;
      show();
    });
  });

  show();
  reveal();
})();
