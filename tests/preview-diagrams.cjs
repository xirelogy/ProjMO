const assert = require("node:assert/strict");

const prompt = [
  "When should I see your feedback?",
  "",
  "~~~mermaid",
  "flowchart LR",
  " A[Your draft] -->|Share answers| B[Shared replies]",
  " B -->|Ask me to check| C[I read your replies]",
  "~~~",
].join("\n");

// Headless Chromium keeps pages visible. Drive the page visibility event
// explicitly and simulate unavailable layout metrics in the sandbox.
function simulateBackground(failure) {
  if (window !== top) {
    const measure = SVGGraphicsElement.prototype.getBBox;
    let remaining = failure === "permanent" ? Infinity : 2;
    SVGGraphicsElement.prototype.getBBox = function (...args) {
      if (remaining-- > 0) return new DOMRect();
      return measure.apply(this, args);
    };
    return;
  }
  let hidden = true;
  Object.defineProperty(document, "hidden", { get: () => hidden });
  window.showTab = () => {
    hidden = false;
    document.dispatchEvent(new Event("visibilitychange"));
  };
  addEventListener("message", ({ data, origin }) => {
    if (origin === "null" && Array.isArray(data)) window.diagramResults = data;
  });
}

async function checkLayout(page) {
  const diagram = page.locator("img.diagram");
  await diagram.waitFor();
  // Read the renderer output as inert XML. A nonempty image alone does
  // not catch the three 152px boxes placed only 80px apart in KI-009.
  const { nodes, edges, arrows } = await page.evaluate(() => {
    const xml = new DOMParser().parseFromString(window.diagramResults[0], "image/svg+xml");
    function bounds(group) {
      const rect = group.querySelector("rect");
      const x = parseFloat(group.getAttribute("transform").slice("translate(".length));
      const left = x + Number(rect.getAttribute("x"));
      return {
        left,
        right: left + Number(rect.getAttribute("width")),
        height: Number(rect.getAttribute("height")),
        label: [...group.querySelectorAll("text .row")]
          .map((row) => row.textContent.trim())
          .join(" "),
      };
    }
    return {
      nodes: [...xml.querySelectorAll("g.node")].map(bounds),
      edges: [...xml.querySelectorAll("g.edgeLabel")].map(bounds),
      arrows: xml.querySelectorAll("path[marker-end]").length,
    };
  });
  assert.deepEqual(
    nodes.map((n) => n.label),
    ["Your draft", "Shared replies", "I read your replies"],
  );
  assert.deepEqual(
    edges.map((e) => e.label),
    ["Share answers", "Ask me to check"],
  );
  assert.equal(arrows, 2);
  for (const node of nodes) assert(node.height > 24, "missing node text height");
  for (const [i, edge] of edges.entries()) {
    assert(edge.left > nodes[i].right && edge.right < nodes[i + 1].left, "label overlaps node");
  }
  await page.getByText("Diagram source", { exact: true }).click();
  await page.locator("details code.language-mermaid").waitFor();
}

module.exports = async function previewDiagrams({ browser, client }) {
  for (const interactive of [true, false]) {
    const content = interactive
      ? { questions: [{ id: "feedback", prompt }] }
      : { markdown: prompt };
    const { id, url } = await client.call("preview_create", {
      title: "Background diagram",
      ...content,
    });
    for (const failure of interactive ? ["temporary", "permanent"] : ["temporary"]) {
      const page = await browser.newPage({
        viewport: { width: interactive ? 390 : 1280, height: 850 },
      });
      page.setDefaultTimeout(8000);
      await page.addInitScript(simulateBackground, failure);
      await page.goto(url);
      await page.locator("pre code.language-mermaid").waitFor();
      if (interactive) await page.locator("textarea").fill("Keep this draft");
      assert.equal(await page.locator(".diagram-renderer, img.diagram").count(), 0);
      await page.evaluate(() => window.showTab());
      if (failure === "permanent") {
        await page.waitForFunction(() => window.diagramResults?.length === 0);
        assert.equal(await page.locator("img.diagram").count(), 0);
        assert(await page.locator("pre code.language-mermaid").isVisible());
      } else {
        await checkLayout(page);
      }
      if (interactive) {
        assert.equal(await page.locator("textarea").inputValue(), "Keep this draft");
        assert.equal((await client.call("preview_answers", { id })).answered, 0);
      }
      await page.close();
    }
    await client.call("preview_remove", { id });
  }
  console.log("PASS background diagrams, label separation, SVG measurement retries and fallback");
};
