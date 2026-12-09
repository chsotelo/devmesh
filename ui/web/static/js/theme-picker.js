// The theme choice in settings: automatic (follow the system), light or dark. theme.js applies
// the stored choice on every page before it is painted.

const KEY = "dm-theme";

function stored() {
  try {
    return window.localStorage.getItem(KEY);
  } catch {
    return null;
  }
}

function store(theme) {
  try {
    if (theme === "auto") {
      window.localStorage.removeItem(KEY);
    } else {
      window.localStorage.setItem(KEY, theme);
    }
  } catch {
    // Storage blocked: the choice lasts until the page is left.
  }
}

export function initThemePicker() {
  const picker = document.querySelector("[data-theme-picker]");
  if (!picker) {
    return;
  }
  const current = stored() === "light" || stored() === "dark" ? stored() : "auto";
  for (const radio of picker.querySelectorAll('input[name="theme"]')) {
    radio.checked = radio.value === current;
  }
  picker.addEventListener("change", (event) => {
    const theme = event.target.value;
    store(theme);
    if (theme === "auto") {
      delete document.documentElement.dataset.theme;
    } else {
      document.documentElement.dataset.theme = theme;
    }
  });
}
