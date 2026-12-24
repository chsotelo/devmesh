// Forms that are sent the browser's own way (a file upload): <form data-with-key> gets the
// session's key in its hidden "key" field at the moment it is sent, never earlier, so the key
// is not written into the page.

import { sessionKey } from "./api.js";

export function initKeyForms() {
  document.addEventListener("submit", (event) => {
    const form = event.target.closest("form[data-with-key]");
    const field = form?.querySelector('input[name="key"]');
    if (field) {
      field.value = sessionKey();
    }
  });
}
