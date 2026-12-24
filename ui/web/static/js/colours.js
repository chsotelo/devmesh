// Gives an element the colour of its device: data-colour="#rrggbb" becomes the --device
// custom property the stylesheets read. Done here because the page allows no inline styles.

const HEX = /^#[0-9a-f]{6}$/i;

function apply(root) {
  for (const element of root.querySelectorAll("[data-colour]")) {
    if (HEX.test(element.dataset.colour)) {
      element.style.setProperty("--device", element.dataset.colour);
    }
  }
}

export function initColours() {
  apply(document);
  document.addEventListener("dm:updated", (event) => apply(event.target));
}
