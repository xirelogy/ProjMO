// Run from preview-browser.cjs with its disposable PMO and loopback server.
const assert = require("node:assert/strict");
const fs = require("node:fs");

module.exports = async function checkFiles({ browser, root, base, client }) {
  await client.call("catalog", {
    action: "add", kind: "fallback", key: "runs", definition: { root: "runs/" },
  });
  const dir = "runs/Team A/nightly/";
  fs.mkdirSync(root + "/" + dir, { recursive: true });
  const context = await browser.newContext();
  const page = await context.newPage();
  const png = await page.screenshot();
  const markup = [
    '<meta http-equiv="refresh" content="0;url=https://example.invalid/redirect">',
    '<h2 onclick="window.ran=true">Passed</h2>',
    '<script>window.ran=true</script><img src="https://example.invalid/image">',
    '<iframe src="/all"></iframe><style>@import "https://example.invalid/style"</style>',
  ].join("\n");
  const literal = "log\n  <em>literal</em>\n";
  const files = {
    "chart.png": png,
    "report.html": markup,
    "read.md": "# Check\n![Graph](chart.png)\n[Report](report.html)",
    "paper.pdf": "%PDF-1.4",
    "test.txt": literal, "config.yml": literal, "config.yaml": literal, "input.json": literal,
  };
  for (const [name, bytes] of Object.entries(files)) fs.writeFileSync(root + "/" + dir + name, bytes);
  await client.call("report_changes", {
    request_id: "snapshot", reason: "Verify archived evidence",
    changes: Object.keys(files).map((name) => ({ path: dir + name })),
  });
  const before = await client.call("check");
  const unexpected = [];
  await context.route("**/*", (route) => {
    const url = route.request().url();
    if (url.startsWith(base + "/") && !url.endsWith("/all")) return route.continue();
    unexpected.push(url);
    return route.abort();
  });
  context.setDefaultTimeout(5000);
  for (const width of [1280, 390]) {
    await page.setViewportSize({ width, height: 860 });
    await page.goto(base + "/containers/runs");
    await page.getByText("Team A", { exact: true }).click();
    await page.getByText("nightly", { exact: true }).click();
    const list = base + "/containers/runs/folders/Team%20A/nightly";
    assert.equal(page.url(), list);
    await page.getByRole("button", { name: "Refresh" }).click();
    assert.equal(page.url(), list);
    await page.locator("strong", { hasText: "chart.png" }).click();
    const img = page.locator(".document img");
    await img.evaluate((i) => i.decode());
    assert(await img.evaluate((i) => i.naturalWidth === 1280 && i.clientWidth <= i.parentElement.clientWidth));
    assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
    await page.locator("nav").getByText("nightly", { exact: true }).click();
    assert.equal(page.url(), list);
    const scope = page.getByRole("navigation", { name: "Scope" });
    const selected = scope.locator("[aria-current=page]");
    assert.equal(await selected.innerText(), "By folder");
    await scope.getByText("Entire catalog").press("Enter");
    assert.equal(await selected.innerText(), "Entire catalog");
    assert.equal(page.url(), base + "/containers/runs/view/flat");
    await page.goBack();
    assert.equal(page.url(), list);
    assert.equal(await selected.innerText(), "By folder");
    await page.goForward();
    assert.equal(await selected.innerText(), "Entire catalog");
    await scope.getByText("By folder").click();
    assert.equal(await selected.innerText(), "By folder");
    assert.equal(await page.locator(".row.folder").count(), 1);
    await scope.getByText("Entire catalog").click();
    await page.waitForLoadState("domcontentloaded");
    assert.equal(await page.locator(".row.item").count(), Object.keys(files).length);
    await page.locator("strong", { hasText: "Check" }).click();
    await img.evaluate((i) => i.decode());
    await page.getByText("Report", { exact: true }).click();
    const original = page.url();
    assert.equal(await page.locator(".document code").textContent(), markup);
    assert.equal(await page.evaluate(() => window.ran), undefined);
    const tab = context.waitForEvent("page");
    await page.getByText("Open rendered HTML", { exact: false }).click();
    const view = await tab;
    await view.getByText("Passed", { exact: true }).waitFor();
    assert(await view.evaluate(() => !window.opener && !window.ran && window.origin === "null"));
    assert.equal(await view.locator("script,iframe,img,style,[onclick]").count(), 0);
    await view.close();
    assert.equal(page.url(), original);
    assert.equal(await page.locator(".document code").textContent(), markup);
    assert(await page.locator(".history").getByText("Verify archived evidence").isVisible());
    assert(await page.locator("aside").getByText(dir + "read.md").isVisible());
    for (const name of ["test.txt", "input.json", "config.yaml", "config.yml"]) {
      await page.goto(base + "/files/" + dir + name);
      assert.equal(await page.locator(".document code").textContent(), literal);
    }
    await page.goto(base + "/files/" + dir + "paper.pdf");
    const download = page.waitForEvent("download");
    await page.getByText("Download original").click();
    assert.equal(fs.readFileSync(await (await download).path(), "utf8"), files["paper.pdf"]);
  }
  await context.close();
  assert.deepEqual(unexpected, []);
  assert.deepEqual(await client.call("check"), before);
  console.log("PASS recursive folders, images, source, isolated HTML and downloads on desktop and mobile");
};
