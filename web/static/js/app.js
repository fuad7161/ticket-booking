// say translates a text of the scripts. The Bangla ones are in bn.js, which
// is only on Bangla pages.
window.say = function (text) { return (window.BANGLA && window.BANGLA[text]) || text; };

// Global HTMX error handling: any failed request shows a short toast
// instead of failing silently.
(function () {
  var toast = document.getElementById("toast");
  var timer;

  function show(message) {
    if (!toast) return;
    toast.textContent = message;
    toast.hidden = false;
    clearTimeout(timer);
    timer = setTimeout(function () { toast.hidden = true; }, 5000);
  }

  document.addEventListener("htmx:responseError", function (e) {
    var xhr = e.detail.xhr;
    var text = (xhr && xhr.responseText || "").trim();
    // Server error messages are short plain text written for users.
    show(text && text.length < 200 ? text : say("Something went wrong. Please try again."));
  });

  document.addEventListener("htmx:sendError", function () {
    show(say("Can't reach the server. Check your internet connection and try again."));
  });
})();
