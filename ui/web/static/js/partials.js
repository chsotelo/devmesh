// Regions of a page that are refreshed on their own: <div data-partial="/partials/x">.
// The server sends ready-made HTML (escaped by its templates); this module only swaps it in,
// and only when it changed, so nothing flickers.

import { fragment } from "./api.js";

const regions = new Map();
const panelVersion = document.body.dataset.version ?? "";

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

// The server answers at once with what it knows and says when it is asking again; the region
// then looks again shortly, a few times, instead of waiting for its next turn.
const SOON = [400, 700, 1000, 1500, 2500, 4000];

async function load(region, attempt = 0) {
  const state = regions.get(region);
  if (!state || state.busy) {
    return;
  }
  state.busy = true;
  let again = false;
  try {
    const reply = await fragment(state.url);
    if (reply !== null) {
      // The panel was updated under this page: load the new one.
      if (panelVersion && reply.version && reply.version !== panelVersion) {
        window.location.reload();
        return;
      }
      again = reply.refreshing && attempt < SOON.length;
      if (reply.html !== state.last) {
        state.last = reply.html;
        swap(region, reply.html);
      }
    }
  } finally {
    state.busy = false;
  }
  window.clearTimeout(state.soon);
  if (again) {
    state.soon = window.setTimeout(() => load(region, attempt + 1), SOON[attempt]);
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
    regions.set(region, { url: region.dataset.partial, busy: false, last: null, soon: 0 });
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
