// A single MCP call or document view should show even the nested task status.
const assert = require("node:assert/strict");
const fs = require("node:fs");

module.exports = async function checkBatches({ browser, root, base, client }) {
  for (const [key, prefix, batch] of [["wave", "WAV", true], ["fix", "FIX", false]]) {
    const definition = {
      root: key + "/", batch, id: { prefix, digits: 2 },
      statuses: { open: ["pending"], closed: ["resolved"] },
    };
    await client.call("catalog", { action: "add", kind: "type", key, definition });
    fs.mkdirSync(root + "/" + key);
  }
  const reserve = (type, title) =>
    client.call("reserve_id", { type, title, request_id: "reserve-" + title });
  const task = await reserve("fix", "Restore missing attachments");
  const child = await reserve("wave", "Verification");
  const parent = await reserve("wave", "Delivery");
  const changes = [];
  for (const [record, member] of [[parent, child], [child, task], [task, null]]) {
    let body = member
      ? record.template.replace("members: []", "members: [" + member.id + "]")
      : record.template.replace("pending", "resolved");
    if (record === parent) body = body.replace("type: wave", 'type: wave\ntarget_version: "2.10"');
    if (record === child) body = body.replace("type: wave", 'type: wave\ntarget_date: "2027-03-10"');
    fs.writeFileSync(root + "/" + record.path, body);
    changes.push({ path: record.path, reservation: record.reservation });
  }
  await client.call("report_changes", { request_id: "batches", changes, reason: "Plan delivery" });
  const { members } = await client.call("related", { path: parent.id });
  assert.deepEqual(members.map((m) => [m.id, m.status, m.parent_id]), [
    [child.id, "pending", parent.id], [task.id, "resolved", child.id],
  ]);
  for (const width of [1280, 390]) {
    const page = await browser.newPage({ viewport: { width, height: 850 } });
    page.setDefaultTimeout(5000);
    const scope = page.getByRole("navigation", { name: "Scope" });
    const filtered = base + "/catalog/wave/status/pending/sort/id-asc";
    await page.goto(filtered);
    assert.equal(await page.getByText("Scope", { exact: true }).count(), 0);
    await scope.getByText("By folder").click();
    assert.equal(page.url(), filtered + "/view/folders");
    await scope.getByText("Entire catalog").click();
    assert.equal(page.url(), filtered + "/view/flat");
    await page.goto(base + "/catalog/wave");
    assert.equal(await scope.locator("[aria-current]").innerText(), "Entire catalog");
    await scope.getByText("By folder").click();
    assert.equal(await scope.locator("[aria-current]").innerText(), "By folder");
    assert.equal(await page.locator(".row.item").count(), 2);
    await scope.getByText("Entire catalog").click();
    const columns = page.locator(".listing .labels span");
    assert.deepEqual(await columns.allTextContents(), ["Document", "Status", "Target version", "Target date"]);
    const delivery = page.locator('a.row[href="/docs/' + parent.id + '"]');
    const review = page.locator('a.row[href="/docs/' + child.id + '"]');
    assert.match(await delivery.innerText(), /2\.10/);
    assert.match(await review.innerText(), /2027-03-10/);
    if (width === 390) {
      assert.match(await delivery.innerText(), /Target version/);
      assert.match(await review.innerText(), /Target date/);
      assert.equal(await page.locator(".target.unset:visible").count(), 0);
    } else {
      const x = async (el) => (await el.boundingBox()).x;
      assert.equal(await x(columns.nth(2)), await x(delivery.locator(".target").first()));
      assert.equal(await x(columns.nth(3)), await x(review.locator(".target").last()));
    }
    assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
    await delivery.click();
    const section = page.getByRole("region", { name: "Batch members" });
    assert.deepEqual(await section.locator(".member .status").allTextContents(), ["pending", "resolved"]);
    assert.match(await section.innerText(), /1 task · 0 open · 1 closed/);
    assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
    await section.getByRole("link", { name: /Restore missing attachments/ }).click();
    assert.equal(page.url(), base + "/docs/" + task.id);
    await page.locator("aside section").filter({ hasText: "Member of" }).getByText(/Verification/).click();
    assert.equal(page.url(), base + "/docs/" + child.id);
    await page.close();
  }
  console.log("PASS batch targets, nested batches, member badges and parent links on desktop and mobile");
};
