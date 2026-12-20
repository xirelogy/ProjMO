// This renderer runs inside an opaque-origin sandbox with networking disabled.
mermaid.initialize({
  startOnLoad: false, securityLevel: "strict", htmlLabels: false,
  suppressErrorRendering: true, maxTextSize: 16384, maxEdges: 250,
  flowchart: {useMaxWidth: false},
  sequence: {useMaxWidth: false},
  // Keep the arrow shaft from showing through its label.
  themeCSS: ".edgeLabel rect.background { opacity: 1; }",
  theme: "base", themeVariables: {
    fontFamily: "system-ui, sans-serif", primaryColor: "#e5f5ed",
    primaryBorderColor: "#08735b", primaryTextColor: "#142e31", lineColor: "#466869",
    secondaryColor: "#e8f2ff", tertiaryColor: "#fff1d8",
  },
});

// Frame load can precede usable SVG layout. Check both the text and
// its containing group, which Mermaid measures separately for spacing.
async function canMeasureLabels() {
  const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
  const group = document.createElementNS(svg.namespaceURI, "g");
  const text = document.createElementNS(svg.namespaceURI, "text");
  text.textContent = "Label";
  group.append(text);
  svg.append(group);
  document.body.append(svg);
  try {
    for (let attempt = 0; attempt < 10; attempt++) {
      if (attempt) await new Promise(resolve => setTimeout(resolve, 50));
      const label = text.getBBox();
      const box = group.getBBox();
      if (label.width > 0 && label.height > 0 && box.width > 0 && box.height > 0 &&
          text.getComputedTextLength() > 0) return true;
    }
    return false;
  } finally {
    svg.remove();
  }
}

addEventListener("message", async ({source, data}) => {
  if (source !== parent || parent === window || !Array.isArray(data)) return;
  if (!(await canMeasureLabels())) {
    parent.postMessage([], "*");
    return;
  }
  const diagrams = [];
  for (const [index, text] of data.entries()) {
    // Never let diagram authors override security settings or register actions.
    if (typeof text !== "string" || text.length > 16384 ||
        /%%\s*\{|^\s*---|\b(?:click|href|callback|javascript)\b|:\/\//im.test(text)) continue;
    try {
      const {svg} = await mermaid.render("diagram" + index, text);
      // Only a static image leaves this sandbox. Never bind diagram handlers.
      diagrams[index] = svg;
    } catch {
      // The parent keeps the original fenced source visible.
    }
  }
  parent.postMessage(diagrams, "*");
});
