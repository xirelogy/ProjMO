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

async function documentDiagrams({ browser, client, serve, root }) {
  const fs = require("node:fs");
  fs.mkdirSync(root);
  const agent = await client(root);
  await agent.call("catalog", {
    action: "add", kind: "type", key: "note",
    definition: { root: "notes/", id: { prefix: "NT", digits: 2 } },
  });
  await agent.call("catalog", {
    action: "add", kind: "fallback", key: "guides", definition: { root: "guides/" },
  });
  fs.mkdirSync(root + "/guides");
  const note = await agent.call("reserve_id", {
    type: "note", title: "Diagram", request_id: "diagram-note",
  });
  fs.mkdirSync(root + "/notes", { recursive: true });
  const source = [
    prompt,
    "~~~mermaid\nnot valid\n~~~",
    '~~~mermaid\nflowchart LR\n A --> B\n click A "https://example.invalid/"\n~~~',
    "~~~mermaid\nsequenceDiagram\n Alice->>Bob: Hello\n~~~",
    "~~~text\nflowchart LR\n A --> B\n~~~",
  ].join("\n\n");
  fs.writeFileSync(root + "/" + note.path, note.template + "\n\n" + prompt);
  fs.writeFileSync(root + "/guides/guide.md", "# Guide\n\n" + source);
  await agent.call("report_changes", {
    request_id: "diagram-fixture", reason: "Check Markdown document diagrams",
    changes: [{ path: note.path, reservation: note.reservation }, { path: "guides/guide.md" }],
  });
  await agent.stop();
  const server = await serve("0", root);
  const errors = [];
  const context = await browser.newContext();
  context.setDefaultTimeout(8000);
  await context.route("**/*", route => {
    if (route.request().url().startsWith(server.base + "/")) return route.continue();
    errors.push(route.request().url());
    return route.abort();
  });
  const file = server.base + "/files/guides/guide.md";
  const page = await context.newPage();
  page.on("pageerror", error => errors.push(error.message));
  await page.setViewportSize({ width: 390, height: 800 });
  await page.goto(file);
  const images = page.locator("article img.diagram");
  await images.nth(1).waitFor();
  assert.equal(await images.count(), 2);
  assert(await images.evaluateAll(nodes => nodes.every(img => img.naturalWidth && img.naturalHeight)));
  assert.equal(await page.locator("pre code.language-mermaid:visible").count(), 2);
  assert.equal(await page.locator("code.language-text:visible").count(), 1);
  assert.equal(await page.locator("article svg,article a,iframe.diagram-renderer").count(), 0);
  assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
  await page.getByText("Diagram source", { exact: true }).first().click();
  assert.match(await page.locator("details[open] code").innerText(), /Your draft/);
  assert.equal((await page.reload()).status(), 200);
  await images.nth(1).waitFor();
  await page.close();

  const record = await context.newPage();
  record.on("pageerror", error => errors.push(error.message));
  await record.addInitScript(simulateBackground, "temporary");
  await record.goto(server.base + "/docs/" + note.id);
  assert.equal(await record.locator("img.diagram,iframe.diagram-renderer").count(), 0);
  await record.evaluate(() => window.showTab());
  await checkLayout(record);
  assert.deepEqual(errors, []);
  await context.close();

  const plain = await browser.newPage({ javaScriptEnabled: false });
  await plain.goto(file);
  assert.equal(await plain.locator("pre code.language-mermaid:visible").count(), 4);
  assert.equal(await plain.locator("img.diagram").count(), 0);
  await plain.close();
  await server.stop();
  console.log("PASS offline document diagrams, multiple blocks, fallback, background tabs and no JavaScript");
}

module.exports.documentDiagrams = documentDiagrams;
