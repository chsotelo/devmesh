// Counts down to a moment: <time data-closes-at="1767225600">. When it is reached the regions
// are refreshed, so the page shows the door closed.

import { refreshAll } from "./partials.js";

function format(seconds) {
  const h = Math.floor(seconds / 3600);
  const m = Math.floor((seconds % 3600) / 60);
  const s = seconds % 60;
  const two = (n) => String(n).padStart(2, "0");
  return h > 0 ? `${h}:${two(m)}:${two(s)}` : `${m}:${two(s)}`;
}

function tick() {
  const now = Date.now();
  for (const element of document.querySelectorAll("[data-closes-at]")) {
    const left = Math.round((Number(element.dataset.closesAt) * 1000 - now) / 1000);
    if (left > 0) {
      element.textContent = format(left);
    } else if (element.dataset.done === undefined) {
      element.dataset.done = "";
      element.textContent = document.body.dataset.msgClosed ?? "";
      refreshAll();
    }
  }
}

export function initCountdowns() {
  tick();
  window.setInterval(tick, 1000);
  document.addEventListener("dm:updated", tick);
}
