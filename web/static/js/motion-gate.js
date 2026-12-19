// Runs before first paint. Adds html.motion only when the visitor has not
// asked for reduced motion; landing CSS pre-hides animated elements under
// that class. If the animation libraries never load, reveal everything.
(function () {
  var root = document.documentElement;
  if (window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches) return;
  root.classList.add("motion");
  window.addEventListener("load", function () {
    if (!window.gsap || !window.ScrollTrigger) root.classList.remove("motion");
  });
})();
