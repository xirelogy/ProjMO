const assert = require("node:assert/strict");
const fs = require("node:fs");

module.exports = async function checkRanges({ browser, root, base, client }) {
  const call = client.call;
  assert.equal((await call("project_status")).project_schema, 7);
  assert.deepEqual((await call("convert_effort", { value: "4h–6h" })).minutes, [240, 360]);
  const records = [];
  async function add(type, title, fields) {
    const r = await call("reserve_id", { type, title, request_id: "ranges-" + title });
    const body = r.template.replace("members: []\n", "").replace("implemented_by: []\n", "")
      .replace("---\n", "---\n" + fields + "\n");
    fs.writeFileSync(root + "/" + r.path, body);
    records.push({ path: r.path, reservation: r.reservation });
    return r.id;
  }
  const ids = [];
  for (const amount of ["[240, 360]", "[180, 300]", "120", "[120, 240]", "[60, 180]"]) {
    ids.push(await add("fix", "Range " + ids.length, "effort: " + amount));
  }
  const sub = await add("wave", "Shared", "members: [" + ids[0] + "]");
  const batch = await add("wave", "Bounded", "members: [" + [...ids, sub].join(", ") + "]");
  const forecast = await add("fix", "Forecast range", "effort: [240, 480]\nspent_effort: 360\nremaining_effort: [120, 240]");
  const approximate = await add("fix", "Partial", "effort: [240, 480]\nspent_effort: 360");
  const exhausted = await add("fix", "Exhausted", "effort: [240, 480]\nspent_effort: 480");
  await call("report_changes", { request_id: "accept-ranges", changes: records, reason: "Verify supplied bounds" });
  for (const [limit, assessment] of [["8h", "exceeds"], ["12h", "may_fit"], ["16h", "may_fit"], ["20h", "fits"]]) {
    const r = await call("workload", { ids: [batch, sub, ids[0]], limit });
    assert.equal(r.summary.contributions.length, 5);
    assert.deepEqual(r.summary.effort.minutes, [720, 1200]);
    assert.equal(r.assessment, assessment);
    if (limit === "16h") assert.deepEqual(r.balance_minutes, [-240, 240]);
  }
  const r = await call("workload", { ids: [forecast, approximate, exhausted], basis: "mixed", limit: "8h" });
  assert.equal(r.provisional, true);
  assert.deepEqual(r.summary.contributions[0].budget_balance, [-120, 120]);
  assert.deepEqual(r.summary.contributions[0].forecast_total, [480, 600]);
  assert.deepEqual(r.summary.planning_demand.approximate_minutes, [0, 120]);
  assert.equal(r.summary.planning_demand.exhausted, 1);
  for (const width of [1280, 390]) {
    const page = await browser.newPage({ viewport: { width, height: 880 } });
    page.setDefaultTimeout(4500);
    await page.goto(base + "/catalog/wave");
    assert.match(await page.locator('a.row[href="/docs/' + batch + '"] .effort').innerText(), /12h–20h/);
    await page.locator(".views").getByText("Kanban").click();
    await page.locator('a.plan-card[href="/docs/' + batch + '"] .effort').click();
    await page.getByRole("spinbutton", { name: "Available hours" }).fill("16");
    assert.match(await page.locator(".demand output").innerText(), /May fit · 4h over to 4h left/);
    assert(await page.locator(".estimate-bar").isVisible());
    await page.locator(".workload summary").click();
    assert.match(await page.locator(".contributions").innerText(), /4h–6h/);
    assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
    await page.goto(base + "/docs/" + forecast);
    assert.deepEqual(await page.locator(".effort-summary b").allTextContents(), ["4h–8h", "6h", "2h–4h", "8h–10h", "-2h–2h"]);
    await page.close();
  }
  console.log("PASS ranges, shared tasks, forecasts and limits through MCP and desktop/mobile reader");
  await require("./reservations.cjs")({ browser, root, base, call, batch, member: ids[0], sub });
};
