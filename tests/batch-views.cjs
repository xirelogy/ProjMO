const assert = require("node:assert/strict");
const fs = require("node:fs");

module.exports = async function batchViews({ browser, root, base, client }) {
  const changes = [];
  async function add(type, title, fields) {
    const r = await client.call("reserve_id", { type, title, request_id: "views-" + title });
    const body = r.template.replace("members: []", fields).replace("implemented_by: []", fields);
    fs.writeFileSync(root + "/" + r.path, body + (type === "wave" ? "\n\nA long batch description.\n".repeat(50) : ""));
    changes.push({ path: r.path, reservation: r.reservation });
    return r.id;
  }
  const ids = [];
  for (let i = 1; i <= 60; i++) ids.push(await add("fix", "Member " + i, "effort: 60"));
  const batch = await add("wave", "Local switching", "members: [" + ids.join(", ") + "]");
  await client.call("report_changes", { changes, request_id: "views", reason: "Exercise batch switches" });
  const url = base + "/docs/" + batch;
  for (const width of [1280, 390]) {
    const page = await browser.newPage({ viewport: { width, height: 800 } });
    page.setDefaultTimeout(5000);
    let requests = 0;
    page.on("request", r => { if (r.isNavigationRequest()) requests++; });
    await page.goto(url);
    const views = page.locator(".members .views");
    const list = views.getByText("List", { exact: true });
    const kanban = views.getByText("Kanban", { exact: true });
    const board = page.locator(".members .board");
    const current = views.locator("[aria-current]");
    await page.locator(".workload summary").click();
    await views.evaluate(el => el.scrollIntoView({ block: "center" }));
    const top = (await views.boundingBox()).y;
    assert(await page.evaluate(() => scrollY > 1000));
    assert.equal(await board.isVisible(), false);
    for (let i = 0; i < 2; i++) {
      await kanban.click();
      assert.equal(page.url(), url + "/view/kanban");
      assert.equal(await current.innerText(), "Kanban");
      assert.equal(await page.locator(".bar a").evaluate(el => el.href), page.url());
      assert.equal(await board.locator(".plan-card:visible").count(), ids.length);
      assert.equal(await page.locator(".member:visible").count(), 0);
      assert(Math.abs((await views.boundingBox()).y - top) < 2);
      await list.press("Enter");
      assert.equal(await current.innerText(), "List");
      assert.equal(await board.isVisible(), false);
      assert.equal(await page.locator(".members .grouping").isVisible(), false);
      assert.equal(await page.locator(".member:visible").count(), ids.length);
      assert(Math.abs((await views.boundingBox()).y - top) < 2);
    }
    await page.goBack();
    assert.equal(await current.innerText(), "Kanban");
    await page.goForward();
    assert.equal(await current.innerText(), "List");
    assert(await page.locator(".workload details[open]").isVisible());
    assert.equal(requests, 1);
    await page.goto(url + "/view/status");
    await list.click();
    await kanban.click();
    assert.equal(page.url(), url + "/view/status");
    assert.equal(await page.locator(".members .grouping [aria-current]").innerText(), "By status");
    await page.reload();
    assert(await board.isVisible());
    if (width === 1280) {
      await page.setViewportSize({ width: 1920, height: 800 });
      assert((await board.boundingBox()).width > 1300);
      assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
    }
    await page.close();
  }
  const plain = await browser.newPage({ javaScriptEnabled: false });
  await plain.goto(url);
  await plain.locator(".members .views").getByText("Kanban").click();
  assert.equal(plain.url(), url + "/view/kanban");
  assert(await plain.locator(".member-board").isVisible());
  await plain.locator(".members .views").getByText("List").click();
  assert(await plain.locator(".member-list").isVisible());
  await plain.close();
  console.log("PASS batch views, scroll, history, expanded details and fallback with 60 members");
};
