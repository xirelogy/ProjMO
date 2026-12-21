(() => {
  let current = document.querySelector(".preview");

  async function draw(source, svg, index) {
    const image = new Image();
    image.className = "diagram";
    image.dataset.diagram = "";
    image.alt = "Diagram " + (index + 1);
    const url = URL.createObjectURL(new Blob([svg], {type: "image/svg+xml"}));
    try {
      image.src = url;
      await image.decode();
      const details = document.createElement("details");
      const summary = document.createElement("summary");
      readerUI.write(summary, "Diagram source");
      source.replaceWith(image, details);
      details.append(summary, source);
      readerUI.render(image.parentNode);
    } finally {
      URL.revokeObjectURL(url);
    }
  }

  // Firefox can return zero SVG dimensions in a background tab. Defer
  // only the diagrams so polling, expiry and editing continue as usual.
  let deferred, cancelLayout;
  document.addEventListener("visibilitychange", () => {
    if (document.hidden) cancelLayout?.();
    else if (deferred) diagrams(deferred);
  });

  async function diagrams(root) {
    // Only the latest preview revision should resume when the tab returns.
    cancelLayout?.();
    deferred = null;
    const blocks = [...root.querySelectorAll("pre code.language-mermaid")];
    if (!blocks.length) return;
    if (document.hidden) {
      deferred = root;
      return;
    }

    // Mermaid measures text during layout. display:none would give it a
    // zero bounding box, so put the isolated renderer outside the viewport.
    const frame = document.createElement("iframe");
    frame.className = "diagram-renderer";
    frame.setAttribute("aria-hidden", "true");
    frame.tabIndex = -1;
    frame.sandbox = "allow-scripts";
    frame.src = "/previews/static/diagram.html";
    const sources = blocks.map(el => el.textContent);
    const results = await new Promise(resolve => {
      cancelLayout = () => finish([]);
      const timeout = setTimeout(() => finish([]), 6000);
      function finish(svgs) {
        cancelLayout = null;
        clearTimeout(timeout);
        removeEventListener("message", receive);
        frame.remove();
        if (document.hidden) {
          deferred = root;
          svgs = [];
        }
        resolve(svgs);
      }
      function receive({source, origin, data}) {
        if (source === frame.contentWindow && origin === "null" && Array.isArray(data)) finish(data);
      }
      addEventListener("message", receive);
      frame.onload = () => frame.contentWindow?.postMessage(sources, "*");
      document.body.append(frame);
    });
    // A failed diagram keeps its readable source.
    await Promise.allSettled(blocks.map((code, i) =>
      results[i] && draw(code.parentElement, results[i], i)));
  }

  async function enhance(root) {
    readerUI.render(root);
    prepareTables(root);
    formatLocalTimes(root);
    for (const code of root.querySelectorAll('pre code[class^="language-"]')) {
      const lang = code.className.slice(9);
      if (window.hljs?.getLanguage(lang)) hljs.highlightElement(code);
    }
    const images = [...root.querySelectorAll("img[src]:not([src=''])")];
    await Promise.allSettled([diagrams(root), ...images.map(image => image.decode())]);
  }

  function unavailable() {
    readerUI.write(document.querySelector("title"), "Previews · ProjMO");
    readerUI.write(current, "This preview has expired or was removed.");
    current.setAttribute("role", "status");
  }

  function expires(section) {
    return Date.parse(section.querySelector(".preview-meta span:last-child time").dateTime);
  }

  async function poll() {
    try {
      const {id, revision} = current.dataset;
      const response = await fetch(location.pathname, {
        headers: {"If-None-Match": '"' + id + '-' + revision + '"'},
        cache: "no-store", redirect: "error",
      });
      if (response.status === 410) return unavailable();
      if (response.status === 200) {
        const page = new DOMParser().parseFromString(await response.text(), "text/html");
        const next = page.querySelector(".preview");
        if (next?.dataset.id === id && Number(next.dataset.revision) > Number(revision)) {
          // Finish rendering the replacement before swapping the visible page.
          document.adoptNode(next);
          await enhance(next);
          if (Date.now() >= expires(next)) return unavailable();
          document.title = page.title;
          current.replaceWith(next);
          current = next;
        }
      }
    } catch {
      // Preserve the last complete revision across a reader restart.
    }
    const remaining = expires(current) - Date.now();
    if (remaining <= 0) return unavailable();
    setTimeout(poll, Math.min(2000, remaining));
  }

  if (current.hasAttribute("data-interactive")) {
    startQuestions(current, enhance, expires);
    return;
  }
  enhance(current);
  setTimeout(poll, Math.max(0, Math.min(2000, expires(current) - Date.now())));
})();
