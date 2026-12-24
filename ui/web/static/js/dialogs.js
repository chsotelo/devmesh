// Dialogs. A trigger names the dialog and hands it values:
//
//   <button data-open-dialog="dialog-x" data-fill-host="lap" data-flag-client="1">
//
// Inside the dialog, data-slot="host" shows a value, data-fill="host" receives it (hidden
// inputs), data-if="client signer" shows a block when any of those flags is set or a checkbox
// of that name is ticked, and data-must-equal="host" makes an input valid only when the user
// typed that value (the server checks it again).

const flags = new WeakMap();

function valuesFrom(trigger, prefix) {
  const values = {};
  for (const { name, value } of trigger.attributes) {
    if (name.startsWith(prefix)) {
      values[name.slice(prefix.length)] = value;
    }
  }
  return values;
}

function fill(dialog, values) {
  for (const [key, raw] of Object.entries(values)) {
    const value = Array.isArray(raw) ? raw.join(" ") : String(raw ?? "");
    const name = CSS.escape(key);
    for (const slot of dialog.querySelectorAll(`[data-slot="${name}"]`)) {
      slot.textContent = value;
    }
    for (const input of dialog.querySelectorAll(`[data-fill="${name}"]`)) {
      input.value = value;
    }
    for (const image of dialog.querySelectorAll(`[data-slot-src="${name}"]`)) {
      // Pictures come as data: URLs made by the server (the QR of a join line), nothing else.
      const ok = value.startsWith("data:image/svg+xml;base64,");
      image.hidden = !ok;
      if (ok) {
        image.src = value;
      } else {
        image.removeAttribute("src");
      }
    }
  }
}

function applyConditions(dialog) {
  const set = flags.get(dialog) ?? new Set();
  for (const block of dialog.querySelectorAll("[data-if]")) {
    const shown = block.dataset.if.split(/\s+/).some((token) => {
      if (set.has(token)) {
        return true;
      }
      const box = dialog.querySelector(`input[type="checkbox"][name="${CSS.escape(token)}"]`);
      return Boolean(box?.checked);
    });
    block.hidden = !shown;
    for (const input of block.querySelectorAll("input")) {
      input.disabled = !shown;
    }
  }
}

function checkMustEqual(dialog) {
  for (const input of dialog.querySelectorAll("[data-must-equal]")) {
    const expected = dialog.querySelector(`[data-fill="${CSS.escape(input.dataset.mustEqual)}"]`)?.value ?? "";
    const matches = expected !== "" && input.value.trim() === expected;
    input.setCustomValidity(matches ? "" : document.body.dataset.msgMismatch ?? " ");
  }
}

function reset(dialog) {
  for (const form of dialog.querySelectorAll("form")) {
    form.reset();
  }
  for (const slot of dialog.querySelectorAll("[data-slot]")) {
    slot.textContent = "";
  }
  for (const image of dialog.querySelectorAll("[data-slot-src]")) {
    image.hidden = true;
    image.removeAttribute("src");
  }
  for (const details of dialog.querySelectorAll("details")) {
    details.open = false;
  }
}

function open(trigger) {
  const dialog = document.getElementById(trigger.dataset.openDialog);
  if (!(dialog instanceof HTMLDialogElement)) {
    return;
  }
  reset(dialog);
  fill(dialog, valuesFrom(trigger, "data-fill-"));
  flags.set(dialog, new Set(Object.keys(valuesFrom(trigger, "data-flag-"))));
  applyConditions(dialog);
  checkMustEqual(dialog);
  dialog.showModal();
}

/** Closes the dialog a form lives in, if any. */
export function closeDialogOf(element) {
  element.closest("dialog")?.close();
}

/** Opens a dialog that shows the data an action returned (e.g. the join line of an invite). */
export function showResult(id, data) {
  const dialog = document.getElementById(id);
  if (!(dialog instanceof HTMLDialogElement)) {
    return;
  }
  reset(dialog);
  fill(dialog, data);
  dialog.showModal();
}

export function initDialogs() {
  document.addEventListener("click", (event) => {
    const trigger = event.target.closest("[data-open-dialog]");
    if (trigger) {
      open(trigger);
      return;
    }
    if (event.target.closest("[data-close-dialog]")) {
      closeDialogOf(event.target);
      return;
    }
    // A click on the dimmed area around a dialog closes it.
    if (event.target instanceof HTMLDialogElement) {
      event.target.close();
    }
  });
  document.addEventListener("input", (event) => {
    const dialog = event.target.closest("dialog");
    if (dialog) {
      checkMustEqual(dialog);
    }
  });
  document.addEventListener("change", (event) => {
    const dialog = event.target.closest("dialog");
    if (dialog) {
      applyConditions(dialog);
    }
  });
}
