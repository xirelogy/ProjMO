// Exercise grouped and exact filters against the same PMO and MCP as the reader.
const assert = require("node:assert/strict");
const fs = require("node:fs");

module.exports = async function checkStatuses({ browser, root, base, client }) {
  const definition = {
    root: "tickets/",
    statuses: { open: ["draft", "pending", "deferred"], closed: ["done"] },
  };
  await client.call("catalog", { action: "add", kind: "type", key: "ticket", definition });
  fs.mkdirSync(root + "/tickets");
  const statuses = ["draft", "pending", "deferred", "done"];
  const changes = statuses.map((status) => {
    const path = "tickets/" + status + ".md";
    const body = "---\ntype: ticket\nstatus: " + status + "\n---\n# Ticket " + status +
      "\n\n| Name | Status |\n| --- | --- |\n| Example | " + status + " |\n";
    fs.writeFileSync(root + "/" + path, body);
    return { path };
  });
  await client.call("report_changes", { changes, request_id: "tickets", reason: "Check status badges" });
  assert.equal((await client.call("search", { status_category: "open" })).results.length, 3);
  for (const width of [1280, 390]) {
    const page = await browser.newPage({ viewport: { width, height: 850 } });
    page.setDefaultTimeout(5000);
    await page.goto(base + "/");
    const card = page.locator('a[href="/catalog/ticket"]');
    assert.equal(await card.locator(".open-count").textContent(), "3 open");
    await card.click();
    const tabs = page.getByRole("navigation", { name: "Status category" });
    await tabs.getByText("Open 3", { exact: true }).click();
    assert.equal(await page.locator(".row.item .status").count(), 3);
    await page.getByLabel("Record status").selectOption("deferred");
    await page.getByRole("button", { name: "Search" }).click();
    const list = base + "/catalog/ticket/category/open/status/deferred";
    assert.equal(page.url(), list);
    await page.getByRole("button", { name: "Refresh" }).click();
    assert.equal(page.url(), list);
    const badge = page.locator(".item .status");
    assert.equal(await badge.textContent(), "deferred");
    const color = await badge.evaluate((el) => getComputedStyle(el).backgroundColor);
    await badge.click();
    const meta = page.locator("aside .status");
    assert.equal(await meta.textContent(), "deferred");
    assert.equal(await meta.getAttribute("data-category"), "open");
    assert.equal(await meta.evaluate((el) => getComputedStyle(el).backgroundColor), color);
    assert.equal(await page.locator("td .status").textContent(), "deferred");
    assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
    await page.getByRole("navigation").getByText("Ticket", { exact: true }).click();
    assert.equal(page.url(), list);
    await page.getByText("Clear filters").click();
    await tabs.getByText("Closed 1", { exact: true }).click();
    assert.equal(await badge.textContent(), "done");
    assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
    await page.close();
  }
  console.log("PASS category counts, exact filters, badges, refresh and breadcrumb on desktop and mobile");
};
