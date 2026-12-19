// Product showcase: one "current step" drives the phone screen, the step
// list (large screens) and the tabs (small screens). On large screens,
// scrolling through the steps sets it; everywhere, clicking does.
export function initShowcase(lib) {
  const root = document.querySelector("[data-showcase]");
  if (!root) return;
  const screens = [...root.querySelectorAll("[data-screen]")];
  const items = [...root.querySelectorAll("[data-step]")];
  const tabs = [...root.querySelectorAll("[data-step-tab]")];
  const panels = [...root.querySelectorAll("[data-step-panel]")];
  let current = 0;

  function set(i) {
    if (i === current || i < 0 || i >= screens.length) return;
    current = i;
    screens.forEach((el, n) => el.classList.toggle("is-active", n === i));
    items.forEach((el, n) => el.classList.toggle("is-active", n === i));
    tabs.forEach((el, n) => {
      el.setAttribute("aria-selected", String(n === i));
      el.tabIndex = n === i ? 0 : -1;
    });
    panels.forEach((el, n) => (el.hidden = n !== i));
  }

  tabs.forEach((tab, i) => {
    tab.tabIndex = i === 0 ? 0 : -1;
    tab.addEventListener("click", () => set(i));
    tab.addEventListener("keydown", (e) => {
      const dir = e.key === "ArrowRight" ? 1 : e.key === "ArrowLeft" ? -1 : 0;
      if (!dir) return;
      e.preventDefault();
      const next = (i + dir + tabs.length) % tabs.length;
      set(next);
      tabs[next].focus();
    });
  });
  items.forEach((item, i) => item.addEventListener("click", () => set(i)));

  if (!lib) return;
  const { gsap, ScrollTrigger } = lib;
  const mm = gsap.matchMedia();
  mm.add("(min-width: 1024px)", () => {
    items.forEach((item, i) =>
      ScrollTrigger.create({
        trigger: item,
        start: "top 60%",
        end: "bottom 60%",
        onToggle: (self) => self.isActive && set(i),
      }),
    );
  });
}
