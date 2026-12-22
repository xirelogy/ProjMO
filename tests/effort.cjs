const assert = require("node:assert/strict");
const fs = require("node:fs");

module.exports = async function checkEffort({ browser, root, base, client }) {
  const { definition } = await client.call("catalog", { action: "show", kind: "type", key: "fix" });
  await client.call("catalog", { action: "update", kind: "type", key: "fix", definition: { ...definition, task: true } });
  const closed = await browser.newPage();
  await closed.goto(base + "/docs/WAV-02");
  assert.match(await closed.locator(".workload").innerText(), /No effort recorded\./);
  assert.equal(await closed.locator(".workload .demand, .workload .warning").count(), 0);
  await closed.locator(".workload summary").click();
  assert.equal(await closed.locator(".contributions tbody tr").count(), 1);
  await closed.close();
  const path = "fix/restore-missing-attachments.md";
  const original = fs.readFileSync(root + "/" + path, "utf8");
  fs.writeFileSync(root + "/" + path, original.replace("---\n", "---\neffort: 300\nspent_effort: 240\nremaining_effort: 120\n"));
  await client.call("report_changes", { request_id: "record-effort", reason: "Record engineering time", changes: [{ path, base_version: "v2" }] });
  const { balance_minutes, summary } = await client.call("workload", { ids: ["WAV-02", "FIX-01"], limit: "8h" });
  assert.equal(balance_minutes, 180);
  assert.equal(summary.contributions.length, 1);
  assert.equal(summary.forecast_total.minutes, 360);
  for (const width of [1280, 390]) {
    const p = await browser.newPage({ viewport: { width, height: 860 } });
    p.setDefaultTimeout(4000);
    await p.goto(base + "/catalog/wave");
    const first = p.locator('a.row[href="/docs/WAV-02"] .effort');
    assert.match(await first.innerText(), /5h estimated · 4h spent · 2h remaining/);
    await p.locator(".views").getByText("Kanban").click();
    await p.locator('a.plan-card[href="/docs/WAV-02"] .effort').click();
    assert.equal(await p.locator(".demand").count(), 0);
    assert.deepEqual(await p.locator(".effort-summary b").allTextContents(), ["5h", "4h", "2h", "6h", "1h"]);
    await p.locator(".workload summary").click();
    assert.deepEqual(await p.locator(".contributions td:nth-child(n+3)").allInnerTexts().then(values => values.map(v => v.split("\n").pop())), ["5h", "4h", "2h"]);
    assert(await p.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
    await p.locator(".workload details a").first().click();
    assert.equal(p.url(), base + "/docs/FIX-01");
    assert.equal(await p.locator(".workload details").count(), 0);
    assert.deepEqual(await p.locator(".effort-summary b").allTextContents(), ["5h", "4h", "2h", "6h", "1h"]);
    await p.close();
  }
  console.log("PASS engineering hours in list, board, nested batch and task views");

  const changes = [];
  const add = async (type, title, fields) => {
    const r = await client.call("reserve_id", { type, title, request_id: "mix-" + title });
    const body = r.template.replace("members: []\n", "").replace("implemented_by: []\n", "").replace("---\n", "---\n" + fields + "\n");
    fs.writeFileSync(root + "/" + r.path, body);
    changes.push({ path: r.path, reservation: r.reservation });
    return r.id;
  };
  const a = await add("fix", "Scope", "effort: 240\npriority: 10");
  const b = await add("fix", "Build", "effort: 480\nspent_effort: 360\nremaining_effort: 180\npriority: 2");
  const c = await add("fix", "Test", "effort: 360\nspent_effort: 240\npriority: 1");
  const investigation = await add("fix", "Investigate", "effort: 120\nspent_effort: 60\nremaining_effort: 60\nimplemented_by: [" + b + "]");
  const missing = await add("fix", "Review", "");
  const zero = await add("fix", "Sign off", "remaining_effort: 0");
  const sub = await add("wave", "Subset", "priority: 10\nmembers: [" + c + "]");
  const batch = await add("wave", "Mixed", "priority: 2\nmembers: [" + [a, b, c, sub].join(", ") + "]");
  await client.call("report_changes", { request_id: "mixed-scope", changes, reason: "Compare supplied and approximate hours" });
  const mixed = await client.call("workload", { ids: [batch, sub], limit: "8h", basis: "mixed" });
  assert.equal(mixed.known_balance_minutes, 60);
  assert.equal(mixed.balance_minutes, -60);
  const accepted = await client.call("related", { path: batch });
  assert.equal(accepted.priority, 2);
  assert.deepEqual(accepted.members.map(m => m.priority), [10, 2, 1, 10, 1]);
  assert.deepEqual(accepted.workload, mixed.summary);
  for (const width of [1280, 390]) {
    const p = await browser.newPage({ viewport: { width, height: 930 } });
    p.setDefaultTimeout(5000);
    await p.goto(base + "/catalog/wave");
    await p.getByLabel("Sort order").selectOption("priority");
    await p.getByRole("button", { name: "Apply" }).click();
    assert.equal(p.url(), base + "/catalog/wave/sort/priority");
    assert.deepEqual(await p.locator(".row.item .priority").allTextContents(), ["P2", "P10"]);
    await p.locator(".views").getByText("Kanban").click();
    assert.deepEqual(await p.locator(".plan-card .priority").allTextContents(), ["P2", "P10"]);
    await p.locator('a.plan-card[href="/docs/' + batch + '"]').click();
    assert.equal(await p.locator("aside .priority").innerText(), "P2");
    assert.deepEqual(await p.locator(".member .priority").allTextContents(), ["P10", "P2", "P1", "P10", "P1"]);
    assert.deepEqual(await p.locator(".demand-values b").allTextContents(), ["7h", "2h", "9h"]);
    await p.goto(base + "/docs/"+batch+"/view/kanban");
    assert.deepEqual(await p.locator(".members .plan-card .priority").allTextContents(),["P1","P2","P10"]);
    await p.goto(base + "/docs/"+batch);
    assert.deepEqual(await p.locator(".member .priority").allTextContents(), ["P10", "P2", "P1", "P10", "P1"]);
    const limit = p.getByRole("spinbutton", { name: "Available hours" });
    assert.equal(await limit.inputValue(), "8");
    assert.match(await p.locator(".demand output").innerText(), /1h left .*1h over .*provisional/);
    await limit.press("ArrowUp");
    assert.equal(await limit.inputValue(), "9");
    assert.match(await p.locator(".demand output").innerText(), /exact fit including approximations/);
    await limit.fill("0.001");
    assert.match(await p.locator(".demand output").innerText(), /whole minutes/);
    await limit.fill("8");
    await p.locator(".workload summary").click();
    assert.match(await p.locator(".workload details").innerText(), /6h estimated − 4h spent = 2h/);
    const table = p.locator(".contributions");
    const labels = ["Estimated", "Spent", "Remaining"];
    assert.equal(await p.locator(".workload .views").count(), 0);
    assert.equal(await p.locator(".members .views").count(), 1);
    assert.equal(await table.locator("tbody tr").count(), 3);
    assert.deepEqual(await table.locator("thead th:visible").allTextContents(), width === 390 ? [] : ["Task", "Status", ...labels]);
    if (width === 1280) {
      const widths = () => table.locator("thead th").evaluateAll(headers =>
        headers.map(cell => cell.getBoundingClientRect().width));
      const original = await widths();
      await p.setViewportSize({ width: 1500, height: 930 });
      const wider = await widths();
      assert.deepEqual(wider.slice(1), original.slice(1));
      assert(wider[0] > original[0]);
      assert(wider[0] > (await table.boundingBox()).width / 2);
      await p.setViewportSize({ width, height: 930 });
    }
    const rightEdges = cells => cells.evaluateAll(nodes => nodes.map(el => el.getBoundingClientRect().right));
    const columns = await rightEdges(table.locator("thead th:nth-child(n+3)"));
    for (const [id, priority, hours] of [[a, "P10", ["4h", "—", "—"]], [b, "P2", ["8h", "6h", "3h"]], [c, "P1", ["6h", "4h", "—"]]]) {
      const row = table.locator("tbody tr").filter({ has: p.locator('a[href="/docs/' + id + '"]') });
      assert.equal(await row.locator(".priority").innerText(), priority);
      assert(await row.locator("td:nth-child(2) .status").isVisible());
      const badge = await row.locator(".status").boundingBox();
      const task = await row.locator("th").boundingBox();
      assert(badge.x >= task.x + task.width - 1);
      if (width === 1280) {
        const heading = await table.locator('th[scope="col"]').nth(1).boundingBox();
        assert(badge.x >= heading.x && badge.x < heading.x + heading.width);
      }
      const cells = row.locator("td:nth-child(n+3)");
      if (width === 390) {
        assert.deepEqual(await row.locator("td small:visible").allTextContents(), labels);
      } else {
        assert.deepEqual(await rightEdges(cells), columns);
      }
      assert.deepEqual((await cells.allInnerTexts()).map(v => v.split("\n").pop()), hours);
    }
    if (process.env.PROJMO_TEST_SCREENSHOTS) {
      await p.locator(".workload").screenshot({path: process.env.PROJMO_TEST_SCREENSHOTS + "/mixed-" + width + ".png"});
    }
    assert(await p.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
    await p.goto(base + "/all/sort/priority");
    assert.equal(await p.locator(".row.item").first().getAttribute("href"), "/docs/" + c);
    await p.locator(".row.item").first().click();
    assert.equal(await p.locator("aside .priority").first().innerText(), "P1");
    assert.deepEqual(await p.locator(".demand-values b").allTextContents(), ["0h", "2h", "2h"]);
    assert.equal(await p.locator(".workload details").count(), 0);
    await p.goto(base + "/docs/" + investigation);
    assert.deepEqual(await p.locator(".effort-summary b").allTextContents(), ["10h", "7h", "4h", "11h", "3h"]);
    await p.locator(".workload summary").click();
    assert.equal(await table.locator("tbody tr").count(), 2);
    assert.equal(await table.locator('a[href="/docs/' + investigation + '"]').count(), 0);
    const own = table.locator("tbody tr").filter({ hasText: "Own effort" });
    assert.deepEqual((await own.locator("td:nth-child(n+3)").allInnerTexts()).map(v => v.split("\n").pop()), ["2h", "1h", "1h"]);
    await table.getByRole("link", { name: /Build/ }).click();
    assert.equal(p.url(), base + "/docs/" + b);
    assert.equal(await p.locator(".workload details").count(), 0);
    await p.goto(base + "/docs/" + missing);
    assert.match(await p.locator(".workload").innerText(), /No effort recorded\./);
    assert.match(await p.locator(".effort-note .warning").innerText(), /Planning demand is unknown/);
    assert.equal(await p.locator(".demand").count(), 0);
    await p.goto(base + "/docs/" + zero);
    assert.deepEqual(await p.locator(".demand-values b").allTextContents(), ["0h"]);
    assert.doesNotMatch(await p.locator(".workload").innerText(), /No effort recorded/);
    await p.goto(base + "/docs/" + a);
    await limit.fill("0");
    assert.equal(await p.locator(".demand output").innerText(), "4h over");
    const line = await p.locator(".demand h3, .demand-values b, .demand input, .demand output")
      .evaluateAll(nodes => nodes.map(el => el.getBoundingClientRect()));
    assert.equal(line.length, 4);
    if (width === 1280) {
      assert(Math.max(...line.map(r => r.top)) < Math.min(...line.map(r => r.bottom)));
    }
    assert(await p.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
    await limit.fill("");
    assert.equal(await p.locator(".demand output").textContent(), "");
    await p.close();
  }
  await client.call("catalog", { action: "effort", effort: { hours_per_day: 7.5, rounding_minutes: 1, rounding: "up" } });
  const page = await browser.newPage();
  await page.goto(base + "/docs/" + a);
  const hours = page.getByRole("spinbutton", { name: "Available hours" });
  assert.equal(await hours.inputValue(), "7.5");
  assert.equal(await page.locator(".demand output").innerText(), "3.5h left");
  await hours.fill("");
  assert.equal(await page.locator(".demand output").textContent(), "");
  await page.reload();
  assert.equal(await hours.inputValue(), "7.5");
  await page.close();
  console.log("PASS priority order, project day defaults and temporary mixed demand on desktop and mobile");
};
