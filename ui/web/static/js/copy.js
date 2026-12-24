// Copy buttons: data-copy="text" copies that text, data-copy-from="id" the text of an element.

import { toast } from "./toast.js";

async function write(text) {
  if (navigator.clipboard?.writeText) {
    await navigator.clipboard.writeText(text);
    return;
  }
  // Browsers without the clipboard API: a selection and the old command.
  const area = document.createElement("textarea");
  area.value = text;
  area.setAttribute("readonly", "");
  area.className = "sprite";
  document.body.append(area);
  area.select();
  const done = document.execCommand("copy");
  area.remove();
  if (!done) {
    throw new Error("copy refused");
  }
}

export function initCopy() {
  document.addEventListener("click", async (event) => {
    const button = event.target.closest("[data-copy], [data-copy-from]");
    if (!button) {
      return;
    }
    const text = button.dataset.copy ?? document.getElementById(button.dataset.copyFrom)?.textContent ?? "";
    if (!text) {
      return;
    }
    try {
      await write(text);
      toast(document.body.dataset.msgCopied);
    } catch {
      toast(document.body.dataset.msgCopyFailed, "error");
    }
  });
}
