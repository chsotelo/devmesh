// Applies the theme the user chose before the page is painted, so there is no flash.
// A classic script (not a module) on purpose: modules run after the first paint.
(function () {
  var theme = null;
  try {
    theme = window.localStorage.getItem("dm-theme");
  } catch (err) {
    // Storage can be blocked: the system's theme is used.
  }
  if (theme === "light" || theme === "dark") {
    document.documentElement.dataset.theme = theme;
  }
})();
