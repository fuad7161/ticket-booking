// Hero entrance, in order: background, eyebrow, headline words, copy,
// buttons, product visual, floating cards. Then a short one-time demo:
// the customer books 10:00 on the phone and it lands in the provider's
// "Today" list. After that only the subtle CSS floats keep moving.
const EASE = "expo.out";

export function initHero(gsap) {
  const root = document.querySelector("[data-hero-root]");
  if (!root) return;
  const q = gsap.utils.selector(root);
  const fade = (from) => ({ opacity: 0, ...from });
  const to = (vars) => ({ opacity: 1, x: 0, y: 0, yPercent: 0, scale: 1, ...vars });

  const tl = gsap.timeline({ defaults: { ease: EASE } });
  tl.fromTo(q("[data-hero-bg]"), fade(), to({ duration: 1.8, ease: "power2.out", stagger: 0.2 }), 0)
    .fromTo(q('[data-hero="eyebrow"]'), fade({ y: 12 }), to({ duration: 1 }), 0.1)
    .fromTo(q(".hero-title .word-inner"), fade({ yPercent: 105 }), to({ duration: 1.15, stagger: 0.06 }), 0.2)
    .fromTo(q('[data-hero="sub"]'), fade({ y: 18 }), to({ duration: 1.1 }), 0.62)
    .fromTo(q('[data-hero="cta"] > *'), fade({ y: 14 }), to({ duration: 1, stagger: 0.08 }), 0.76)
    .fromTo(q('[data-hero="trust"]'), fade({ y: 10 }), to({ duration: 1 }), 0.92)
    .fromTo(q('[data-hero="dash"]'), fade({ y: 32, scale: 0.97 }), to({ duration: 1.5 }), 0.7)
    .fromTo(q('[data-hero="phone"]'), fade({ y: 48, scale: 0.94 }), to({ duration: 1.5 }), 0.82)
    .fromTo(q('[data-hero="card"]'), fade({ y: 18, scale: 0.92 }), to({ duration: 1.2, stagger: 0.16 }), 1.3);

  tl.add(bookingDemo(gsap, q), 2.3);
  initPointerDepth(gsap, root);
  initScrollDepth(gsap, root);
}

function bookingDemo(gsap, q) {
  const pick = q('[data-demo="pick"]')[0];
  const ring = q('[data-demo="ring"]')[0];
  const cta = q('[data-demo="cta"]')[0];
  const confirm = q('[data-demo="confirm"]')[0];
  const row = q('[data-demo="new-row"]')[0];
  const notify = q('[data-hero="notify"]')[0];
  const tl = gsap.timeline();
  if (!pick || !cta || !confirm) return tl;

  tl.call(() => pick.classList.add("is-picked"))
    .fromTo(ring, { opacity: 0.9, scale: 0.6 }, { opacity: 0, scale: 1.35, duration: 0.8, ease: "power2.out", immediateRender: false }, "<")
    .call(() => cta.classList.add("is-ready"), null, "+=0.15")
    .to(cta, { scale: 0.96, duration: 0.12, yoyo: true, repeat: 1, ease: "power1.inOut" }, "+=0.55")
    .call(() => confirm.classList.add("is-shown"))
    .fromTo(confirm, { yPercent: 100 }, { yPercent: 0, duration: 0.9, ease: EASE })
    .fromTo(row, { opacity: 0, x: -10 }, { opacity: 1, x: 0, duration: 0.8, ease: EASE }, "-=0.35")
    .fromTo(notify, { opacity: 0, y: -14, scale: 0.94 }, { opacity: 1, y: 0, scale: 1, duration: 1, ease: EASE }, "<+0.1");
  return tl;
}

// Desktop + fine pointer: the visual's layers follow the pointer at
// different depths (a few px), smoothed with quickTo.
function initPointerDepth(gsap, root) {
  const mm = gsap.matchMedia();
  mm.add("(min-width: 1024px) and (pointer: fine)", () => {
    const visual = root.querySelector("[data-hero-visual]");
    if (!visual) return;
    const layers = [...visual.querySelectorAll("[data-depth]")].map((el) => ({
      depth: parseFloat(el.dataset.depth) || 0,
      x: gsap.quickTo(el, "x", { duration: 1.2, ease: "power3.out" }),
      y: gsap.quickTo(el, "y", { duration: 1.2, ease: "power3.out" }),
    }));
    const onMove = (e) => {
      const nx = e.clientX / window.innerWidth - 0.5;
      const ny = e.clientY / window.innerHeight - 0.5;
      layers.forEach((l) => {
        l.x(nx * 14 * l.depth);
        l.y(ny * 10 * l.depth);
      });
    };
    root.addEventListener("pointermove", onMove, { passive: true });
    return () => root.removeEventListener("pointermove", onMove);
  });
}

// Desktop: as the hero scrolls away, layers drift at different speeds.
// Uses yPercent so it composes with the pointer's x/y.
function initScrollDepth(gsap, root) {
  const mm = gsap.matchMedia();
  mm.add("(min-width: 1024px)", () => {
    root.querySelectorAll("[data-scroll-speed]").forEach((el) => {
      const speed = parseFloat(el.dataset.scrollSpeed) || 0;
      gsap.to(el, {
        yPercent: -8 * speed,
        ease: "none",
        scrollTrigger: { trigger: root, start: "top top", end: "bottom top", scrub: true },
      });
    });
    const copy = root.querySelector("[data-hero-copy]");
    if (copy) {
      gsap.to(copy, {
        yPercent: 10,
        opacity: 0.2,
        ease: "none",
        scrollTrigger: { trigger: root, start: "top top", end: "bottom top", scrub: true },
      });
    }
  });
}

// Reduced motion / no GSAP: show the end of the demo as a still picture.
export function showHeroFinal() {
  const root = document.querySelector("[data-hero-root]");
  if (!root) return;
  const pick = root.querySelector('[data-demo="pick"]');
  const cta = root.querySelector('[data-demo="cta"]');
  if (pick) pick.classList.add("is-picked");
  if (cta) cta.classList.add("is-ready");
}
