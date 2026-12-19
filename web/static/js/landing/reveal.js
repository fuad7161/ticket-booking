// Scroll reveals. One shared feel for the whole page: short rise + fade,
// expo ease, staggered when several items enter together. Each plays once.
export function initReveals(gsap, ScrollTrigger) {
  const items = gsap.utils.toArray("[data-reveal]").filter((el) => !el.closest("[data-hero-root]"));
  ScrollTrigger.batch(items, {
    start: "top 88%",
    once: true,
    interval: 0.08,
    batchMax: 6,
    onEnter: (batch) =>
      gsap.fromTo(
        batch,
        { opacity: 0, y: 28 },
        { opacity: 1, y: 0, duration: 1.1, ease: "expo.out", stagger: 0.09, overwrite: true, clearProps: "transform" },
      ),
  });

  // Visual frames open from a rounded inset (clip-path), then settle.
  gsap.utils.toArray("[data-reveal-clip]").forEach((el) => {
    gsap.fromTo(
      el,
      { opacity: 0, clipPath: "inset(8% 6% 8% 6% round 2rem)", scale: 0.98 },
      {
        opacity: 1,
        clipPath: "inset(0% 0% 0% 0% round 2rem)",
        scale: 1,
        duration: 1.4,
        ease: "expo.out",
        clearProps: "clipPath,transform",
        scrollTrigger: { trigger: el, start: "top 85%", once: true },
      },
    );
  });
}

// Subtle depth inside visuals: [data-parallax="0..1"] drifts up to ~40px
// across its section. Desktop only; phones get no parallax.
export function initParallax(gsap, ScrollTrigger) {
  const mm = gsap.matchMedia();
  mm.add("(min-width: 1024px)", () => {
    gsap.utils.toArray("[data-parallax]").forEach((el) => {
      const amount = (parseFloat(el.dataset.parallax) || 0) * 40;
      gsap.fromTo(
        el,
        { y: amount },
        {
          y: -amount,
          ease: "none",
          scrollTrigger: { trigger: el.parentElement, start: "top bottom", end: "bottom top", scrub: true },
        },
      );
    });
  });
}

// Numbers count up once when they enter.
export function initCounters(gsap, ScrollTrigger) {
  gsap.utils.toArray("[data-count]").forEach((el) => {
    const end = parseInt(el.dataset.count, 10);
    if (!end) return;
    const state = { v: 0 };
    el.textContent = "0";
    ScrollTrigger.create({
      trigger: el,
      start: "top 90%",
      once: true,
      onEnter: () =>
        gsap.to(state, {
          v: end,
          duration: 1.6,
          ease: "power3.out",
          onUpdate: () => {
            el.textContent = String(Math.round(state.v));
          },
        }),
    });
  });
}
