const assert = require("node:assert/strict");
const fs = require("node:fs");

// Use real focus moves and heading navigation. An element can pass a
// visibility check even when a sticky control covers it.
async function inView(locator) {
  const result = await locator.evaluate((el) => {
    const rect = el.getBoundingClientRect();
    const header = document.querySelector("header").getBoundingClientRect();
    const labels = document.querySelector(".labels")?.getBoundingClientRect();
    const footer = document.querySelector(".share-bar")?.getBoundingClientRect();
    return {
      top: rect.top,
      bottom: rect.bottom,
      header: header.top,
      start: Math.max(header.bottom, labels?.bottom || 0),
      end: Math.min(innerHeight, footer?.top ?? innerHeight),
    };
  });
  assert.equal(result.header, 0);
  assert(result.top >= result.start && result.bottom <= result.end, JSON.stringify(result));
}

module.exports = async function readerControls({ browser, root, base, client }) {
  const path = "runs/scroll.md";
  const lines = "A paragraph of text.\n\n".repeat(36);
  const markdown =
    "[Jump to notes](#notes)\n\n" + lines + "## Notes\n\n[Start again](#notes)\n\n" + lines;
  fs.writeFileSync(root + "/" + path, "# Reading\n\n" + markdown);
  await client.call("report_changes", {
    changes: [{ path }],
    request_id: "scroll",
    reason: "Exercise long document navigation",
  });
  const preview = await client.call("preview_create", {
    title: "Long review",
    questions: [{ id: "notes", prompt: markdown }],
  });
  // 640 × 400 CSS pixels also represents a 1280 × 800 window at 200% zoom.
  for (const [width, height] of [
    [1280, 800],
    [390, 840],
    [640, 400],
  ]) {
    const page = await browser.newPage({ viewport: { width, height } });
    page.setDefaultTimeout(5000);
    await page.goto(base + "/all");
    const row = page.locator(".listing a.item").nth(8);
    await row.evaluate((el) => el.scrollIntoView());
    await inView(row);
    if (width > 720) {
      const labels = await page.locator(".labels").boundingBox();
      assert.equal(labels.y, (await page.locator("header").boundingBox()).height);
    }
    await row.focus();
    await page.keyboard.press("Shift+Tab");
    await inView(page.locator(":focus"));
    for (const url of [base + "/files/" + path, preview.url]) {
      await page.goto(url);
      await page.getByText("Jump to notes", { exact: true }).click();
      await inView(page.getByRole("heading", { name: "Notes", exact: true }));
      await page.keyboard.press("Tab");
      await inView(page.locator(":focus"));
      assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
    }
    assert.equal(
      await page.locator(".share-bar").evaluate((el) => getComputedStyle(el).position),
      height > 450 ? "sticky" : "static",
    );
    await page.locator("textarea").focus();
    await inView(page.locator("textarea"));
    await page.close();
  }
  await client.call("preview_remove", { id: preview.id });
  console.log("PASS sticky navigation, list headings, fragment links and keyboard focus");
};
