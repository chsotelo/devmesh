// Runs once, on the page shown after a sign-in link was accepted: it keeps the session's key in
// this browser's storage for this exact address (port included), where no other program on the
// device can read it, and goes on to the panel. The pages send the key with everything they ask.
// A classic script in <head>, so it is done before anything else on the page happens.

(() => {
  const key = document.querySelector('meta[name="dm-key"]')?.content ?? "";
  const next = document.querySelector('meta[name="dm-next"]')?.content ?? "/";
  if (!key) {
    return;
  }
  try {
    window.localStorage.setItem("dm-key", key);
  } catch {
    return; // storage refused (a private window): the button below still leads on
  }
  // Only the panel's own paths.
  if (next.startsWith("/") && !next.startsWith("//")) {
    window.location.replace(next);
  }
})();
