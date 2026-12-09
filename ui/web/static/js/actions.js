// Buttons and forms that change something: <button data-action="/api/x" data-f-host="..">
// and <form data-action="/api/x">. The body is built from the element, sent as JSON, and the
// server's sentence is shown as a toast.

import { post } from "./api.js";
import { closeDialogOf, showResult } from "./dialogs.js";
import { refreshAll } from "./partials.js";
import { toast } from "./toast.js";

// data-f-name="text"  data-n-name="42"  data-b-name="1"
function bodyOfButton(button) {
  const body = {};
  for (const { name, value } of button.attributes) {
    if (name.startsWith("data-f-")) {
      body[name.slice(7).replaceAll("-", "_")] = value;
    } else if (name.startsWith("data-n-")) {
      body[name.slice(7).replaceAll("-", "_")] = Number(value);
    } else if (name.startsWith("data-b-")) {
      body[name.slice(7).replaceAll("-", "_")] = value === "1";
    }
  }
  return body;
}

function bodyOfForm(form) {
  const body = {};
  for (const field of form.elements) {
    if (!field.name || field.disabled) {
      continue;
    }
    if (field.type === "checkbox") {
      body[field.name] = field.checked;
    } else if (field.type === "radio") {
      if (field.checked) {
        body[field.name] = field.value;
      }
    } else if (field.dataset.type === "number") {
      body[field.name] = Number(field.value);
    } else {
      body[field.name] = field.value.trim();
    }
  }
  return body;
}

// Only the panel's own paths: never an address that came from somewhere else.
function isLocalPath(path) {
  return typeof path === "string" && path.startsWith("/") && !path.startsWith("//");
}

async function run(url, body, trigger, form) {
  if (trigger.dataset.busy !== undefined) {
    return;
  }
  trigger.dataset.busy = "";
  trigger.disabled = true;
  const reply = await post(url, body);
  delete trigger.dataset.busy;
  trigger.disabled = false;

  if (!reply.ok) {
    toast(reply.message, "error");
    return;
  }
  const data = reply.data ?? {};
  if (isLocalPath(data.redirect)) {
    if (data.redirect === "/signin") {
      // Signed out: the key goes with the session.
      window.localStorage.removeItem("dm-key");
    }
    window.location.assign(data.redirect);
    return;
  }
  if (data.reload === true) {
    window.location.reload();
    return;
  }
  toast(reply.message);
  if (form) {
    closeDialogOf(form);
    if (form.dataset.thenDialog) {
      showResult(form.dataset.thenDialog, data);
    }
  }
  refreshAll();
}

export function initActions() {
  document.addEventListener("click", (event) => {
    const button = event.target.closest("button[data-action]");
    if (button) {
      run(button.dataset.action, bodyOfButton(button), button, null);
    }
  });
  document.addEventListener("submit", (event) => {
    const form = event.target.closest("form[data-action]");
    if (!form) {
      return;
    }
    event.preventDefault();
    const submit = event.submitter ?? form.querySelector('[type="submit"]');
    run(form.dataset.action, bodyOfForm(form), submit, form);
  });
}
