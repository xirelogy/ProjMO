// The server supplies readable English even without JavaScript. Only direct text
// in explicitly marked controls is localizable. Never walk arbitrary Markdown,
// option labels supplied by an author, status values or project metadata.
const readerUI = (() => {
  const key = "projmo.language";
  const languages = ["en", "zh-Hans", "zh-Hant"];
  const originals = new WeakMap();
  let language,
    locale,
    preference = "auto";

  function match(tag) {
    try {
      const l = new Intl.Locale(tag);
      if (l.language === "en") return "en";
      if (l.language === "zh") return l.maximize().script === "Hant" ? "zh-Hant" : "zh-Hans";
    } catch {
      /* Try the next supported language. */
    }
  }

  function t(source, slots = /\d+(?:\.\d+)?/g) {
    if (language === "en") return source;
    const text = source.trim();
    const values = [];
    // Keep numeric slots independent of the word order in each script.
    const name = Object.hasOwn(readerMessages, text)
      ? text
      : text.replace(slots, (n) => "{" + (values.push(n) - 1) + "}");
    const translation = readerMessages[name]?.[languages.indexOf(language) - 1];
    if (!translation) return source;
    return source.replace(text, () => translation.replace(/\{(\d+)\}/g, (_, i) => values[i]));
  }

  // Keep each formatted duration or range intact when translating a phrase.
  function duration(source) {
    return t(source, /\d+(?:\.\d+)?h(?:–\d+(?:\.\d+)?h)?|\d+/g);
  }

  function effort(source) {
    return source.split(" · ").map(duration).join(" · ");
  }

  function paint(el) {
    const translate =
      el.dataset.ui === "effort" ? effort : el.dataset.ui === "duration" ? duration : t;
    for (const node of el.childNodes) {
      if (node.nodeType !== Node.TEXT_NODE) continue;
      if (!originals.has(node)) originals.set(node, node.data);
      const value = translate(originals.get(node));
      if (node.data !== value) node.data = value;
    }
  }

  function render(root) {
    root.querySelectorAll("[data-ui]").forEach(paint);
    for (const el of root.querySelectorAll("[aria-label],[placeholder],[title],[data-diagram]")) {
      if (
        el.closest("article .document,article.document,.question article") &&
        !el.closest(".workload,.members") &&
        !el.hasAttribute("data-diagram")
      )
        continue;
      for (const name of ["aria-label", "placeholder", "title", "alt"]) {
        const attr = el.getAttributeNode(name);
        if (!attr || (name === "alt" && !el.hasAttribute("data-diagram"))) continue;
        if (!originals.has(attr)) originals.set(attr, attr.value);
        attr.value = t(originals.get(attr));
      }
    }
  }

  function write(el, text) {
    el.textContent = text;
    el.dataset.ui = "";
    paint(el);
  }

  function apply(value) {
    preference = languages.includes(value) ? value : "auto";
    const tags = navigator.languages || [navigator.language];
    language = preference === "auto" ? tags.map(match).find(Boolean) || "en" : preference;
    locale = tags.find((tag) => match(tag) === language) || language;
    document.documentElement.lang = language;
    document.documentElement.dataset.language = preference;
    if (!document.getElementById("options")) return;
    render(document);
    document.dispatchEvent(new Event("reader-language"));
  }

  function restore() {
    try {
      preference = localStorage.getItem(key);
    } catch {
      /* Page-local preference. */
    }
    apply(preference);
  }
  restore();
  document.addEventListener("DOMContentLoaded", () => {
    restore();
    document.querySelector("#options .language").addEventListener("click", ({ target }) => {
      if (!target.matches("button[value]")) return;
      apply(target.value);
      try {
        if (preference === "auto") localStorage.removeItem(key);
        else localStorage.setItem(key, preference);
      } catch {
        /* The current page still uses the selected language. */
      }
    });
  });
  addEventListener("languagechange", () => apply(preference));
  addEventListener("storage", (e) => {
    if (!e.key || e.key === key) restore();
  });
  addEventListener("pageshow", (e) => {
    if (e.persisted) restore();
  });
  return {
    render,
    write,
    t,
    get locale() {
      return locale;
    },
  };
})();
