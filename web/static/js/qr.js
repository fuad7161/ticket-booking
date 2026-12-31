// The QR code as a picture to post or print, with the business's logo in it
// and what it is for below. It is drawn here and not on the server: the
// browser has the fonts, for Bangla too. Without this script the links give
// the plain code.
(function () {
  var card = document.querySelector("[data-qr]");
  if (!card || !window.Promise || !HTMLCanvasElement.prototype.toBlob) return;
  var code = card.querySelector("svg");
  var box = code.viewBox.baseVal;
  var mark = code.querySelector("[data-qr-logo]");
  var WIDTH = { small: 800, large: 2400 }; // pixels, about

  function color(name) { return getComputedStyle(document.documentElement).getPropertyValue("--color-" + name).trim(); }
  function font(size, weight) { return weight + " " + size + 'px "Anek Latin", "Anek Bangla", sans-serif'; }

  function picture(src) {
    return new Promise(function (done) {
      if (!mark) { done(null); return; }
      var img = new Image();
      img.onload = function () { done(img); };
      img.onerror = function () { done(null); }; // the code works without it
      img.src = src;
    });
  }

  // fit breaks a text into lines, smaller until it takes no more than most.
  function fit(draw, text, size, weight, width, most) {
    for (;; size *= 0.93) {
      draw.font = font(size, weight);
      var lines = [""];
      text.split(/\s+/).forEach(function (word) {
        var longer = (lines[lines.length - 1] + " " + word).trim();
        if (lines[lines.length - 1] && draw.measureText(longer).width > width) lines.push(word);
        else lines[lines.length - 1] = longer;
      });
      var fits = lines.every(function (l) { return draw.measureText(l).width <= width; });
      if ((fits && lines.length <= most) || size < 8) return { lines: lines, size: size, weight: weight };
    }
  }

  function paint(size, logo) {
    var dot = Math.round(WIDTH[size] / box.width); // whole pixels keep it sharp
    var w = dot * box.width;
    var canvas = document.createElement("canvas");
    var draw = canvas.getContext("2d");
    var text = card.dataset;
    var parts = [
      Object.assign(fit(draw, text.name, w * 0.085, 700, w * 0.88, 2), { color: color("ink-950"), after: 0.012 }),
      Object.assign(fit(draw, text.title, w * 0.062, 600, w * 0.88, 1), { color: color("brand-700"), after: 0.012 }),
      Object.assign(fit(draw, text.help, w * 0.04, 400, w * 0.88, 2), { color: color("ink-700"), after: 0.045 })
    ];
    var link = fit(draw, text.link, w * 0.05, 600, w * 0.88, 1);
    var band = w * 0.13;
    var height = w + band;
    parts.forEach(function (p) { height += p.lines.length * p.size * 1.25 + w * p.after; });
    canvas.width = w;
    canvas.height = Math.round(height); // this also resets the brush

    draw.fillStyle = "#fff";
    draw.fillRect(0, 0, w, canvas.height);
    draw.save();
    draw.scale(dot, dot);
    draw.translate(-box.x, -box.y);
    draw.fillStyle = "#000";
    draw.fill(new Path2D(code.querySelector("path").getAttribute("d")));
    if (logo) {
      var hole = code.querySelector("rect");
      var at = function (el, name) { return Number(el.getAttribute(name)); };
      draw.fillStyle = "#fff";
      draw.fillRect(at(hole, "x"), at(hole, "y"), at(hole, "width"), at(hole, "height"));
      var side = at(mark, "width");
      var by = side / Math.max(logo.naturalWidth, logo.naturalHeight);
      var lw = logo.naturalWidth * by, lh = logo.naturalHeight * by;
      draw.imageSmoothingQuality = "high";
      draw.drawImage(logo, at(mark, "x") + (side - lw) / 2, at(mark, "y") + (side - lh) / 2, lw, lh);
    }
    draw.restore();

    draw.textAlign = "center";
    draw.textBaseline = "middle";
    var y = w;
    parts.forEach(function (p) {
      draw.font = font(p.size, p.weight);
      draw.fillStyle = p.color;
      p.lines.forEach(function (line) {
        draw.fillText(line, w / 2, y + p.size * 0.625);
        y += p.size * 1.25;
      });
      y += w * p.after;
    });
    draw.fillStyle = color("brand-700");
    draw.fillRect(0, canvas.height - band, w, band);
    draw.fillStyle = "#fff";
    draw.font = font(link.size, link.weight);
    draw.fillText(link.lines[0], w / 2, canvas.height - band / 2);
    return new Promise(function (done, failed) {
      canvas.toBlob(function (b) { if (b) done(b); else failed(new Error("no picture")); }, "image/png");
    });
  }

  function save(blob, name) {
    var a = document.createElement("a");
    a.href = URL.createObjectURL(blob);
    a.download = name;
    document.body.append(a);
    a.click();
    a.remove();
    setTimeout(function () { URL.revokeObjectURL(a.href); }, 60000);
  }

  card.querySelectorAll("[data-qr-save]").forEach(function (link) {
    var busy = false;
    link.addEventListener("click", function (e) {
      e.preventDefault();
      if (busy) return;
      busy = true;
      var size = link.dataset.qrSave;
      var words = Object.values(card.dataset).join(" ");
      var fonts = [400, 600, 700].map(function (weight) { return document.fonts.load(font(40, weight), words); });
      Promise.all([
        picture(mark && (size === "large" ? mark.dataset.qrLogo : mark.getAttribute("href"))),
        Promise.all(fonts).catch(function () {}) // another font then
      ]).then(function (ready) { return paint(size, ready[0]); })
        .then(function (blob) { save(blob, link.dataset.qrName); })
        .catch(function () { location.href = link.href; }) // the plain code
        .then(function () { busy = false; });
    });
  });
})();
