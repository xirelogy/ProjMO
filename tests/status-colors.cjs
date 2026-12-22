const assert = require("node:assert/strict");
const fs = require("node:fs");
const { contrast } = require("./themes.cjs");

module.exports = async function statusColors({ browser, client, serve, root }) {
  fs.mkdirSync(root);
  const agent = await client(root);
  const open = ["active", "blocked", "draft", "ready", "review", "deferred", "triage", "custom", "unknown"];
  const closed = ["done", "completed", "closed", "cancelled"];
  for (const [key, prefix, batch] of [["risk", "R", false], ["release", "REL", true]]) {
    const definition = {
      root: key + "/", batch, task: !batch, id: { prefix, digits: 2 },
      statuses: { open, closed },
    };
    await agent.call("catalog", { action: "add", kind: "type", key, definition });
    fs.mkdirSync(root + "/" + key);
  }
  const changes = [];
  async function add(type, status, extra = "") {
    const record = await agent.call("reserve_id", { type, title: type + " " + status, request_id: type + status });
    const body = record.template.replace("status: active", "status: " + status).replace("members: []", extra);
    fs.writeFileSync(root + "/" + record.path, body);
    changes.push({ path: record.path, reservation: record.reservation });
    return record.id;
  }
  const ids = {};
  for (const status of [...open, ...closed]) ids[status] = await add("risk", status);
  const parent = await add("release", "triage", "members: [" + ids.triage + "]");
  // A Markdown table enables register styling. It must leave generated
  // contribution badges (including type-specific colors) untouched.
  fs.appendFileSync(root + "/" + changes.at(-1).path, "\n\n| Status |\n|---|\n| triage |\n");
  const labels = ["**Active**", "Triage", "CUSTOM", "unknown", "constructor", "done", "—", "", "`active`", "![sample](sample.png)"];
  const table = "| Status |\n|---|\n" + labels.map((label) => "| " + label + " |").join("\n");
  fs.writeFileSync(root + "/register.md", table);
  await agent.call("report_changes", { changes, request_id: "badges", reason: "Compare reader badge colors" });
  await agent.stop();
  const server = await serve("0", root,
    "--kanban-map", "risk:triage=verification,red",
    "--kanban-map", "release:triage=ready,indigo",
    "--kanban-map", "risk:custom=progress,teal",
    "--kanban-map", "release:custom=ready,teal");
  for (const colorScheme of ["light", "dark"]) {
    const page = await browser.newPage({ colorScheme });
    page.setDefaultTimeout(4000);
    const visit = async (path) => {
      const response = await page.goto(server.base + path);
      assert.equal(response.status(), 200, path);
    };
    const colors = (locator) => locator.evaluate((el) => {
      const css = getComputedStyle(el);
      return [el.dataset.tone, css.color, css.backgroundColor];
    });
    const badge = (id) => page.locator(`a[href="/docs/${id}"] .status`);
    for (const width of [1280, 390, 320]) {
      await page.setViewportSize({ width, height: 850 });
      await visit("/all/view/kanban");
      const palette = {};
      for (const [status, id] of Object.entries(ids)) palette[status] = await colors(badge(id));
      assert.equal(palette.blocked[0], "red");
      assert.equal(await page.locator('[data-bucket="progress"] .status[data-status="blocked"]').count(), 1);
      assert.equal(await page.locator('[data-bucket="done"] .status').count(), 3);
      assert.deepEqual(palette.done, palette.completed);
      assert.deepEqual(palette.done, palette.closed);
      assert.deepEqual(palette.triage, palette.blocked);
      assert.equal(palette.custom[0], "teal");
      assert.equal(palette.unknown[0], "gray");
      const parentColors = await colors(badge(parent));
      assert.equal(parentColors[0], "indigo");
      await contrast(page);
      for (const path of ["/all/view/status", "/all"]) {
        await visit(path);
        for (const [status, id] of Object.entries(ids)) assert.deepEqual(await colors(badge(id)), palette[status]);
        assert.deepEqual(await colors(badge(parent)), parentColors);
      }
      await visit("/docs/" + parent);
      assert.deepEqual(await colors(page.locator("aside .status")), parentColors);
      assert.deepEqual(await colors(page.locator(".member .status")), palette.triage);
      assert.equal(await page.locator(".contributions .status").count(), 1);
      assert.deepEqual(await colors(page.locator(".contributions .status")), palette.triage);
      await page.locator(".workload summary").click();
      const badgeCell = page.locator(".contributions .status");
      const height = (await badgeCell.boundingBox()).height;
      await badgeCell.evaluate(el => { el.textContent = "verification"; });
      assert.equal((await badgeCell.boundingBox()).height, height);
      await badgeCell.evaluate(el => { el.textContent = "long-custom-status".repeat(4); });
      assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
      await visit("/docs/" + ids.triage);
      assert.deepEqual(await colors(page.locator("aside dd .status")), palette.triage);
      assert.deepEqual(await colors(page.locator("aside section a + .status")), parentColors);
      await visit("/files/register.md");
      const cells = page.locator("td .status");
      assert.deepEqual(await cells.allTextContents(), ["Active", "Triage", "CUSTOM", "unknown", "constructor", "done"]);
      assert.equal(await cells.first().locator("strong").textContent(), "Active");
      for (const [i, key] of ["active", "unknown", "custom", "unknown", "unknown", "done"].entries()) {
        assert.deepEqual(await colors(cells.nth(i)), palette[key]);
      }
      assert.equal(await page.locator("aside .status").count(), 0);
      await contrast(page);
    }
    await page.close();
  }
  assert.equal(fs.readFileSync(root + "/register.md", "utf8"), table);
  await server.stop();
  console.log("PASS badge colors, per-type overrides and ambiguous Markdown in both themes");
};
