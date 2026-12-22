const assert = require("node:assert/strict");
const fs = require("node:fs");

async function checkCardHover(card) {
  await card.hover();
  assert(await card.evaluate((el) => el.matches(":hover")));
  assert.equal(await card.evaluate((el) => getComputedStyle(el).textDecorationLine), "none");
}

module.exports = async function checkPlanning({ browser, root, base, client }) {
  const changes = [];
  const dates = ["2027-03-10", "2027-03-11", "2027-03-10"];
  for (const [i, status] of ["pending", "deferred", "done"].entries()) {
    const path = "tickets/" + status + ".md";
    const original = fs.readFileSync(root + "/" + path, "utf8");
    fs.writeFileSync(root + "/" + path, original.replace("type: ticket", 'type: ticket\nplanned_date: "' + dates[i] + '"'));
    changes.push({ path, base_version: "v1" });
  }
  for (const [path, field] of [["wave/delivery.md", "target_date"], ["wave/verification.md", "planned_date"], ["fix/restore-missing-attachments.md", "planned_date"]]) {
    const original = fs.readFileSync(root + "/" + path, "utf8");
    fs.writeFileSync(root + "/" + path, original.replace("---\n", '---\n' + field + ': "2027-03-10"\n'));
    changes.push({ path, base_version: "v1" });
  }
  await client.call("report_changes", { request_id: "calendar", changes, reason: "Plan two days" });
  const planned = await client.call("search", { planned_date: "2027-03-10" });
  assert.deepEqual(planned.results.map((r) => r.status).sort(), ["done", "pending", "pending", "resolved"]);
  const waves = await client.call("search", { planned_date: "2027-03-10", type: "wave" });
  assert.deepEqual(waves.results.map((row) => row.id), ["WAV-01"]);
  for (const [width, timezoneId] of [[1280, "America/Los_Angeles"], [390, "Asia/Tokyo"]]) {
    const page = await browser.newPage({ viewport: { width, height: 840 }, timezoneId });
    page.setDefaultTimeout(4000);
    await page.clock.install({ time: new Date("2027-03-11T07:59:00Z") });
    // All files must use the workflow even when search hides other types.
    await page.goto(base + "/all/search/Ticket/view/kanban");
    assert.equal(await page.locator(".scopes").count(), 0);
    const workflow = ["Backlog", "Ready", "In Progress", "Verification", "Done", "Deferred"];
    assert.deepEqual(await page.locator(".lane h3 span").allTextContents(), workflow);
    await page.getByRole("link", {name: "By status", exact: true}).click();
    assert.equal(page.url(), base + "/all/search/Ticket/view/status");
    const stages = ["draft", "pending", "deferred", "done"];
    assert.deepEqual(await page.locator(".lane h3 span").allTextContents(), stages);
    await page.locator(".lane-cards").first().focus();
    for (const stage of stages.slice(1)) {
      await page.keyboard.press("ArrowRight");
      assert.equal(await page.locator(".lane:focus-within h3 span").innerText(), stage);
    }
    await page.goto(base + "/catalog/ticket");
    const views = page.getByRole("navigation", { name: "View" });
    await views.getByText("Kanban").click();
    assert.equal(page.url(), base + "/catalog/ticket/view/kanban");
    const grouping = page.locator(".grouping [aria-current]");
    assert.equal(await grouping.innerText(), "Workflow");
    assert.deepEqual(await page.locator(".lane h3 span").allTextContents(), workflow);
    await page.getByRole("link", { name: "By status", exact: true }).click();
    await page.reload();
    assert.equal(await grouping.innerText(), "By status");
    assert.deepEqual(await page.locator(".lane h3 span").allTextContents(), stages);
    await page.goBack();
    assert.equal(await grouping.innerText(), "Workflow");
    assert.equal(await page.locator(".board .plan-card").count(), 4);
    assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
    const pending = page.locator(".plan-card").filter({ hasText: "Ticket pending" });
    await checkCardHover(pending);
    await pending.click();
    await page.getByRole("navigation", { name: "Breadcrumb" }).getByText("Ticket", { exact: true }).click();
    assert.equal(page.url(), base + "/catalog/ticket/view/kanban");
    const filter = page.locator(".today-filter");
    const cards = page.locator(".board .plan-card strong");
    const rows = page.locator(".listing .row.item strong");
    const west = timezoneId.startsWith("America");
    const tasks = west ? ["Ticket done", "Ticket pending"] : ["Ticket deferred"];
    const ready = (date = west ? dates[0] : dates[1]) =>
      page.locator('[data-day="' + date + '"]:not([aria-busy])').waitFor();
    assert.deepEqual(await views.getByRole("link").allTextContents(), ["List", "Kanban"]);
    await filter.click();
    await ready();
    assert.equal(page.url(), base + "/catalog/ticket/planned/today/view/kanban");
    assert.deepEqual((await cards.allTextContents()).sort(), tasks);
    await checkCardHover(page.locator(".board .plan-card").first());
    await views.getByText("List").click();
    await ready();
    assert.equal(page.url(), base + "/catalog/ticket/planned/today");
    assert.deepEqual(await rows.allTextContents(), tasks);
    assert.equal(await cards.count(), 0);
    await checkCardHover(page.locator(".row.item").first());
    assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
    await page.getByRole("button", { name: "Refresh" }).click();
    await ready();
    assert.deepEqual(await rows.allTextContents(), tasks);
    assert.deepEqual(await page.locator(".categories b").allTextContents(), west ? ["1", "1", "2"] : ["1", "0", "1"]);
    await page.locator(".categories").getByText(/Closed/).click();
    await ready();
    assert.deepEqual(await rows.allTextContents(), west ? ["Ticket done"] : []);
    await views.getByText("Kanban").click();
    await ready();
    assert.equal(page.url(), base + "/catalog/ticket/category/closed/planned/today/view/kanban");
    assert.deepEqual(await cards.allTextContents(), west ? ["Ticket done"] : []);
    await filter.click();
    assert.equal(page.url(), base + "/catalog/ticket/category/closed/view/kanban");
    await page.goto(base + "/docs/WAV-02");
    await views.getByText("Kanban").click();
    assert.equal(await cards.count(), 1);
    await filter.click();
    await ready();
    assert.equal(page.url(), base + "/docs/WAV-02/planned/today/view/kanban");
    assert.equal(await cards.count(), west ? 2 : 0);
    assert.deepEqual(await page.locator(".lane h3 b").allTextContents(), west ? ["0", "1", "0", "0", "1"] : []);
    await views.getByText("List").click();
    await ready();
    assert.equal(page.url(), base + "/docs/WAV-02/planned/today");
    assert.deepEqual(await page.locator(".member .status").allTextContents(), west ? ["pending", "resolved"] : []);
    await filter.click();
    assert.equal(page.url(), base + "/docs/WAV-02");
    await page.goto(base + "/docs/WAV-02/view/today");
    await ready();
    assert.equal(page.url(), base + "/docs/WAV-02/planned/today");
    await page.goto(base + "/catalog/wave/view/today");
    await ready();
    assert.equal(page.url(), base + "/catalog/wave/planned/today");
    assert.deepEqual(await rows.allTextContents(), west ? ["WAV-01 — Verification"] : []);
    if (west) assert.match(await page.locator(".row.item .target").last().innerText(), /2027-03-10/);
    await page.goto(base);
    await page.getByText("Planned today").click();
    await ready();
    assert.equal(page.url(), base + "/all/planned/today");
    assert.equal(await rows.count(), west ? 4 : 1);
    if (west) {
      await page.clock.fastForward(65000);
      await ready(dates[1]);
      assert.deepEqual(await rows.allTextContents(), ["Ticket deferred"]);
    }
    await page.getByText("Clear filters").click();
    assert.equal(page.url(), base + "/all");
    await page.close();
  }
  console.log("PASS planning views, filters, nested membership, two time zones and midnight");
};
