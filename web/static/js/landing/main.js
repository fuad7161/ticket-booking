// The homepage's one moving part: tap a time and a slip prints. Without this
// script the first slip is simply there.
const slip = document.querySelector("[data-slip]");
const times = document.querySelectorAll("[data-pick]");

times.forEach((button) => {
  button.addEventListener("click", () => {
    times.forEach((b) => b.setAttribute("aria-pressed", String(b === button)));
    slip.querySelector("[data-slip-time]").textContent = button.textContent.trim();
    slip.querySelector("[data-slip-code]").textContent = button.dataset.pick;
    // Start the animation again.
    slip.classList.remove("printing");
    void slip.offsetWidth;
    slip.classList.add("printing");
  });
});
