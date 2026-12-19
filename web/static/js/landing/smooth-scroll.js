// Lenis smooth scrolling, driven by GSAP's ticker so ScrollTrigger and
// Lenis read the same frame. Touch devices keep native scrolling (Lenis
// does not smooth touch by default), and reduced motion never gets here.
export function initSmoothScroll(gsap, ScrollTrigger) {
  const lenis = new window.Lenis({
    lerp: 0.12, // responsive, not floaty
    wheelMultiplier: 1,
    smoothWheel: true,
    autoRaf: false,
  });
  lenis.on("scroll", ScrollTrigger.update);
  gsap.ticker.add((time) => lenis.raf(time * 1000));
  gsap.ticker.lagSmoothing(0);
  return lenis;
}

// In-page links: scroll smoothly, keep the URL hash in sync and move
// keyboard focus to the target section. The landing offset comes from CSS
// scroll-padding-top, which both Lenis and the browser apply.
export function initAnchors(lenis) {
  document.addEventListener("click", (e) => {
    if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    const link = e.target.closest('a[href^="#"]');
    if (!link) return;
    const hash = link.getAttribute("href");
    if (hash.length < 2) return;
    const target = document.getElementById(decodeURIComponent(hash.slice(1)));
    if (!target) return;

    e.preventDefault();
    if (lenis) {
      // #main (logo, skip link) means "back to the top".
      if (hash === "#main") lenis.scrollTo(0);
      else lenis.scrollTo(target);
    } else {
      target.scrollIntoView({ block: "start" });
    }
    history.pushState(null, "", hash);
    if (!target.hasAttribute("tabindex")) target.setAttribute("tabindex", "-1");
    target.focus({ preventScroll: true });
  });

  // Arriving with a hash (e.g. /#features): land below the fixed header.
  if (location.hash && lenis) {
    const target = document.getElementById(decodeURIComponent(location.hash.slice(1)));
    if (target) window.addEventListener("load", () => lenis.scrollTo(target, { immediate: true }), { once: true });
  }
}
