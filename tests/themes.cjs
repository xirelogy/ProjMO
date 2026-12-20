const assert = require("node:assert/strict");

// Check real foreground/background pairs after the cascade, including badges
// and nested elements whose own background is transparent.
async function contrast(page) {
  const failures = await page.evaluate(() => {
    function luminance(rgb) {
      const [r, g, b] = rgb.match(/[\d.]+/g).map((part) => {
        const v = Number(part) / 255;
        return v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4;
      });
      return r * 0.2126 + g * 0.7152 + b * 0.0722;
    }
    const failures = [];
    for (const el of document.body.querySelectorAll("*")) {
      if (!el.getClientRects().length || el.matches(":disabled")) continue;
      const hint = el.matches("input:placeholder-shown");
      if (!hint && ![...el.childNodes].some((n) => n.nodeType === 3 && n.textContent.trim()))
        continue;
      let parent = el;
      while (parent && getComputedStyle(parent).backgroundColor === "rgba(0, 0, 0, 0)") {
        parent = parent.parentElement;
      }
      if (!parent) continue;
      const fg = luminance(getComputedStyle(el, hint ? "::placeholder" : null).color);
      const bg = luminance(getComputedStyle(parent).backgroundColor);
      const ratio = (Math.max(fg, bg) + 0.05) / (Math.min(fg, bg) + 0.05);
      if (ratio < 4.5) failures.push([el.tagName, el.className, ratio]);
    }
    return failures;
  });
  assert.deepEqual(failures, [], page.url().split("#")[0] + " " + JSON.stringify(failures));
}

module.exports = async function themes({ browser, base, client }) {
  const prompt =
    "## Review\n\n| Step | Status |\n|---|---|\n| Build | Done |\n\n" +
    '~~~go\nfunc note() string { return "Ready" }\n~~~\n\n~~~mermaid\nflowchart LR\n A --> B\n~~~';
  const preview = await client.call("preview_create", {
    title: "Theme test",
    questions: [{ id: "review", prompt }],
  });
  const context = await browser.newContext({ colorScheme: "light" });
  const page = await context.newPage();
  page.setDefaultTimeout(5000);
  const picker = page.getByRole("combobox", { name: "Theme" });
  const background = () => page.evaluate(() => getComputedStyle(document.body).backgroundColor);
  await page.goto(base + "/files/tickets/deferred.md");
  assert.equal(await picker.inputValue(), "system");
  const light = await background();
  await page.emulateMedia({ colorScheme: "dark" });
  const dark = await background();
  assert.notEqual(dark, light);
  await page.emulateMedia({ colorScheme: "light" });
  assert.equal(await background(), light);
  const other = await context.newPage();
  other.setDefaultTimeout(5000);
  await other.goto(base);
  for (const theme of ["dark", "light"]) {
    const expected = theme === "light" ? light : dark;
    await picker.selectOption(theme);
    await other.waitForFunction((v) => document.querySelector(".theme select").value === v, theme);
    await page.emulateMedia({ colorScheme: theme });
    await page.emulateMedia({ colorScheme: theme === "dark" ? "light" : "dark" });
    await page.reload();
    assert.equal(await picker.inputValue(), theme);
    assert.equal(await background(), expected);
    for (const width of [1280, 390]) {
      await page.setViewportSize({ width, height: 820 });
      for (const url of [
        base,
        base + "/catalog/ticket",
        base + "/files/tickets/deferred.md",
        base + "/catalog/ticket/view/kanban",
        base + "/docs/WAV-02",
        base + "/previews",
        preview.url,
      ]) {
        await page.goto(url);
        if (url === preview.url) await page.locator("img.diagram").waitFor();
        assert.equal(await picker.inputValue(), theme);
        assert.equal(await background(), expected);
        assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), url);
        await contrast(page);
        await picker.focus();
        await page.keyboard.press("Shift+Tab");
        assert.equal(
          await page.locator(":focus").evaluate((el) => getComputedStyle(el).outlineStyle),
          "solid",
        );
      }
    }
  }
  await page.locator("textarea").fill("Draft remains");
  await picker.selectOption("system");
  assert.equal(await background(), dark);
  await page.emulateMedia({ colorScheme: "light" });
  assert.equal(await background(), light);
  assert.equal(await page.locator("textarea").inputValue(), "Draft remains");
  assert.equal((await client.call("preview_answers", { id: preview.id })).answered, 0);
  assert.equal(await page.evaluate(() => localStorage.length), 0);
  await page.addInitScript(() => {
    Object.defineProperty(window, "localStorage", {
      get() {
        throw new Error("Storage blocked");
      },
    });
  });
  await page.reload();
  await picker.selectOption("dark");
  assert.equal(await background(), dark);
  await context.close();
  await client.call("preview_remove", { id: preview.id });
  console.log(
    "PASS live system theme, explicit choices, persistence, contrast, focus and blocked storage",
  );
};
