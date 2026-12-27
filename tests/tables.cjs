const assert = require("node:assert/strict");
const fs = require("node:fs");

module.exports = async function tables({ browser, base, root, client }) {
  const markdown = [
    "# Table review",
    "A paragraph should keep its comfortable line length. ".repeat(10),
    "~~~\n" + "code ".repeat(100) + "\n~~~",
    "| Surface | What to review |\n|---|---|\n| Command menus | " +
      "Check the menu in both languages 文字。 ".repeat(12) +
      " `" +
      "path".repeat(45) +
      "` |",
    "| Frequency | Description | Interval | Schedule | Selection | Reminders |\n" +
      "|---|---|---|---|---|---|\n| Every day | Mixed 文字 | 24 hours | Monday | Required | Enabled |",
  ].join("\n\n");
  fs.writeFileSync(root + "/review.md", markdown);
  const preview = await client.call("preview_create", { title: "Tables", markdown });
  const qa = await client.call("preview_create", {
    title: "Question",
    questions: [
      {
        id: "table",
        prompt: markdown,
        options: [
          { id: "one", label: "First" },
          { id: "two", label: "Second" },
        ],
      },
    ],
  });
  const page = await browser.newPage();
  page.setDefaultTimeout(5000);
  for (const url of [base + "/files/review.md", preview.url, qa.url]) {
    await page.goto(url);
    await page.locator("article td").first().waitFor();
    if (url === qa.url) {
      await page.locator(".choice input").first().check();
      await page.locator("textarea").fill("Draft 草稿");
    }
    let previous;
    for (const width of [1280, 1578, 1920, 2560, 1101, 640, 390, 320]) {
      await page.setViewportSize({ width, height: 835 });
      const box = await page.evaluate(() => {
        const range = document.createRange();
        const word = document.querySelector("article td").firstChild;
        range.setStart(word, 0);
        range.setEnd(word, 7);
        return {
          lines: range.getClientRects().length,
          width: document.documentElement.scrollWidth,
          table: document.querySelector("article table").clientWidth,
          prose: document.querySelector("article p").clientWidth,
          code: document.querySelector("article pre").clientWidth,
          answer: document.querySelector("textarea")?.clientWidth,
        };
      });
      assert.equal(box.lines, 1, JSON.stringify(box));
      assert(box.width <= width, JSON.stringify(box));
      if (width >= 1578) {
        assert(box.table > box.prose && box.table > previous.table, JSON.stringify(box));
        assert.equal(box.code, box.table);
        assert.equal(box.prose, previous.prose);
        assert.equal(box.answer, previous.answer);
      }
      previous = box;
    }
    const wide = page.locator("article table").last();
    await page.waitForFunction(
      () => [...document.querySelectorAll("article table")].at(-1).tabIndex === 0,
    );
    await wide.focus();
    await page.keyboard.press("ArrowRight");
    await page.waitForFunction(() => document.activeElement.scrollLeft > 0);
    if (url === qa.url) {
      assert(await page.locator(".choice input").first().isChecked());
      assert.equal(await page.locator("textarea").inputValue(), "Draft 草稿");
    }
  }
  assert.equal(fs.readFileSync(root + "/review.md", "utf8"), markdown);
  for (const item of [preview, qa]) await client.call("preview_remove", { id: item.id });
  await page.close();
  console.log("PASS whole-word sizing, wider Markdown tables, local keyboard scroll and drafts");
};
