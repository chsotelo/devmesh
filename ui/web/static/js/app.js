// Entry point of every signed-in page: wires each behaviour to the markup it looks for.
// Behaviour is attached through data-* attributes, never through inline handlers:
//
//   data-partial="/url" [data-every="s"] [data-load]   a region refreshed from the server
//   data-action="/api/..." + data-f-*/data-n-*         a button (or form) that changes something
//   data-open-dialog="id" + data-fill-*/data-flag-*    opens a dialog and fills it in
//   data-copy="text" | data-copy-from="id"             copies to the clipboard
//   data-colour="#rrggbb"                              gives an element its device's colour
//   data-closes-at="unix"                              counts down to that moment
//   data-theme-picker                                  the theme choice in settings

import { initActions } from "./actions.js";
import { initColours } from "./colours.js";
import { initCopy } from "./copy.js";
import { initCountdowns } from "./countdown.js";
import { initDialogs } from "./dialogs.js";
import { initPartials } from "./partials.js";
import { initThemePicker } from "./theme-picker.js";

initColours();
initCountdowns();
initDialogs();
initActions();
initCopy();
initThemePicker();
initPartials();

if ("serviceWorker" in navigator) {
  navigator.serviceWorker.register("/sw.js").catch(() => {});
}
