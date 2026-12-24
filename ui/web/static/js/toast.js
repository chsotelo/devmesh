// Short messages that answer an action.

const SVG = "http://www.w3.org/2000/svg";
const MAX_VISIBLE = 4;

function icon(name) {
  const svg = document.createElementNS(SVG, "svg");
  svg.setAttribute("class", "icon");
  svg.setAttribute("aria-hidden", "true");
  const use = document.createElementNS(SVG, "use");
  use.setAttribute("href", `#${name}`);
  svg.append(use);
  return svg;
}

function dismiss(toast) {
  toast.dataset.leaving = "";
  window.setTimeout(() => toast.remove(), 260);
}

/** Shows message; kind is "ok" (default) or "error". */
export function toast(message, kind = "ok") {
  const host = document.getElementById("toasts");
  if (!host || !message) {
    return;
  }
  const item = document.createElement("div");
  item.className = kind === "error" ? "toast toast--error" : "toast";
  const text = document.createElement("span");
  text.textContent = message;
  item.append(icon(kind === "error" ? "i-alert" : "i-check"), text);
  item.addEventListener("click", () => dismiss(item));
  host.append(item);
  while (host.children.length > MAX_VISIBLE) {
    host.firstElementChild.remove();
  }
  window.setTimeout(() => dismiss(item), kind === "error" ? 8000 : 4500);
}
