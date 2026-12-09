// Talks to the panel's server. Everything it asks carries the session's key, which only this
// origin's pages can read (key.js stored it at sign-in). Every change is a JSON POST; the answer
// is always { ok, message, data }.

/** The session's key, or "" when this browser has none (it signs in again). */
export function sessionKey() {
  try {
    return window.localStorage.getItem("dm-key") ?? "";
  } catch {
    return "";
  }
}

function networkMessage() {
  return document.body.dataset.msgNetwork ?? "";
}

function signIn() {
  window.location.assign("/signin");
}

/** POSTs body to url and returns the server's reply, or a failed reply when it cannot be reached. */
export async function post(url, body) {
  let response;
  try {
    response = await fetch(url, {
      method: "POST",
      credentials: "same-origin",
      redirect: "error",
      headers: { "Content-Type": "application/json", "X-DM-Key": sessionKey() },
      body: JSON.stringify(body ?? {}),
    });
  } catch {
    return { ok: false, message: networkMessage() };
  }
  if (response.status === 401) {
    signIn();
    return { ok: false, message: "" };
  }
  try {
    return await response.json();
  } catch {
    return { ok: false, message: networkMessage() };
  }
}

/**
 * Fetches a fragment of HTML. Returns null when there is nothing to show, else the HTML and
 * whether the server is asking again for what it holds (so it is worth looking again soon).
 */
export async function fragment(url) {
  let response;
  try {
    response = await fetch(url, {
      credentials: "same-origin",
      redirect: "error",
      headers: { Accept: "text/html", "X-DM-Key": sessionKey() },
    });
  } catch {
    return null;
  }
  if (response.status === 401) {
    signIn();
    return null;
  }
  if (!response.ok) {
    return null;
  }
  return {
    html: await response.text(),
    refreshing: response.headers.has("X-DM-Refreshing"),
    version: response.headers.get("X-DM-Version") ?? "",
  };
}
