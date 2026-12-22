const assert = require("node:assert/strict");

module.exports = async function languages({ browser, base, client }) {
  const qa = await client.call("preview_create", {
    title: "Search",
    questions: [
      {
        id: "first",
        prompt: "**Status**",
        options: [
          { id: "ok", label: "Save answers" },
          { id: "no", label: "No" },
        ],
      },
      { id: "next", prompt: "Next?" },
    ],
  });
  const context = await browser.newContext({
    locale: "zh-TW",
    viewport: { width: 320, height: 760 },
  });
  const page = await context.newPage();
  const other = await browser.newPage({ locale: "zh-CN" });
  for (const p of [page, other]) p.setDefaultTimeout(5000);
  async function choose(value) {
    await page.locator(".options").click();
    await page.locator('[data-open="language"]').click();
    assert.equal(await page.locator(".theme").isVisible(), false);
    await page.locator('.language button[value="' + value + '"]').click();
    assert(await page.locator(".language").isHidden());
    assert.equal(await page.locator(":focus").getAttribute("data-open"), "language");
    assert.equal(
      await page.locator('[data-open="language"] small').innerText(),
      await page.locator(".language [aria-checked=true]").textContent(),
    );
    await page.keyboard.press("Escape");
  }
  await page.goto(base);
  assert.equal(await page.locator("h1").innerText(), "目錄");
  assert.equal(await page.locator("input[type=search]").getAttribute("aria-label"), "搜尋文件");
  await other.goto(base);
  assert.equal(await other.locator("h1").innerText(), "目录");
  for (const [reader, labels] of [[page, ["整個目錄", "依資料夾"]], [other, ["整个目录", "按文件夹"]]]) {
    await reader.goto(base + "/catalog/wave");
    assert.deepEqual(await reader.locator(".scopes a").allTextContents(), labels);
    assert(await reader.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
    await reader.goto(base);
  }
  // An explicit script overrides region. Unsupported languages fall back to English.
  for (const [tags, lang] of [
    [["zh-Hans-HK"], "zh-Hans"],
    [["zh-Hant-CN"], "zh-Hant"],
    [["fr", "zh-SG"], "zh-Hans"],
    [["fr"], "en"],
  ]) {
    const probe = await browser.newPage();
    await probe.addInitScript(
      (list) => Object.defineProperty(navigator, "languages", { value: list }),
      tags,
    );
    await probe.goto(base);
    assert.equal(await probe.locator("html").getAttribute("lang"), lang);
    await probe.close();
  }
  assert.equal(await page.evaluate(() => readerUI.t("Missing translation")), "Missing translation");
  const sibling = await context.newPage();
  await sibling.goto(base);
  await page.goto(qa.url);
  const save = page.locator(".share");
  const feedback = page.locator("textarea").first();
  const draft = "文字 and English <Status>";
  const choice = page.locator(".choice input").first();
  assert.equal(await save.innerText(), "儲存答案");
  assert.equal(await page.locator(".question article").first().innerText(), "Status");
  await choice.check();
  await feedback.fill(draft);
  await choose("zh-Hans");
  await choose("zh-Hans");
  await sibling.getByRole("heading", { name: "目录", exact: true }).waitFor({ timeout: 5000 });
  assert.equal(await feedback.inputValue(), draft);
  assert(await choice.isChecked());
  assert.equal(await save.innerText(), "保存答案");
  assert.equal(await page.locator(".choice").first().innerText(), "Save answers");
  let interrupt = true;
  await page.route("**/answers", (route) => {
    if (interrupt && route.request().method() === "POST") {
      interrupt = false;
      return route.abort();
    }
    return route.continue();
  });
  await save.click();
  await page.getByText(/无法确认答案/).waitFor();
  assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
  await choose("auto");
  await page.getByText(/無法確認答案/).waitFor();
  await save.click();
  await page.getByText("已儲存 1/2 題").waitFor();
  await other.goto(qa.url);
  await other.getByText("已保存 1/2 题").waitFor();
  assert.equal(await other.locator("textarea").first().inputValue(), draft);
  assert(await other.locator(".choice input").first().isChecked());
  await choose("en");
  await page.reload();
  await page.getByText("1 of 2 saved").waitFor();
  assert.equal(await page.locator("html").getAttribute("lang"), "en");
  assert.equal(await other.locator("html").getAttribute("lang"), "zh-Hans");
  await page.addInitScript(() =>
    Object.defineProperty(window, "localStorage", {
      get() {
        throw Error("Blocked");
      },
    }),
  );
  await page.goto(base);
  await choose("en");
  assert.equal(await page.locator("h1").innerText(), "Catalog");
  await context.close();
  await other.close();
  await client.call("preview_remove", { id: qa.id });
  console.log(
    "PASS independent language preferences, mixed content, drafts, retry and partial answers",
  );
};
