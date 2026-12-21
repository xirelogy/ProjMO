const assert = require("node:assert/strict");
const { execFileSync } = require("node:child_process");

module.exports = async function optionsVersion({ browser, base, client, binary = "bin/projmo" }) {
  const { version } = JSON.parse(execFileSync(binary, ["version"], { encoding: "utf8" }));
  const preview = await client.call("preview_create", { title: "Version check", markdown: "Example" });
  for (const locale of ["en", "zh-Hans", "zh-Hant"]) {
    const page = await browser.newPage({ locale });
    page.setDefaultTimeout(5000);
    for (const width of [1280, 320]) {
      await page.setViewportSize({ width, height: 720 });
      for (const url of [base, base + "/files/tickets/deferred.md", preview.url]) {
        const response = await page.goto(url);
        assert.equal(response.status(), 200);
        assert.equal(await page.locator("html").getAttribute("lang"), locale);
        await page.locator(".options").click();
        await page.locator('[data-open="theme"]:focus').waitFor();
        const row = page.locator("#options .settings > .version:last-child");
        assert.equal(await row.innerText(), "ProjMO " + version);
        assert(await row.evaluate((el) => {
          const box = el.getBoundingClientRect();
          return el.tabIndex < 0 && box.width > 0 && box.height > 0 &&
            box.right <= innerWidth && box.bottom <= innerHeight && el.scrollWidth <= el.clientWidth;
        }));
        await page.keyboard.press("End");
        assert.equal(await page.locator(":focus").getAttribute("data-open"), "language");
        await page.keyboard.press("Escape");
        await page.locator("#options").waitFor({ state: "hidden" });
      }
    }
    await page.close();
  }
  await client.call("preview_remove", { id: preview.id });
  console.log("PASS Options shows serving version last without a tab stop", version);
};
