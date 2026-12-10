// Small page helpers; everything else is server-rendered with htmx.
(function () {
  // On a phone the project tabs scroll sideways: bring the current one into view.
  var tab = document.querySelector('nav[aria-label="Project"] [aria-current="page"]');
  if (tab && tab.scrollIntoView) tab.scrollIntoView({ block: "nearest", inline: "center" });
})();
