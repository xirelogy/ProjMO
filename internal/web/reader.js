// Reuse one popover so both levels fit on small screens. Keep keyboard
// focus separate from the choice until the user activates a menu item.
(() => {
  const panel = document.getElementById("options");
  const settings = panel.querySelector(".settings");
  const buttons = [...settings.querySelectorAll("[data-open]")];
  let active;

  function summary() {
    for (const button of buttons) {
      const choice = document.getElementById(button.getAttribute("aria-controls"));
      const selected = document.documentElement.dataset[button.dataset.open];
      for (const item of choice.querySelectorAll("button[value]")) {
        item.setAttribute("aria-checked", String(item.value === selected));
      }
      const label = choice.querySelector('[aria-checked="true"]');
      const value = button.querySelector("small");
      value.textContent = label.textContent.trim();
      value.lang = label.lang || document.documentElement.lang;
    }
  }

  function open(button) {
    active = button;
    const group = document.getElementById(button.getAttribute("aria-controls"));
    settings.hidden = true;
    group.hidden = false;
    group.querySelector('[aria-checked="true"]').focus();
  }

  function back() {
    const button = active;
    document.getElementById(button.getAttribute("aria-controls")).hidden = true;
    settings.hidden = false;
    active = null;
    button.focus();
  }

  for (const button of buttons) button.addEventListener("click", () => open(button));
  // A click bubbles here after the preference handler, even when the user
  // activates the currently selected item. Storage events never dismiss a menu.
  panel.addEventListener("click", ({ target }) => {
    if (active && target.matches("[data-back], [role=menuitemradio]")) back();
  });
  panel.addEventListener("beforetoggle", (event) => {
    if (event.newState === "open") {
      if (active) back();
      summary();
    }
  });
  panel.addEventListener("toggle", () => {
    if (panel.matches(":popover-open") && !active) buttons[0].focus();
  });
  panel.addEventListener("keydown", (event) => {
    if (event.altKey || event.ctrlKey || event.metaKey) return;
    const items = active
      ? [
          ...document
            .getElementById(active.getAttribute("aria-controls"))
            .querySelectorAll("button[value]"),
        ]
      : buttons;
    const index = items.indexOf(event.target);
    if (active && (event.key === "Escape" || event.key === "ArrowLeft")) back();
    else if (index < 0) return;
    else if (!active && event.key === "ArrowRight") open(event.target);
    else if (event.key === "Home") items[0].focus();
    else if (event.key === "End") items.at(-1).focus();
    else if (event.key === "ArrowUp" || event.key === "ArrowDown") {
      const step = event.key === "ArrowUp" ? -1 : 1;
      items[(index + step + items.length) % items.length].focus();
    } else return;
    event.preventDefault();
  });
  document.addEventListener("reader-language", summary);
  document.addEventListener("reader-theme", summary);
})();

// Use delegation so a refreshed Planned today board has the same controls.
// Moving sideways keeps each lane's scroll position and takes a single key,
// irrespective of the number of cards in the current lane.
document.addEventListener("keydown", (event) => {
  if (event.defaultPrevented || event.altKey || event.metaKey || event.ctrlKey || event.shiftKey)
    return;
  const cards = event.target.closest(".lane-cards");
  if (!cards) return;
  const lane = cards.closest(".lane");
  let next;
  switch (event.key) {
    case "ArrowLeft":
      next = lane.previousElementSibling?.querySelector(".lane-cards");
      break;
    case "ArrowRight":
      next = lane.nextElementSibling?.querySelector(".lane-cards");
      break;
    case "Home":
    case "End":
    case "ArrowUp":
    case "ArrowDown": {
      const links = [...cards.querySelectorAll("a.plan-card")];
      if (event.key === "Home") next = links[0];
      else if (event.key === "End") next = links.at(-1);
      else if (event.target === cards) {
        next = links.find(
          (link) => link.getBoundingClientRect().bottom > cards.getBoundingClientRect().top,
        );
      } else {
        next = links[links.indexOf(event.target) + (event.key === "ArrowDown" ? 1 : -1)];
      }
      break;
    }
    default:
      return;
  }
  if (!next) return;
  event.preventDefault();
  next.focus({ preventScroll: true });
  revealCard(next);
});

function revealCard(target) {
  target.scrollIntoView({ block: "nearest", inline: "nearest" });
  const lane = target.closest(".lane");
  lane.scrollIntoView({ block: "nearest", inline: "nearest" });
  const top = document.querySelector("header").getBoundingClientRect().bottom + 8;
  const delta = lane.getBoundingClientRect().top - top;
  if (delta < 0) window.scrollBy(0, delta);
}

// Tab can move focus without our arrow-key handler. Wait for the browser's
// scroll and avoid moving a link between pointer-down and click.
document.addEventListener("focusin", ({ target }) => {
  if (!target.closest(".lane") || !target.matches(":focus-visible")) return;
  requestAnimationFrame(() => {
    if (document.activeElement === target) revealCard(target);
  });
});

// Only tables that actually scroll need a tab stop. Watch the cells too:
// widths can change after a font or an image finishes loading.
function prepareTables(root) {
  for (const table of root.querySelectorAll("article table:not(.contributions)")) {
    const observer = new ResizeObserver(() => {
      if (table.scrollWidth > table.clientWidth) table.tabIndex = 0;
      else table.removeAttribute("tabindex");
    });
    observer.observe(table);
    for (const cell of table.rows[0]?.cells || []) observer.observe(cell);
  }
}
if (!document.querySelector(".preview")) prepareTables(document);
