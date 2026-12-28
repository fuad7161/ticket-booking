// The kinds of business: a button shows only its group. Without this script
// there are no buttons and everything shows.
document.querySelectorAll("[data-types]").forEach(function (list) {
  var filters = list.querySelector("[data-filters]");
  var buttons = filters.querySelectorAll("[data-filter]");
  filters.hidden = false;
  buttons.forEach(function (button) {
    button.addEventListener("click", function () {
      var group = button.dataset.filter;
      buttons.forEach(function (b) { b.setAttribute("aria-pressed", String(b === button)); });
      list.querySelectorAll("[data-group]").forEach(function (item) {
        item.hidden = group !== "all" && item.dataset.group !== group;
      });
    });
  });
});
