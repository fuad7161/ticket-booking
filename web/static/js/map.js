// The exact spot of a business, chosen on a map ("Business details").
// Leaflet and the map are loaded only when an owner opens it: the pictures
// come from OpenStreetMap, which is free for light use only.
(function () {
  var field = document.querySelector("[data-map]");
  var box = document.getElementById("map-box");
  if (!field || !box || !box.showModal) return; // the map link does the same
  var pin = document.getElementById("map_pin");
  var link = document.getElementById("map_link");
  var get = function (name) { return box.querySelector("[data-map-" + name + "]"); };
  var note = get("note"), use = get("use"), here = get("here");
  var CLOSE = 16; // from here on streets have names
  var map = null, files = null, drawn = false;

  function show() {
    var state = !pin.value ? "none" : pin.value === field.dataset.saved ? "saved" : "new";
    field.querySelectorAll("[data-pin]").forEach(function (at) {
      at.hidden = at.dataset.pin !== state && !(at.dataset.pin === "some" && pin.value);
    });
  }
  field.hidden = false;
  show();

  function load() {
    files = files || Promise.all([
      add("link", { rel: "stylesheet", href: "/static/css/leaflet.css" }),
      add("script", { src: "/static/js/leaflet.js" })
    ]).catch(function (e) { files = null; throw e; });
    return files;
  }
  function add(tag, attrs) {
    return new Promise(function (done, failed) {
      var el = Object.assign(document.createElement(tag), attrs);
      el.onload = done;
      el.onerror = function () { el.remove(); failed(new Error(tag)); };
      document.head.append(el);
    });
  }

  function make() {
    var still = matchMedia("(prefers-reduced-motion: reduce)").matches;
    map = L.map(get("view"), { zoomControl: false, zoomAnimation: !still, fadeAnimation: !still, inertia: !still });
    L.control.zoom({ position: "topright", zoomInTitle: say("Zoom in"), zoomOutTitle: say("Zoom out") }).addTo(map);
    map.attributionControl.setPrefix(false);
    L.tileLayer("https://tile.openstreetmap.org/{z}/{x}/{y}.png", {
      maxZoom: 19,
      attribution: '© <a href="https://www.openstreetmap.org/copyright" target="_blank" rel="noopener">OpenStreetMap</a>'
    }).on("tileload", function () {
      if (!drawn) { drawn = true; check(); }
    }).on("tileerror", function () {
      if (!drawn) note.textContent = say("The map can't load. Check your internet connection and try again.");
    }).addTo(map);
    map.on("moveend", check);
  }

  // Far out, the pin could be streets away from the door.
  function check() {
    var near = map.getZoom() >= CLOSE;
    use.disabled = !near || !drawn;
    if (drawn) note.textContent = near ? "" : say("Zoom in until you see your street.");
  }

  function open() {
    note.textContent = say("Loading the map…");
    box.showModal();
    load().then(function () {
      if (!box.open) return;
      if (!map) make();
      map.invalidateSize();
      var at = (pin.value || field.dataset.start).split(",").map(Number);
      if (at.length === 2) map.setView(at, pin.value ? 18 : 7, { animate: false });
      else map.setView([20, 0], 2, { animate: false });
    }).catch(function () {
      note.textContent = say("The map can't load. Check your internet connection and try again.");
    });
  }

  field.querySelector("[data-map-open]").addEventListener("click", open);
  field.querySelector("[data-map-remove]").addEventListener("click", function () {
    pin.value = "";
    show();
    field.querySelector("[data-map-open]").focus();
  });
  get("close").addEventListener("click", function () { box.close(); });

  use.addEventListener("click", function () {
    var at = map.getCenter().wrap();
    pin.value = Number(at.lat.toFixed(6)) + "," + Number(at.lng.toFixed(6));
    link.value = ""; // only one of the two counts
    show();
    box.close();
  });
  link.addEventListener("change", function () {
    if (link.value.trim()) { pin.value = ""; show(); }
  });

  if (!navigator.geolocation) return;
  here.hidden = false;
  here.addEventListener("click", function () {
    if (!map) return;
    here.disabled = true;
    note.textContent = say("Finding you…");
    navigator.geolocation.getCurrentPosition(function (found) {
      here.disabled = false;
      map.setView([found.coords.latitude, found.coords.longitude], 18, { animate: false });
      note.textContent = found.coords.accuracy > 100
        ? say("This is only roughly where you are. Move the map to your door.")
        : say("Move the map a little if the pin isn't on your door.");
    }, function (problem) {
      here.disabled = false;
      note.textContent = problem.code === 1
        ? say("Your browser didn't share your location. Allow it in the browser's settings, or move the map.")
        : say("We couldn't find you. Move the map instead.");
    }, { enableHighAccuracy: true, timeout: 15000, maximumAge: 60000 });
  });
})();
