// Apply an explicit choice before first paint. In System mode the browser
// resolves light-dark() and tracks changes without reloading the document.
(() => {
  const key = "projmo.theme";
  const root = document.documentElement;
  function apply(value) {
    const theme = value === "light" || value === "dark" ? value : "system";
    root.dataset.theme = theme;
    document.dispatchEvent(new Event("reader-theme"));
  }

  function restore() {
    try {
      apply(localStorage.getItem(key));
    } catch {
      // Storage may be disabled. Keep the current page usable.
      apply(root.dataset.theme);
    }
  }
  restore();
  document.addEventListener("DOMContentLoaded", () => {
    const panel = document.getElementById("options");
    restore();
    panel.querySelector(".theme").addEventListener("click", ({ target: picker }) => {
      if (!picker.matches("button[value]")) return;
      apply(picker.value);
      try {
        if (picker.value === "system") localStorage.removeItem(key);
        else localStorage.setItem(key, picker.value);
      } catch {
        // The selection still applies to this page.
      }
    });
  });
  addEventListener("storage", (event) => {
    if (event.key === key || event.key === null) restore();
  });
  addEventListener("pageshow", (event) => {
    if (event.persisted) restore();
  });
})();
