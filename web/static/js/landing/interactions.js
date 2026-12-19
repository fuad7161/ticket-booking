// Small interaction helpers shared by several sections.

// Pointer-following spotlight on feature cards (CSS reads --mx / --my).
export function initSpotlight() {
  if (!window.matchMedia("(hover: hover) and (pointer: fine)").matches) return;
  document.querySelectorAll("[data-spotlight]").forEach((card) => {
    let frame = 0;
    let x = 0;
    let y = 0;
    card.addEventListener(
      "pointermove",
      (e) => {
        const r = card.getBoundingClientRect();
        x = e.clientX - r.left;
        y = e.clientY - r.top;
        if (frame) return;
        frame = requestAnimationFrame(() => {
          frame = 0;
          card.style.setProperty("--mx", `${x}px`);
          card.style.setProperty("--my", `${y}px`);
        });
      },
      { passive: true },
    );
  });
}

// CSS loops (floats, aurora, marquee) only run while their section is on
// screen: [data-loop] gets .is-paused when it scrolls out of view.
export function initLoopPausing() {
  const els = document.querySelectorAll("[data-loop]");
  if (!els.length || !("IntersectionObserver" in window)) return;
  const io = new IntersectionObserver((entries) => {
    entries.forEach((e) => e.target.classList.toggle("is-paused", !e.isIntersecting));
  });
  els.forEach((el) => io.observe(el));
}
