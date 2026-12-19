// "How it works": the connector line fills with scroll and each step
// lights up as the line reaches it. Without motion, everything is lit.
export function initHow(lib) {
  const list = document.querySelector("[data-how]");
  if (!list) return;
  const steps = [...list.querySelectorAll("[data-how-step]")];
  const fill = list.querySelector("[data-how-fill]");
  if (!lib) {
    steps.forEach((s) => s.classList.add("is-active"));
    return;
  }
  const { gsap, ScrollTrigger } = lib;
  if (fill) {
    gsap.fromTo(
      fill,
      { scaleY: 0 },
      { scaleY: 1, ease: "none", scrollTrigger: { trigger: list, start: "top 62%", end: "bottom 62%", scrub: 0.4 } },
    );
  }
  steps.forEach((step) =>
    ScrollTrigger.create({
      trigger: step,
      start: "top 62%",
      onEnter: () => step.classList.add("is-active"),
      onLeaveBack: () => step.classList.remove("is-active"),
    }),
  );
}
