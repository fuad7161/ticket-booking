// Homepage motion entry point. Each concern lives in its own module and
// gets only what it needs. GSAP, ScrollTrigger and Lenis are loaded as
// classic deferred scripts before this module (see landing/page.templ).
import { initSmoothScroll, initAnchors } from "./smooth-scroll.js";
import { initHeader } from "./header.js";
import { initHero, showHeroFinal } from "./hero.js";
import { initReveals, initParallax, initCounters } from "./reveal.js";
import { initShowcase } from "./showcase.js";
import { initHow } from "./how.js";
import { initStories } from "./stories.js";
import { initSpotlight, initLoopPausing } from "./interactions.js";

const root = document.documentElement;
const gsap = window.gsap;
const ScrollTrigger = window.ScrollTrigger;
const reduce = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
const motion = Boolean(gsap && ScrollTrigger) && !reduce;

if (gsap && ScrollTrigger) gsap.registerPlugin(ScrollTrigger);
if (!motion) root.classList.remove("motion");

const lenis = motion && window.Lenis ? initSmoothScroll(gsap, ScrollTrigger) : null;

initAnchors(lenis);
initHeader(lenis);
initLoopPausing();
initSpotlight();
initStories();
initShowcase(gsap && ScrollTrigger ? { gsap, ScrollTrigger } : null);
initHow(motion ? { gsap, ScrollTrigger } : null);

if (motion) {
  initHero(gsap);
  initReveals(gsap, ScrollTrigger);
  initParallax(gsap, ScrollTrigger);
  initCounters(gsap, ScrollTrigger);
  // Fonts change line heights; re-measure once they're in.
  if (document.fonts && document.fonts.ready) document.fonts.ready.then(() => ScrollTrigger.refresh());
} else {
  showHeroFinal();
}
