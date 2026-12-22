// Both document pages and temporary previews pass only fenced diagram
// source to the sandbox. The reader displays the result as an inert image.
const renderDiagrams = (() => {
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
      // Localize only the new controls, even on a long document.
      const fragment = document.createDocumentFragment();
      details.append(summary);
      fragment.append(image, details);
      readerUI.render(fragment);
      source.replaceWith(fragment);
      details.append(source);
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
    // A preview update supersedes any deferred layout.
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

  return diagrams;
})();

// Previews invoke the renderer for each revision, including questions.
const markdownDocument = document.querySelector("article > .document");
if (markdownDocument) renderDiagrams(markdownDocument);
