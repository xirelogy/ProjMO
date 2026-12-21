const assert = require("node:assert/strict");
const fs = require("node:fs");

module.exports = async function readerLayout({ browser, base, root, client }) {
  // Keep the generated board in its own scope. Use separate status columns with very different lengths.
  await client.call("catalog", {
    action: "add",
    kind: "type",
    key: "flow",
    definition: {
      root: "flow/",
      id: { prefix: "FL", digits: 3 },
      statuses: { open: ["Working"], closed: ["Finished"] },
    },
  });
  fs.mkdirSync(root + "/flow");
  for (let i = 1; i <= 502; i++) {
    const id = "FL-" + String(i).padStart(3, "0");
    fs.writeFileSync(
      root + "/flow/" + String(i).padStart(3, "0") + ".md",
      "---\ntype: flow\nid: " +
        id +
        '\nplanned_date: "2027-03-10"\nstatus: ' +
        (i > 2 ? "Finished" : "Working") +
        "\n---\n# " +
        id +
        " — Mixed 文字",
    );
  }
  fs.writeFileSync(root + "/flow/none.md", "---\ntype: flow\n---\n# No stage");
  const page = await browser.newPage({ hasTouch: true, timezoneId: "UTC" });
  page.setDefaultTimeout(5000);
  const board = base + "/catalog/flow/view/kanban";
  await page.goto(board);
  const categories = page.locator(".categories");
  assert.equal(
    await categories
      .locator("[aria-current]")
      .innerText()
      .then((s) => s.split(/\s/)[0]),
    "Tracked",
  );
  assert.equal(await page.locator(".plan-card").count(), 502);
  await categories.getByText(/^All/).click();
  await page.reload();
  assert.equal(await page.locator(".plan-card").count(), 503);
  await page.locator(".views a").first().click();
  assert(page.url().includes("/category/all"));
  await page.goto(base + "/catalog/flow");
  assert.match(await categories.locator("[aria-current]").innerText(), /^All/);
  await page.locator(".views a").last().click();
  assert.equal(page.url(), board);
  for (const [width, height] of [
    [1280, 800],
    [800, 600],
    [640, 400],
    [390, 840],
    [320, 640],
  ]) {
    await page.setViewportSize({ width, height });
    await page.goto(base + "/catalog/flow/view/status");
    const lanes = page.locator(".lane-cards");
    assert.equal(await lanes.count(), 2);
    await lanes.first().focus();
    await page.keyboard.press("ArrowRight");
    await page.keyboard.press("End");
    const focused = page.locator(":focus");
    assert.match(await focused.innerText(), /FL-003/);
    const pos = await focused.evaluate((link) => {
      const lane = link.closest(".lane"),
        cards = link.closest(".lane-cards");
      return {
        header: document.querySelector("header").getBoundingClientRect().bottom,
        heading: lane.querySelector("h3").getBoundingClientRect().top,
        lane: lane.getBoundingClientRect().toJSON(),
        card: link.getBoundingClientRect().toJSON(),
        list: cards.getBoundingClientRect().toJSON(),
        scroll: cards.scrollTop,
        width: document.documentElement.scrollWidth,
        pageHeight: document.documentElement.scrollHeight,
        pageScroll: scrollY,
        boardOverflow: lane.parentElement.scrollHeight - lane.parentElement.clientHeight,
      };
    });
    assert(
      pos.width <= width && pos.lane.left >= -1 && pos.lane.right <= width + 1,
      JSON.stringify(pos),
    );
    assert(
      pos.scroll > 0 && pos.heading >= pos.header - 1 && pos.card.bottom <= height + 1,
      JSON.stringify(pos),
    );
    assert(pos.card.bottom <= pos.list.bottom + 1, JSON.stringify(pos));
    assert.equal(pos.boardOverflow, 0);
    // In landscape the controls alone nearly fill the screen. Keep enough
    // space for cards there, even if the page itself needs to scroll.
    if (height === 400) assert(pos.list.height >= 80);
    else {
      assert.equal(pos.pageHeight, height, JSON.stringify(pos));
      assert.equal(pos.pageScroll, 0);
      assert(pos.lane.bottom <= height && pos.lane.bottom >= height - 48, JSON.stringify(pos));
    }
    await page.keyboard.press("ArrowLeft");
    await page.keyboard.press("ArrowDown");
    assert.match(await focused.innerText(), /FL-002/);
    assert.equal(await lanes.first().evaluate((el) => el.scrollTop), 0);
    assert.equal(await lanes.last().evaluate((el) => el.scrollTop), pos.scroll);
  }
  await page.locator(".options").tap();
  await page.locator('[data-open="language"]').tap();
  await page.locator('.language button[value="zh-Hant"]').tap();
  assert(await page.locator(".settings").isVisible());
  await page.locator('[data-open="language"]').tap();
  await page.locator("#language-options [data-back]").tap();
  await page.keyboard.press("Escape");
  assert.match(await categories.locator("[aria-current]").innerText(), /^有狀態/);
  assert.deepEqual(await page.locator(".lane h3 span").allTextContents(), ["Working", "Finished"]);
  await page.locator('select[name="sort"]').selectOption("path");
  await page.locator('form[role="search"] button').click();
  await page.waitForURL("**/sort/path/view/status");
  assert.match(await page.locator(".plan-card").first().innerText(), /FL-001/);
  await page.locator(".plan-card").first().tap();
  await page.waitForURL("**/files/flow/001.md");
  assert.equal(await page.locator("aside .status").innerText(), "Working");
  // Planned today adds a wrapper around the controls and board. Its layout
  // must still respond to wrapping and a live resize without a reload.
  await page.clock.setFixedTime(new Date("2027-03-10T12:00:00Z"));
  await page.goto(base + "/catalog/flow/planned/today/view/kanban");
  await page.locator("[data-day]:not([aria-busy]) .board").waitFor();
  assert.equal(await page.locator(".plan-card").count(), 502);
  for (const [width, height] of [
    [1280, 800],
    [390, 840],
  ]) {
    await page.setViewportSize({ width, height });
    assert(await page.evaluate(() => document.documentElement.scrollHeight === innerHeight));
    const longColumn = page.locator(".lane-cards").last();
    assert(await longColumn.evaluate((el) => el.scrollHeight > el.clientHeight));
  }
  await page.close();
  console.log("PASS mixed filters, independent scrolling and keyboard navigation across 502 cards");
};
