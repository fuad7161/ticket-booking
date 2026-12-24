// Customer pages. Everything here is an extra: booking, finding, moving and
// cancelling all work without it.
(function () {
  var KEY = "bookings:v1"; // [{slug, code, token, start}], newest first
  var MAX = 20;
  var KEEP_DAYS = 60;

  function load() {
    try {
      var list = JSON.parse(localStorage.getItem(KEY));
      if (!Array.isArray(list)) return [];
      var oldest = Date.now() / 1000 - KEEP_DAYS * 86400;
      return list.filter(function (b) {
        return b && b.slug && b.code && b.token && b.start > oldest;
      });
    } catch (e) {
      return [];
    }
  }

  // Returns false when the browser doesn't allow storage (private mode).
  function store(list) {
    try {
      localStorage.setItem(KEY, JSON.stringify(list.slice(0, MAX)));
      return true;
    } catch (e) {
      return false;
    }
  }

  // ---------- "Save to this phone" ----------
  var save = document.querySelector("[data-save-booking]");
  if (save) {
    var d = save.dataset;
    var entry = { slug: d.slug, code: d.code, token: d.token, start: Number(d.start) };
    var label = save.querySelector("[data-save-text]");
    var same = function (b) { return b.slug === entry.slug && b.code === entry.code; };
    var others = function () { return load().filter(function (b) { return !same(b); }); };
    var isSaved = function () { return load().some(same); };
    var show = function () {
      label.textContent = isSaved() ? say("Saved. Tap to remove") : say("Save to this phone");
    };

    // Right after booking it is saved once; a reload must not undo "remove".
    if ("auto" in d) {
      store([entry].concat(others()));
      history.replaceState(history.state, "", location.pathname);
    } else if (isSaved()) {
      store([entry].concat(others())); // the time or link may have changed
    }
    save.addEventListener("click", function () {
      store(isSaved() ? others() : [entry].concat(others()));
      show();
    });
    show();
    save.hidden = false;
  }

  // ---------- "My bookings" ----------
  var mine = document.getElementById("my-bookings");
  if (mine && window.htmx) {
    var tokens = load()
      .filter(function (b) { return b.slug === mine.dataset.slug; })
      .map(function (b) { return b.token; });
    if (tokens.length) {
      htmx.ajax("POST", mine.dataset.url, {
        target: "#my-bookings-list",
        swap: "innerHTML",
        values: { token: tokens },
      });
      mine.addEventListener("htmx:afterSwap", function () { mine.hidden = false; }, { once: true });
    }
  }

  // ---------- Day buttons ----------
  // Keep the chosen day in view: the row starts at the left after a reload.
  function showChosenDay() {
    var day = document.querySelector(".day.is-on");
    if (!day) return;
    var row = day.parentElement;
    row.scrollLeft = day.offsetLeft - (row.clientWidth - day.offsetWidth) / 2;
  }
  showChosenDay();
  document.addEventListener("htmx:afterSettle", showChosenDay);

  // ---------- Copy link ----------
  document.querySelectorAll("[data-copy]").forEach(function (button) {
    if (!navigator.clipboard) return; // stays hidden
    button.hidden = false;
    var text = button.querySelector("[data-copy-text]");
    var before = text.textContent;
    button.addEventListener("click", function () {
      navigator.clipboard.writeText(button.dataset.copy).then(
        function () { text.textContent = say("Copied"); },
        function () { text.textContent = say("Couldn't copy. Use the address bar"); }
      ).then(function () {
        setTimeout(function () { text.textContent = before; }, 2500);
      });
    });
  });

  // ---------- Forms ----------
  // Plain forms: one tap, one request. (HTMX forms use hx-disabled-elt.)
  document.addEventListener("submit", function (e) {
    if (!e.target.matches("form[data-once]")) return;
    var button = e.target.querySelector("button[type=submit]");
    if (button) button.disabled = true;
  });

  // Back button: some browsers bring back the old page as it was. A booking
  // form must be fresh (new key, current times) and buttons usable again.
  window.addEventListener("pageshow", function (e) {
    if (e.persisted && document.querySelector("form[data-fresh], form[data-once]")) location.reload();
  });
})();
