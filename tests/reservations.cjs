const assert = require("node:assert/strict");
const fs = require("node:fs");

module.exports = async function checkReservations({ browser, root, base, call, batch, member, sub }) {
  const before = await call("project_status");
  const read = (path) => call("read", { path });
  const reserve = async (id, purpose) => {
    const doc = await read(id);
    assert.deepEqual(doc.reservations, []);
    const r = await call("reserve", {
      targets: [doc.path],
      revisions: { [id]: doc.reservation_revision },
      purpose,
      reason: "Treat <b>this</b> as text.",
      request_id: "reserve-" + id,
    });
    assert.equal(r.reserved, true);
    assert.deepEqual(r.reservation.targets, [id]);
    return r;
  };
  const task = await reserve(member, "inspect");
  const file = "runs/Team A/nightly/read.md";
  const targets = [batch, file];
  const { revisions } = await call("reservations", { targets });
  const plan = await call("reserve", {
    targets, revisions, purpose: "plan", reason: "Review both documents.", request_id: "reserve-plan",
  });
  assert(plan.reserved);
  const doc = await read(member);
  const search = await call("search", { query: "Range 0" });
  for (const row of [
    doc, await call("guide", { path: doc.path }), await call("related", { path: member }),
    search.results.find((row) => row.path === doc.path),
  ]) {
    assert.equal(row.reservation_target, member);
    assert.equal(row.reservation_revision, task.revisions[member]);
    assert.deepEqual(row.reservations, [task.reservation]);
  }
  assert.deepEqual((await read(sub)).reservations, []);
  const page = await browser.newPage({ hasTouch: true });
  page.setDefaultTimeout(4000);
  const items = page.locator(".local-activity li");
  const toggle = page.locator(".local-activity summary");
  for (const width of [1280, 390]) {
    await page.setViewportSize({ width, height: 880 });
    await page.goto(base);
    assert.equal(await items.count(), 2);
    assert.equal(await toggle.innerText(), "Reservations (2)");
    assert(!(await items.first().isVisible()));
    assert((await toggle.boundingBox()).height < 52);
    await toggle.press("Enter");
    assert(await items.first().isVisible());
    await toggle.press("Space");
    assert(!(await items.first().isVisible()));
    await toggle.tap();
    assert.deepEqual((await items.locator("strong").allTextContents()).sort(), ["inspect", "plan"]);
    await page.getByRole("link", { name: file, exact: true }).click();
    assert.equal(page.url(), base + "/files/" + encodeURI(file));
    await toggle.click();
    assert.equal(await items.locator("strong").count(), 0);
    assert.match(await items.innerText(), /Review both documents\.\s+Also reserved/);
    assert(!(await items.innerText()).includes(file));
    assert.deepEqual(await items.locator("a").allTextContents(), [batch]);
    await items.locator("a").click();
    assert.equal(page.url(), base + "/docs/" + batch);
    await toggle.click();
    assert.deepEqual(await items.locator("a").allTextContents(), [file]);
    await page.goto(base);
    await toggle.click();
    await page.getByRole("link", { name: member, exact: true }).click();
    assert.equal(page.url(), base + "/docs/" + member);
    assert.equal(await items.count(), 1);
    assert.equal(await toggle.innerText(), "Reservations (1)");
    await toggle.click();
    const text = await items.innerText();
    assert(!text.includes(member) && !text.includes("inspect") && !text.includes("Also reserved"));
    assert.equal(await items.locator("strong, a").count(), 0);
    assert(text.includes("PID " + before.reservation_holder_pid));
    assert(text.includes("Treat <b>this</b> as text."));
    assert.match(text, /\d+ min left/);
    assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
    await page.goto(base + "/docs/" + sub);
    assert.equal(await items.count(), 0);
  }
  for (const r of [plan, task]) {
    await call("release_reservation", {
      reservation_id: r.reservation_id, reason: "Done", request_id: "finish-" + r.reservation_id,
    });
  }
  await page.goto(base);
  assert.equal(await items.count(), 0);
  await page.getByText("Reservations (0)").waitFor();
  assert.equal((await call("project_status")).events, before.events);
  const ignore = root + "/.projmo/.gitignore";
  const saved = fs.readFileSync(ignore);
  try {
    fs.writeFileSync(ignore, "# private storage unavailable\n");
    await page.reload();
    assert.match(await page.locator("body").innerText(), /Reservations unavailable/);
    assert.equal(await page.getByText("Reservations (0)").count(), 0);
  } finally {
    fs.writeFileSync(ignore, saved);
  }
  await page.close();
  console.log("PASS direct reservations by ID and path, reader visibility, escaping and local storage warning");
};
