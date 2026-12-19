// Header: gains a surface once the page scrolls, hides while reading
// down, returns on the way up. Mobile menu with Escape / outside-click
// close. Current-section dot on desktop links.
export function initHeader(lenis) {
  const header = document.querySelector("[data-header]");
  if (!header) return;
  const btn = header.querySelector("[data-menu-btn]");
  const menu = header.querySelector("[data-menu]");
  let lastY = window.scrollY;
  let ticking = false;
  let open = false;

  function update() {
    ticking = false;
    const y = window.scrollY;
    header.classList.toggle("is-scrolled", y > 8);
    const goingDown = y > lastY + 2;
    const goingUp = y < lastY - 2;
    if (!open && goingDown && y > 480) header.classList.add("is-hidden");
    else if (goingUp || y < 480) header.classList.remove("is-hidden");
    lastY = y;
  }
  window.addEventListener(
    "scroll",
    () => {
      if (!ticking) {
        ticking = true;
        requestAnimationFrame(update);
      }
    },
    { passive: true },
  );
  update();

  // Keyboard users tabbing into a hidden header bring it back.
  header.addEventListener("focusin", () => header.classList.remove("is-hidden"));

  function setOpen(next) {
    open = next;
    header.classList.toggle("is-open", open);
    btn.setAttribute("aria-expanded", String(open));
    if (open) header.classList.remove("is-hidden");
  }
  if (btn && menu) {
    btn.addEventListener("click", () => setOpen(!open));
    menu.addEventListener("click", (e) => {
      if (e.target.closest("a")) setOpen(false);
    });
    document.addEventListener("keydown", (e) => {
      if (e.key === "Escape" && open) {
        setOpen(false);
        btn.focus();
      }
    });
    document.addEventListener("click", (e) => {
      if (open && !header.contains(e.target)) setOpen(false);
    });
    window.matchMedia("(min-width: 768px)").addEventListener("change", (e) => {
      if (e.matches) setOpen(false);
    });
  }

  // Current section indicator.
  const links = new Map();
  header.querySelectorAll("[data-nav-link]").forEach((a) => links.set(a.dataset.navLink, a));
  if (!links.size || !("IntersectionObserver" in window)) return;
  const io = new IntersectionObserver(
    (entries) => {
      entries.forEach((entry) => {
        const link = links.get(entry.target.id);
        if (link && entry.isIntersecting) {
          links.forEach((l) => l.classList.remove("is-current"));
          link.classList.add("is-current");
        } else if (link && !entry.isIntersecting) {
          link.classList.remove("is-current");
        }
      });
    },
    { rootMargin: "-45% 0px -50% 0px" },
  );
  links.forEach((_, id) => {
    const section = document.getElementById(id);
    if (section) io.observe(section);
  });
}
