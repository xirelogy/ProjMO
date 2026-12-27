// From the repository root, build bin/projmo and run node tests/preview-browser.cjs
// with playwright-core available to Node and CHROMIUM set to the browser executable.
const { chromium } = require("playwright-core");
const assert = require("node:assert/strict");
const { spawn } = require("node:child_process");
const { once } = require("node:events");
const fs = require("node:fs");
const tmp = fs.mkdtempSync(require("node:path").join(require("node:os").tmpdir(), "projmo-preview-"));
process.env.XDG_CACHE_HOME = tmp + "/cache";
fs.mkdirSync(process.env.XDG_CACHE_HOME, { mode: 0o700 });
const root = tmp + "/pmo";
fs.mkdirSync(root);
const procs = [];
function run(project, cmd, ...args) {
  const child = spawn("bin/projmo", [cmd, "--root", project, ...args]);
  procs.push(child);
  return child;
}
async function client(project = root) {
  const p = run(project, "mcp");
  p.stderr.pipe(process.stderr);
  const lines = require("node:readline").createInterface({ input: p.stdout })[Symbol.asyncIterator]();
  let id = 0;
  async function rpc(method, params, noReply = false) {
    p.stdin.write(
      JSON.stringify({ jsonrpc: "2.0", id: noReply ? undefined : ++id, method, params }) + "\n",
    );
    if (noReply) return;
    while (true) {
      const msg = JSON.parse((await lines.next()).value);
      if (msg.id === id) {
        assert(!msg.error, JSON.stringify(msg));
        return msg.result;
      }
    }
  }
  await rpc("initialize", {
    protocolVersion: "2025-06-18",
    capabilities: {},
    clientInfo: { name: "preview-check", version: "1" },
  });
  await rpc("notifications/initialized", {}, true);
  return {
    stop: async () => {
      p.stdin.end();
      await once(p, "exit");
    },
    call: async (name, args = {}) => {
      const r = await rpc("tools/call", { name, arguments: args });
      if (r.isError) throw Error(JSON.stringify(r.content));
      return r.structuredContent;
    },
  };
}
async function serve(port = "0", project = root, ...args) {
  const server = run(project, "serve", "--port", port, ...args);
  const msg = (await once(server.stderr, "data"))[0].toString();
  console.log(msg);
  const base = msg.match(/http:\/\/127.0.0.1:\d+/)[0];
  return {
    base,
    stop: async () => {
      server.kill();
      await once(server, "exit");
    },
  };
}
async function checkDiagram(p) {
  assert(
    await p.locator("img.diagram").evaluate((img) => {
      const c = document.createElement("canvas");
      c.width = 320;
      c.height = 200;
      const ctx = c.getContext("2d");
      ctx.drawImage(img, 0, 0, 320, 200);
      return ctx
        .getImageData(0, 0, 320, 200)
        .data.some((v, i, a) => i % 4 === 0 && v < 100 && a[i + 3] > 200);
    }),
  );
}
(async () => {
  let browser;
  try {
    browser = await chromium.launch({ executablePath: process.env.CHROMIUM || "/usr/bin/chromium" });
    await require("./catalog-cards.cjs")({ browser, client, serve, root: tmp + "/cards" });
    await require("./status-colors.cjs")({ browser, client, serve, root: tmp + "/badges" });
    await require("./preview-diagrams.cjs").documentDiagrams({ browser, client, serve, root: tmp + "/documents" });
    let a = await client();
    const body = {
      title: "How a reservation works",
      markdown: [
        "A number stays **reserved** across retries, even if the client disconnects.",
        "```mermaid",
        "flowchart LR",
        " A[Request] --> B{Reserved?}",
        " B -->|Yes| C[Return existing ID]",
        " B -->|No| D[Allocate once]",
        "```",
        "| Step | Result |",
        "|---|---|",
        "| [Retry](https://example.invalid/guide?q=1#retry) | Same number |",
        "| New request | New number |",
        "",
        "```go",
        "func answer() int { return 42 }",
        "```",
        "![Dot](dot.png)",
        "",
        "<script>window.ran=1</script>",
        "",
        "![remote](https://example.invalid/bad.png) ![escape](../../foo.png)",
        "",
        "```mermaid",
        "invalid syntax",
        "```",
        "```mermaid",
        "flowchart LR",
        " X --> Y",
        ' click X "https://example.invalid/"',
        "```",
      ].join("\n"),
      assets: {
        "dot.png":
          "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=",
      },
    };
    const created = await a.call("preview_create", body);
    assert.equal(created.url, created.path);
    assert(created.hint);
    let server = await serve();
    const { base } = server;
    const listed = (await a.call("preview_list")).previews[0];
    assert.equal(listed.url, base + created.path);
    const b = await client();
    const other = await b.call("preview_create", {
      title: "Short lived",
      markdown: "Expiring",
      ttl_seconds: 4,
    });
    assert.equal(other.url, base + other.path);
    assert.equal((await a.call("preview_list")).previews[0].id, other.id);
    const pages = [],
      requests = [],
      errors = [];
    for (const width of [1280, 390]) {
      const p = await browser.newPage({
        viewport: { width, height: 900 },
        timezoneId: "America/Los_Angeles",
      });
      pages.push(p);
      p.setDefaultTimeout(8000);

      p.on("pageerror", (e) => {
        console.log("PAGE ERROR", e);
        errors.push(e.message);
      });
      await p.route("**/*", (route) => {
        const url = route.request().url();
        if (url.startsWith(base + "/")) return route.continue();
        requests.push(url);
        return route.abort();
      });
      await p.goto(base + "/");
      await p.getByRole("link", { name: "Previews", exact: true }).click();
      await p.getByText(body.title, { exact: true }).click();
      await p.locator("img.diagram").waitFor();
      await checkDiagram(p);
      const retry = p.getByRole("link", { name: "Retry", exact: true });
      assert.equal(await retry.getAttribute("href"), "https://example.invalid/guide?q=1#retry");
      assert.equal(await retry.getAttribute("target"), "_blank");
      assert.equal(await retry.getAttribute("rel"), "noopener noreferrer");

      assert.equal(await p.locator("img.diagram").count(), 1);
      assert.equal((await p.locator(".hljs-keyword").count()) > 0, true);
      assert.equal(await p.locator("table").count(), 1);
      assert(await p.locator("pre").filter({ hasText: "invalid syntax" }).isVisible());
      assert.equal(await p.locator("aside,.history").count(), 0);
      assert.equal(await p.locator("img[alt=Dot]").evaluate((x) => x.naturalWidth), 1);
      assert.equal(await p.locator("time").first().getAttribute("title"), "America/Los_Angeles");
      assert.equal(await p.evaluate(() => window.ran), undefined);
      assert(await p.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
      await p.evaluate(() => {
        window.unchanged = true;
      });
    }
    await a.stop();
    a = await client();
    const u = await b.call("preview_update", {
      ...body,
      title: "New title",
      markdown: body.markdown + "\n\nUpdated explanation.",
      revision: 1,
      id: created.id,
    });
    assert.equal(u.url, listed.url);
    assert.equal(u.revision, 2);
    await assert.rejects(a.call("preview_update", { ...body, id: created.id, revision: 1 }), /stale/);
    for (const p of pages) {
      await p.getByText("New title", { exact: true }).waitFor();
      await p.locator("img.diagram").waitFor();
      await checkDiagram(p);
      assert.equal(await p.getByText("Updated explanation.", { exact: true }).count(), 1);
      assert.equal(await p.evaluate(() => window.unchanged), true);
      assert.equal(p.url(), u.url);
    }
    await server.stop();
    assert.equal((await b.call("preview_list")).previews[0].url, created.path);
    server = await serve(new URL(base).port);
    assert.equal((await b.call("preview_list")).previews[0].url, u.url);
    assert((await (await fetch(u.url)).text()).includes("Updated explanation."));
    await a.call("preview_remove", { id: created.id });
    await b.call("preview_remove", { id: created.id });
    for (const p of pages) await p.getByText("This preview has expired or was removed.").waitFor();
    await new Promise((resolve) =>
      setTimeout(resolve, Math.max(0, Date.parse(other.expires_at) - Date.now() + 100)),
    );
    assert.equal((await fetch(other.url)).status, 410);
    assert.deepEqual(requests, []);
    assert.deepEqual(errors, []);
    await require("./preview-diagrams.cjs")({browser, client: a});
    server = await require("./questions.cjs")({ browser, client, serve, body, a, base, server, root });
    await require("./mixed-files.cjs")({ browser, root, base, client: a });
    await require("./statuses.cjs")({ browser, root, base, client: a });
    await require("./batches.cjs")({ browser, root, base, client: a });
    await require("./planning.cjs")({ browser, root, base, client: a });
    await require("./effort.cjs")({ browser, root, base, client: a });
    await a.stop();
    await b.stop();
    await server.stop();
    require("node:child_process").execFileSync("bin/projmo", ["upgrade", "--effort-ranges", "--root", root]);
    a = await client();
    server = await serve();
    await require("./ranges.cjs")({ browser, root, base: server.base, client: a });
    await require("./reader-controls.cjs")({ browser, root, base: server.base, client: a });
    await require("./options-version.cjs")({ browser, base: server.base, client: a });
    await require("./themes.cjs")({ browser, base: server.base, client: a });
    await require("./languages.cjs")({ browser, base: server.base, client: a });
    await require("./tables.cjs")({ browser, root, base: server.base, client: a });
    await require("./batch-views.cjs")({ browser, root, base: server.base, client: a });
    await require("./reader-layout.cjs")({ browser, root, base: server.base, client: a });
    await a.stop();
    await server.stop();
    console.log(
      "PASS: desktop/mobile, offline rendering, MCP replacement, stale update, browser restart, expiry/removal.",
    );
  } finally {
    await browser?.close();
    for (const p of procs) if (p.exitCode === null) p.kill();
    fs.rmSync(tmp, { recursive: true, force: true });
  }
})().catch((e) => {
  console.error(e);
  process.exit(1);
});
