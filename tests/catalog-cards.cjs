const assert = require("node:assert/strict");
const fs = require("node:fs");

module.exports = async function catalogCards({ browser, root, client, serve }) {
  fs.mkdirSync(root);
  const agent = await client(root);
  const label = "Architecture Decisions and Design Reviews";
  const path = "engineering/architecture/decisions/";
  const statuses = { open: ["pending"], closed: ["done"] };
  for (const [key, definition] of [
    ["design", { label, root: path, statuses }],
    ["issue", { label: "Issues", root: "issues/", statuses, id: { prefix: "ISS", digits: 3 } }],
    ["notes", { label: "Notes", root: "notes/" }],
  ]) {
    await agent.call("catalog", { action: "add", kind: "type", key, definition });
  }
  await agent.call("catalog", { action: "add", kind: "fallback", key: "inbox", definition: { root: "inbox/" } });
  fs.mkdirSync(root + "/" + path, { recursive: true });
  const changes = Array.from({ length: 12 }, (_, i) => {
    const file = path + i + ".md";
    fs.writeFileSync(root + "/" + file, "---\ntype: design\nstatus: pending\n---\n# Example " + i);
    return { path: file };
  });
  await agent.call("report_changes", { request_id: "cards", reason: "Check count alignment", changes });
  await agent.stop();
  const server = await serve("0", root);
  for (const [locale, total] of [["en", "12 files"], ["zh-CN", "12 个文件"], ["zh-TW", "12 個檔案"]]) {
    const page = await browser.newPage({ locale });
    page.setDefaultTimeout(5000);
    await page.goto(server.base);
    const design = page.locator('.grid a[href="/catalog/design"]');
    assert.equal(await design.locator(".name div").evaluate(el => el.firstChild.data.trim()), label);
    assert.equal(await design.locator("small").textContent(), path);
    assert.equal(await design.locator(".files").textContent(), total);
    assert.equal(await page.locator(".grid .open-count").count(), 2);
    assert.equal(await page.locator(".grid .card").count(), 4);
    for (const width of [2560, 1920, 1280, 1103, 1101, 730, 720, 390, 320, 280]) {
      await page.setViewportSize({ width, height: 830 });
      if (width >= 1920) assert((await page.locator(".grid").first().boundingBox()).width > width - 160);
      const cards = await page.locator(".grid .card").evaluateAll(nodes => nodes.map(card => {
        const box = card.getBoundingClientRect();
        const footer = card.querySelector(".count").getBoundingClientRect();
        const arrow = card.querySelector(".arrow").getBoundingClientRect();
        const files = card.querySelector(".files").getBoundingClientRect();
        return {
          top: box.top, width: box.width, footer: footer.top,
          arrow: box.right - arrow.right, gap: footer.top - card.querySelector("small").getBoundingClientRect().bottom,
          overflow: card.scrollWidth > card.clientWidth || files.right > arrow.left ||
            document.documentElement.scrollWidth > innerWidth,
        };
      }));
      for (const card of cards) {
        assert(!card.overflow && card.gap > 0, JSON.stringify({ width, card }));
        assert(Math.abs(card.width - cards[0].width) < 1);
        assert(Math.abs(card.arrow - cards[0].arrow) < 1);
        if (card.top === cards[0].top) assert.equal(card.footer, cards[0].footer);
      }
    }
    await design.press("Enter");
    assert.equal(page.url(), server.base + "/catalog/design");
    await page.setViewportSize({ width: 1920, height: 830 });
    assert((await page.locator(".listing").boundingBox()).width > 1700);
    await page.close();
  }
  await server.stop();
  console.log("PASS catalog card alignment, grouped counts, fallback grid and keyboard navigation");
};
