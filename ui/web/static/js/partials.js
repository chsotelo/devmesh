// Regions of a page that are refreshed on their own: <div data-partial="/partials/x">.
// The server sends ready-made HTML (escaped by its templates); this module only swaps it in,
// and only when it changed, so nothing flickers.

import { fragment } from "./api.js";

const regions = new Map();

function focusPosition(region) {
  const active = document.activeElement;
  if (!active || !region.contains(active)) {
    return -1;
  }
  return [...region.querySelectorAll("a, button, input")].indexOf(active);
}

function swap(region, html) {
  const position = focusPosition(region);
  const parsed = new DOMParser().parseFromString(html, "text/html");
  region.replaceChildren(...parsed.body.childNodes);
  if (position >= 0) {
    region.querySelectorAll("a, button, input")[position]?.focus({ preventScroll: true });
  }
  region.dispatchEvent(new CustomEvent("dm:updated", { bubbles: true }));
}

async function load(region) {
  const state = regions.get(region);
  if (!state || state.busy) {
    return;
  }
  state.busy = true;
  try {
    const html = await fragment(state.url);
    if (html !== null && html !== state.last) {
      state.last = html;
      swap(region, html);
    }
  } finally {
    state.busy = false;
  }
}

/** Refreshes every region now (after an action changed something). */
export function refreshAll() {
  for (const region of regions.keys()) {
    load(region);
  }
}

export function initPartials() {
  for (const region of document.querySelectorAll("[data-partial]")) {
    const every = Number(region.dataset.every) || 0;
    regions.set(region, { url: region.dataset.partial, busy: false, last: null });
    if (region.hasAttribute("data-load")) {
      load(region);
    }
    if (every > 0) {
      window.setInterval(() => {
        // A tab nobody looks at asks nothing.
        if (!document.hidden) {
          load(region);
        }
      }, every * 1000);
    }
  }
  document.addEventListener("visibilitychange", () => {
    if (!document.hidden) {
      refreshAll();
    }
  });
}
