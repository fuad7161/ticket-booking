// Owner pages. Everything here is an extra: the forms work without it.
(function () {
  // Suggest the booking link while the name is typed, until it is edited.
  var name = document.querySelector("[data-link-from]");
  var link = document.querySelector("[data-link]");
  if (name && link) {
    var own = link.value !== "";
    var check = function () { link.dispatchEvent(new Event("link:changed")); }; // asks the server
    var slug = function (s) {
      return s.toLowerCase().replace(/['’.]/g, "").replace(/[^a-z0-9]+/g, "-").replace(/^-+/, "").slice(0, 50).replace(/-+$/, "");
    };
    name.addEventListener("input", function () {
      if (!own) { link.value = slug(name.value); check(); }
    });
    link.addEventListener("input", function () { own = link.value !== ""; });
    document.addEventListener("click", function (e) { // a free link instead of a taken one
      var use = e.target.closest("[data-use-link]");
      if (!use) return;
      link.value = use.dataset.useLink;
      own = true;
      check();
      link.focus();
    });
  }

  // The preview of the customer's page follows the form.
  var shown = document.querySelectorAll("[data-show]");
  if (shown.length) {
    var follow = function () {
      shown.forEach(function (at) {
        var field = at.dataset.show && document.getElementById(at.dataset.show);
        if (!field) return;
        var text = field.options ? field.options[field.selectedIndex].text : field.value.trim();
        at.classList.toggle("is-empty", !text);
        at.textContent = text ? (at.dataset.before || "") + text : at.dataset.empty;
      });
    };
    ["input", "change", "click"].forEach(function (what) {
      document.addEventListener(what, function () { setTimeout(follow, 0); });
    });
    follow();
  }

  // A logo is sent as soon as it is chosen. Photos are made small first: they
  // are big, and this also turns them upright. Whatever this browser can't
  // open goes as it is, and the server says what is wrong.
  document.addEventListener("change", function (e) {
    var input = e.target;
    if (!input.matches("[data-logo]") || !input.files.length) return;
    var file = input.files[0];
    var send = function () { input.form.requestSubmit(); };
    if (!window.createImageBitmap || !window.DataTransfer) { send(); return; }
    createImageBitmap(file).then(function (picture) {
      var by = Math.min(1, 1024 / Math.max(picture.width, picture.height));
      var canvas = document.createElement("canvas");
      canvas.width = Math.max(1, Math.round(picture.width * by));
      canvas.height = Math.max(1, Math.round(picture.height * by));
      var draw = canvas.getContext("2d");
      draw.imageSmoothingQuality = "high";
      draw.drawImage(picture, 0, 0, canvas.width, canvas.height);
      return new Promise(function (done) {
        canvas.toBlob(done, file.type === "image/jpeg" ? "image/jpeg" : "image/png", 0.92);
      });
    }).then(function (small) {
      if (!small) return;
      var files = new DataTransfer();
      files.items.add(new File([small], "logo", { type: small.type }));
      input.files = files.files;
    }).catch(function () {}).then(send);
  });

  // What is missing on "Business details": its tab opens, then go to the field.
  document.addEventListener("click", function (e) {
    var go = e.target.closest("[data-go]");
    var field = go && go.dataset.go && document.getElementById(go.dataset.go);
    if (field) setTimeout(function () { field.scrollIntoView({ block: "center" }); field.focus(); }, 0);
  });

  // The calendar is drawn again after every switch: what was open stays open.
  document.addEventListener("htmx:configRequest", function (e) {
    var open = document.querySelectorAll("#calendar details[open][data-key]");
    if (!open.length || !e.detail.path.startsWith("/calendar") || e.detail.verb === "get") return;
    e.detail.parameters.set("open", Array.prototype.map.call(open, function (d) { return d.dataset.key; }).join(","));
  });

  // Start with the place that has the browser's timezone.
  var zone = document.querySelector("[data-detect-zone]");
  if (zone) {
    var old = { "Asia/Calcutta": "Asia/Kolkata", "Asia/Katmandu": "Asia/Kathmandu", "Asia/Dacca": "Asia/Dhaka", "Australia/Melbourne": "Australia/Sydney" };
    var tz = Intl.DateTimeFormat().resolvedOptions().timeZone;
    tz = old[tz] || tz;
    for (var i = 0; i < zone.options.length; i++) {
      if (zone.options[i].value === tz) zone.selectedIndex = i;
    }
  }

  document.querySelectorAll("[data-copy]").forEach(function (button) {
    if (!navigator.clipboard) return; // stays hidden
    button.hidden = false;
    var text = button.querySelector("[data-copy-text]");
    var before = text.textContent;
    button.addEventListener("click", function () {
      navigator.clipboard.writeText(button.dataset.copy).then(
        function () { text.textContent = say("Copied"); },
        function () { text.textContent = say("Couldn't copy"); }
      ).then(function () {
        setTimeout(function () { text.textContent = before; }, 2500);
      });
    });
  });

  // Open hours: copy the first open day's times to every open day.
  var copyDays = document.querySelector("[data-copy-days]");
  if (copyDays) {
    copyDays.hidden = false;
    copyDays.addEventListener("click", function () {
      var open = Array.prototype.filter.call(document.querySelectorAll("[data-day]"), function (d) {
        return d.querySelector("input[type=checkbox]").checked;
      });
      if (!open.length) return;
      var from = open[0].querySelectorAll("input[type=time]");
      open.slice(1).forEach(function (d) {
        d.querySelectorAll("input[type=time]").forEach(function (input, i) { input.value = from[i].value; input.dispatchEvent(new Event("pick:refresh", { bubbles: true })); });
      });
    });
  }

  // Session times: one more line.
  var addSession = document.querySelector("[data-add-session]");
  if (addSession) {
    addSession.hidden = false;
    addSession.addEventListener("click", function () {
      var list = document.querySelector("[data-sessions]");
      var row = list.lastElementChild.cloneNode(true);
      row.querySelector("input").value = "";
      list.appendChild(row);
      row.querySelector("input").dispatchEvent(new Event("pick:refresh", { bubbles: true }));
      row.querySelector("select").focus();
    });
  }

  var print = document.querySelector("[data-print]");
  if (print) {
    print.hidden = false;
    print.addEventListener("click", function () { window.print(); });
  }

  // "Remind" opens WhatsApp or SMS; this also ticks it off here.
  document.addEventListener("click", function (e) {
    var link = e.target.closest("[data-remind]");
    if (!link || !window.htmx) return;
    var tick = link;
    if ("remindOther" in link.dataset) {
      tick = link.parentElement.querySelector("[data-remind]:not([data-remind-other])");
    }
    // After the link has opened: the answer replaces the button.
    setTimeout(function () { htmx.ajax("POST", link.dataset.remind, { target: tick, swap: "outerHTML" }); }, 0);
  });

  // Check in by scanning the customer's QR code, where the browser can.
  var scan = document.querySelector("[data-scan]");
  if (scan && "BarcodeDetector" in window && navigator.mediaDevices) {
    BarcodeDetector.getSupportedFormats().then(function (formats) {
      if (formats.indexOf("qr_code") < 0) return;
      var view = document.querySelector("[data-scan-view]");
      var video = view.querySelector("video");
      var code = document.getElementById("code");
      var stream = null;
      var stop = function () {
        if (stream) stream.getTracks().forEach(function (t) { t.stop(); });
        stream = null;
        view.hidden = true;
        scan.textContent = say("Scan");
      };
      scan.hidden = false;
      scan.addEventListener("click", function () {
        if (stream) { stop(); return; }
        navigator.mediaDevices.getUserMedia({ video: { facingMode: "environment" } }).then(function (s) {
          stream = s;
          video.srcObject = s;
          view.hidden = false;
          scan.textContent = say("Stop");
          return video.play();
        }).then(function () {
          var detector = new BarcodeDetector({ formats: ["qr_code"] });
          var look = function () {
            if (!stream) return;
            detector.detect(video).then(function (found) {
              if (!stream) return;
              // Only our own codes: 8 letters and numbers.
              if (found.length && /^[2-9A-HJ-NP-Z]{8}$/.test(found[0].rawValue)) {
                code.value = found[0].rawValue;
                stop();
                code.form.requestSubmit();
                return;
              }
              setTimeout(look, 200);
            }, function () { setTimeout(look, 500); });
          };
          look();
        }).catch(stop);
      });
    });
  }

  // Say which business a form is about: another one may be open in this
  // browser since. Before other listeners, so HTMX sends it too.
  var business = document.querySelector("[data-business]");
  if (business) {
    document.addEventListener("submit", function (e) {
      var form = e.target;
      if (form.method !== "post" || form.querySelector("[name=open_business]")) return;
      var input = document.createElement("input");
      input.type = "hidden";
      input.name = "open_business";
      input.value = business.dataset.business;
      form.appendChild(input);
    }, true);
  }

  // One tap, one request.
  document.addEventListener("submit", function (e) {
    if (!e.target.matches("form[data-once]")) return;
    var button = e.target.querySelector("button[type=submit]");
    if (button) button.disabled = true;
  });
  window.addEventListener("pageshow", function (e) {
    if (e.persisted) location.reload(); // logged out since, or a disabled button
  });
})();
