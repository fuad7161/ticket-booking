// Horizontal "who it's for" row: native scroll-snap (great on touch), plus
// previous / next buttons and a thin progress bar for mouse users.
export function initStories() {
  const root = document.querySelector("[data-stories]");
  if (!root) return;
  const track = root.querySelector("[data-stories-track]");
  const prev = root.querySelector("[data-stories-prev]");
  const next = root.querySelector("[data-stories-next]");
  const bar = root.querySelector("[data-stories-progress]");
  if (!track) return;

  const step = () => {
    const card = track.querySelector(".story-card");
    const gap = parseFloat(getComputedStyle(track).columnGap) || 16;
    return card ? card.getBoundingClientRect().width + gap : track.clientWidth * 0.8;
  };
  const behavior = window.matchMedia("(prefers-reduced-motion: reduce)").matches ? "auto" : "smooth";
  prev && prev.addEventListener("click", () => track.scrollBy({ left: -step(), behavior }));
  next && next.addEventListener("click", () => track.scrollBy({ left: step(), behavior }));

  let ticking = false;
  function update() {
    ticking = false;
    const max = track.scrollWidth - track.clientWidth;
    const p = max > 0 ? track.scrollLeft / max : 1;
    if (prev) prev.disabled = track.scrollLeft <= 2;
    if (next) next.disabled = track.scrollLeft >= max - 2;
    if (bar) bar.style.transform = `scaleX(${0.2 + 0.8 * p})`;
  }
  track.addEventListener(
    "scroll",
    () => {
      if (!ticking) {
        ticking = true;
        requestAnimationFrame(update);
      }
    },
    { passive: true },
  );
  window.addEventListener("resize", update, { passive: true });
  update();
}
