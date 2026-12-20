// Small page helpers; everything else is server-rendered with htmx.
(function () {
  // On a phone the project tabs scroll sideways: bring the current one into view.
  var tab = document.querySelector('nav[aria-label="Project"] [aria-current="page"]');
  if (tab && tab.scrollIntoView) tab.scrollIntoView({ block: "nearest", inline: "center" });

  // Show/hide password. The button stays hidden without JavaScript.
  document.querySelectorAll("[data-reveal]").forEach(function (btn) {
    var input = btn.parentNode.querySelector("[data-password]");
    if (!input) return;
    btn.hidden = false;
    btn.addEventListener("click", function () {
      var show = input.type === "password";
      input.type = show ? "text" : "password";
      btn.setAttribute("aria-pressed", show ? "true" : "false");
      btn.setAttribute("aria-label", show ? "Hide password" : "Show password");
      input.focus();
    });
  });
})();
