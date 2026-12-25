// A friendlier way to choose a date or a time. Every date and time field gets
// a button that opens a sheet: a month to tap, or hours and minutes. The field
// itself stays in the page and keeps the value, so forms, HTMX and browsers
// without this script work as before.
//
// data-free="2026-01-02 2026-01-05": only these days can be chosen.
// data-text="Another date": the button always says this.
// data-after="from": not before the day in the field with this id.
(function () {
  if (!window.HTMLDialogElement || !HTMLDialogElement.prototype.showModal) return;
  var bangla = document.documentElement.lang === "bn";
  var locale = bangla ? "bn-BD" : "en-GB";
  var FIELDS = 'input[type="date"], input[type="time"]';
  // Short enough for a seventh of a phone, as in internal/i18n/dates.go.
  var WEEKDAYS = bangla ? ["রবি", "সোম", "মঙ্গল", "বুধ", "বৃহঃ", "শুক্র", "শনি"] : ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];
  var MINUTES = [0, 5, 10, 15, 20, 25, 30, 35, 40, 45, 50, 55];

  function el(tag, cls, text) {
    var e = document.createElement(tag);
    if (cls) e.className = cls;
    if (text !== undefined) e.textContent = text;
    if (tag === "button") e.type = "button";
    return e;
  }
  function two(n) { return (n < 10 ? "0" : "") + n; }
  function num(n) { return n.toLocaleString(locale, { useGrouping: false }); }

  // ---------- Dates: "2026-01-02", counted in UTC so no clock change matters ----------
  function parse(s) { var p = s.split("-"); return new Date(Date.UTC(+p[0], p[1] - 1, +p[2])); }
  function iso(d) { return d.toISOString().slice(0, 10); }
  function add(s, days) { var d = parse(s); d.setUTCDate(d.getUTCDate() + days); return iso(d); }
  function write(s, options) {
    options.timeZone = "UTC";
    return new Intl.DateTimeFormat(locale, options).format(parse(s));
  }
  function localToday() { var d = new Date(); return d.getFullYear() + "-" + two(d.getMonth() + 1) + "-" + two(d.getDate()); }
  function today(input) { return input.dataset.today || localToday(); }

  // ---------- Times: "18:30" as minutes ----------
  function clock(h, m) {
    var t = num(h % 12 || 12) + ":" + (m < 10 ? num(0) : "") + num(m);
    if (!bangla) return t + (h < 12 ? " AM" : " PM");
    // The same parts of the day as internal/i18n/dates.go.
    var part = h < 4 || h >= 20 ? "রাত" : h < 6 ? "ভোর" : h < 12 ? "সকাল" : h < 15 ? "দুপুর" : h < 18 ? "বিকেল" : "সন্ধ্যা";
    return part + " " + t;
  }

  function shown(input) {
    if (!input.value) return input.type === "date" ? say("Choose a day") : say("Set time");
    if (input.type === "time") {
      var p = input.value.split(":");
      return clock(+p[0], +p[1]);
    }
    var now = today(input);
    var day = write(input.value, { day: "numeric", month: "short" });
    if (input.value === now) return say("Today") + ", " + day;
    if (input.value === add(now, 1)) return say("Tomorrow") + ", " + day;
    return write(input.value, { weekday: "short", day: "numeric", month: "short" });
  }

  function fieldName(input) {
    return input.getAttribute("aria-label") || (input.labels && input.labels[0] ? input.labels[0].textContent.trim() : "");
  }

  // ---------- The button in place of the field ----------
  function refresh(input) {
    var b = input.nextElementSibling;
    if (!b || !b.matches("[data-pick]")) return;
    var text = shown(input);
    b.textContent = input.dataset.text || text;
    b.classList.toggle("is-empty", !input.value);
    b.setAttribute("aria-label", fieldName(input) + ": " + text);
  }
  function setUp() {
    document.querySelectorAll(FIELDS).forEach(function (input) {
      if (!input.matches(".pick-field")) {
        var b = el("button", input.className + " pick-button pick-" + input.type);
        b.dataset.pick = "";
        b.setAttribute("aria-haspopup", "dialog");
        input.className = "pick-field";
        input.tabIndex = -1;
        input.setAttribute("aria-hidden", "true");
        input.after(b);
      }
      refresh(input);
    });
  }
  setUp();
  document.addEventListener("htmx:afterSettle", setUp);
  // "input" comes from the sheet, tests and browsers; "pick:refresh" from scripts.
  ["input", "change", "pick:refresh"].forEach(function (name) {
    document.addEventListener(name, function (e) { if (e.target.matches && e.target.matches(FIELDS)) refresh(e.target); });
  });
  document.addEventListener("click", function (e) {
    var b = e.target.closest("[data-pick]");
    if (b) open(b.previousElementSibling);
  });
  // A tap on the label goes to the field, which can't be seen.
  document.addEventListener("focusin", function (e) {
    if (e.target.matches(".pick-field")) e.target.nextElementSibling.focus();
  });

  // ---------- The sheet ----------
  function open(input) {
    var box = el("dialog", "pick-sheet");
    var head = el("div", "pick-head");
    var title = el("h2", "pick-title", fieldName(input));
    title.id = "pick-title";
    box.setAttribute("aria-labelledby", title.id);
    var close = el("button", "pick-close", "×");
    close.setAttribute("aria-label", say("Close"));
    close.addEventListener("click", function () { box.close(); });
    head.append(title, close);
    box.append(head);

    function choose(value) {
      box.close();
      if (input.value === value) return;
      input.value = value;
      input.dispatchEvent(new Event("input", { bubbles: true }));
      input.dispatchEvent(new Event("change", { bubbles: true }));
    }
    (input.type === "date" ? month : hours)(input, box, choose);

    box.addEventListener("click", function (e) { if (e.target === box) box.close(); }); // beside the sheet
    box.addEventListener("close", function () {
      box.remove();
      var b = input.nextElementSibling;
      if (b && b.isConnected) b.focus();
    });
    document.body.append(box);
    box.showModal();
    var on = box.querySelector("[data-first]");
    if (on) on.focus();
  }

  function footer(input, box, choose, done) {
    var row = el("div", "pick-foot");
    if (!input.required && input.value) {
      var clear = el("button", "btn-secondary", say("Clear"));
      clear.addEventListener("click", function () { choose(""); });
      row.append(clear);
    }
    if (done) row.append(done);
    if (row.children.length) box.append(row);
  }

  function month(input, box, choose) {
    var free = input.dataset.free !== undefined ? input.dataset.free.split(" ") : null;
    var now = today(input), min = input.min, max = input.max;
    var after = input.dataset.after && document.getElementById(input.dataset.after);
    if (after && after.value > min) min = after.value;
    var can = function (d) { return (!min || d >= min) && (!max || d <= max) && (!free || free.indexOf(d) >= 0); };
    var focus = input.value || (after && after.value) || (min && min > now ? min : now);

    if (!free) {
      var quick = el("div", "pick-quick");
      [[say("Today"), now], [say("Tomorrow"), add(now, 1)], [say("In a week"), add(now, 7)]].forEach(function (q) {
        if (!can(q[1])) return;
        var b = el("button", "choice", q[0]);
        b.addEventListener("click", function () { choose(q[1]); });
        quick.append(b);
      });
      if (quick.children.length) box.append(quick);
    }

    var bar = el("div", "pick-bar");
    var prev = el("button", "pick-step", "‹"), next = el("button", "pick-step", "›"), name = el("p", "pick-month");
    prev.setAttribute("aria-label", say("Month before"));
    next.setAttribute("aria-label", say("Next month"));
    name.setAttribute("aria-live", "polite");
    bar.append(prev, name, next);
    var grid = el("div", "pick-days");
    box.append(bar, grid);

    function step(n) {
      var d = parse(focus.slice(0, 8) + "01");
      d.setUTCMonth(d.getUTCMonth() + n);
      return iso(d);
    }
    function draw(keep) {
      var first = focus.slice(0, 8) + "01", key = focus.slice(0, 7);
      name.textContent = write(first, { month: "long", year: "numeric" });
      prev.disabled = !!min && key <= min.slice(0, 7);
      next.disabled = !!max && key >= max.slice(0, 7);
      grid.textContent = "";
      for (var w = 0; w < 7; w++) {
        var h = el("span", "pick-weekday", WEEKDAYS[w]);
        h.setAttribute("aria-hidden", "true");
        grid.append(h);
      }
      for (var i = parse(first).getUTCDay(); i > 0; i--) grid.append(el("span"));
      for (var d = first; d.slice(0, 7) === key; d = add(d, 1)) {
        var b = el("button", "pick-day", num(parse(d).getUTCDate()));
        b.dataset.day = d;
        b.setAttribute("aria-label", write(d, { weekday: "long", day: "numeric", month: "long", year: "numeric" }));
        b.disabled = !can(d);
        b.tabIndex = d === focus ? 0 : -1;
        if (free && !b.disabled) b.classList.add("is-free");
        if (d === now) b.classList.add("is-today");
        if (d === input.value) { b.classList.add("is-on"); b.setAttribute("aria-pressed", "true"); }
        if (d === focus) b.dataset.first = "";
        grid.append(b);
      }
      var on = grid.querySelector("[data-first]:not(:disabled)") || grid.querySelector(".pick-day:not(:disabled)");
      if (on) { on.tabIndex = 0; if (keep) on.focus(); }
    }
    prev.addEventListener("click", function () { focus = step(-1); draw(); });
    next.addEventListener("click", function () { focus = step(1); draw(); });
    grid.addEventListener("click", function (e) {
      var b = e.target.closest(".pick-day");
      if (b) choose(b.dataset.day);
    });
    grid.addEventListener("keydown", function (e) {
      var by = { ArrowLeft: -1, ArrowRight: 1, ArrowUp: -7, ArrowDown: 7 }[e.key];
      var from = e.target.dataset.day;
      if (!by || !from) return;
      e.preventDefault();
      // The next day that can be chosen, at most a year away.
      for (var d = add(from, by), i = 0; i < 366; i++, d = add(d, by)) {
        if (can(d)) { focus = d; draw(true); return; }
      }
    });
    draw();
    if (free) box.append(el("p", "pick-note", say("Days with a dot have free times.")));
    footer(input, box, choose);
  }

  function hours(input, box, choose) {
    var p = (input.value || "09:00").split(":");
    var h = +p[0], m = +p[1];
    var big = el("p", "pick-clock");
    big.setAttribute("aria-live", "polite");
    var half = el("div", "pick-half"), hourGrid = el("div", "pick-hours"), minuteGrid = el("div", "pick-minutes");
    var buttons = [];
    function button(parent, cls, text, label, isOn, tap) {
      var b = el("button", cls, text);
      b.setAttribute("aria-label", label);
      b.addEventListener("click", function () { tap(); show(); });
      buttons.push([b, isOn]);
      parent.append(b);
    }
    ["AM", "PM"].forEach(function (text, i) {
      button(half, "choice", text, text, function () { return (h >= 12) === (i === 1); }, function () { h = h % 12 + i * 12; });
    });
    [12, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11].forEach(function (n) {
      button(hourGrid, "time", num(n), say("Hour") + " " + num(n), function () { return h % 12 === n % 12; }, function () { h = n % 12 + (h >= 12 ? 12 : 0); });
    });
    // A time typed before, such as 10:07, keeps its place.
    MINUTES.concat(MINUTES.indexOf(m) < 0 ? [m] : []).sort(function (a, b) { return a - b; }).forEach(function (n) {
      button(minuteGrid, "time", ":" + (n < 10 ? num(0) : "") + num(n), say("Minute") + " " + num(n), function () { return m === n; }, function () { m = n; });
    });
    function show() {
      big.textContent = clock(h, m);
      buttons.forEach(function (x) {
        var on = x[1]();
        x[0].classList.toggle("is-on", on);
        x[0].setAttribute("aria-pressed", on);
      });
    }
    show();
    box.append(big, half, el("p", "part", say("Hour")), hourGrid, el("p", "part", say("Minute")), minuteGrid);
    var done = el("button", "btn-primary", say("Done"));
    done.dataset.first = "";
    done.addEventListener("click", function () { choose(two(h) + ":" + two(m)); });
    footer(input, box, choose, done);
  }
})();
