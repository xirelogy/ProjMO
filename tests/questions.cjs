const assert = require("node:assert/strict");
const fs = require("node:fs");

module.exports = async function questions({ browser, client, serve, body, a, base, server, root }) {
  await managedExample({ browser, client, serve, root, a, base });
  const b = await client();
  const other = await serve();
  const content = {
    title: "Release feedback",
    questions: [
      {
        id: "audience",
        prompt:
          "## Audience\n\n**Who will read this?**\n\n| Team | Needs |\n|---|---|\n|Operators|Rollback|\n\n![Sample](dot.png)\n\n[Audience](#audience)",
        options: [
          { id: "ops", label: "Operators" },
          { id: "dev", label: "Developers" },
        ],
      },
      { id: "focus", prompt: "## Audience\n\nWhat should we highlight?\n\n" + body.markdown },
    ],
    assets: body.assets,
  };
  const p = await a.call("preview_create", content);
  const { id } = p;
  const url = new URL(p.url);
  console.log("Checking interactive previews");
  assert(url.hash && [base, other.base].includes(url.origin));
  const second = url.origin === base ? other.base : base;
  const headers = { "X-Preview-Token": url.hash.slice(1) };
  const endpoint = url.origin + url.pathname + "/answers";
  assert.equal((await fetch(endpoint)).status, 403);
  assert.equal((await fetch(endpoint, { headers: { "X-Preview-Token": "invalid" } })).status, 410);
  assert.equal((await fetch(second + url.pathname + "/answers", { headers })).status, 410);
  assert.equal(
    (await fetch(endpoint, { method: "POST", headers: { ...headers, Origin: second } })).status,
    403,
  );
  assert.equal((await fetch(url.origin + url.pathname, { method: "POST" })).status, 405);
  const previewList = async (origin = url.origin) => {
    const response = await fetch(origin + "/previews");
    assert.equal(response.status, 200);
    assert.equal(response.headers.get("cache-control"), "no-store");
    return response.text();
  };
  const ordinary = await a.call("preview_create", { title: "Release notes", markdown: "Draft" });
  const mixed = await previewList(second);
  assert(mixed.includes(ordinary.path) && mixed.includes(p.url));
  assert(mixed.indexOf(ordinary.path) < mixed.indexOf(p.url));
  assert(!mixed.includes("Who will read this?"));
  assert(!(await (await fetch(p.url)).text()).includes(content.title));
  const post = (payload) =>
    fetch(endpoint, {
      method: "POST",
      headers: { ...headers, Origin: url.origin, "Content-Type": "application/json" },
      body: JSON.stringify(payload),
    });
  const invalid = {
    revision: 1,
    answer_revision: 0,
    answers: { audience: { option_id: "unknown" } },
  };
  assert.equal((await post(invalid)).status, 400);
  assert.equal((await post({ ...invalid, answer_revision: undefined })).status, 400);
  const original = await b.call("preview_answers", { id });
  assert.deepEqual(original.questions, content.questions);
  assert.equal(original.progress, "empty");
  assert.equal(original.answer_revision, 0);
  const updated = await b.call("preview_update", {
    ...content,
    id,
    revision: 1,
    markdown: "Please review **both** questions.",
  });
  assert.equal(updated.url, p.url);
  const reordered = await previewList();
  assert(reordered.indexOf(p.url) < reordered.indexOf(ordinary.path));
  assert.equal(
    (await post({ ...invalid, answers: { focus: { text: "Stale reply" } } })).status,
    409,
  );
  const errors = [];
  const pages = [];
  for (const width of [1280, 390]) {
    const page = await browser.newPage({ viewport: { width, height: 900 } });
    page.setDefaultTimeout(7000);
    pages.push(page);
    page.on("pageerror", (e) => errors.push(e.message));
    await page.route("**/*", (route) => {
      const target = route.request().url();
      if (target.startsWith(url.origin + "/")) return route.continue();
      errors.push(target);
      return route.abort();
    });
    await page.goto(url.origin + "/previews");
    const card = page.getByRole("link", { name: /Release feedback/ });
    assert.equal(await card.locator(".badge").innerText(), "Questions");
    assert((await card.innerText()).includes("0 of 2 saved"));
    assert.equal(await page.locator(".preview-list .badge").count(), 1);
    assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
    await card.click();
    assert.equal(page.url(), p.url);
    await page.locator(".question").first().waitFor();
    assert.equal(await page.locator("textarea").count(), 2);
    assert.equal(await page.locator(".question input:checked").count(), 0);
    assert.equal(await page.locator(".question table").count(), 2);
    await page.locator("img.diagram").waitFor();
    assert(await page.locator(".hljs-keyword").count());
    assert.equal(await page.locator("img[alt=Sample]").evaluate((img) => img.naturalWidth), 1);
    assert.equal(await page.locator(".question h2[id$=audience]").count(), 2);
    await page.getByRole("link", { name: "Audience", exact: true }).click();
    assert.equal(page.url(), p.url);
    assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
    assert.equal(await page.evaluate(() => window.ran), undefined);
  }
  const [desktop, mobile] = pages;
  const text = "\nKeep rollback steps.\n</textarea><strong>literal</strong>";
  await mobile.locator("textarea").last().fill("Private edit");
  await desktop.getByLabel("Operators").check();
  await desktop.locator("textarea").first().fill(text);
  for (const page of [desktop, mobile]) {
    const link = page.getByRole("link", { name: "Retry", exact: true });
    await page.context().route("https://example.invalid/**", route => route.fulfill({ body: "Guide", contentType: "text/html" }));
    const [tab] = await Promise.all([
      page.waitForEvent("popup"),
      page === desktop ? link.press("Enter") : link.click(),
    ]);
    await tab.getByText("Guide", { exact: true }).waitFor({ timeout: 5000 });
    assert.equal(tab.url(), "https://example.invalid/guide?q=1#retry");
    assert(await tab.evaluate(() => !window.opener && !document.referrer));
    await tab.close();
    assert.equal(page.url(), p.url);
  }
  assert.equal(await desktop.locator("textarea").first().inputValue(), text);
  assert.deepEqual((await a.call("preview_answers", { id })).answers, {});
  const save = async (page, count) => {
    await page.getByText("Unsaved changes in this tab", { exact: true }).waitFor();
    await page.getByRole("button", { name: "Save answers", exact: true }).click();
    await page.getByText("Saved. Ask the agent to check your answers.", { exact: true }).waitFor();
    await page.getByText(count + " of 2 saved", { exact: true }).waitFor();
  };
  await save(desktop, 1);
  const retry = {
    revision: 2,
    answer_revision: 0,
    answers: { audience: { option_id: "ops", text } },
  };
  assert.equal((await (await post(retry)).json()).answer_revision, 1);
  assert.equal((await post({ ...retry, answers: {} })).status, 409);
  await mobile.getByText("Review the latest version in another tab").waitFor();
  assert.equal(await mobile.locator("textarea").last().inputValue(), "Private edit");
  await mobile.close();
  await b.stop();
  const c = await client();
  const partial = await c.call("preview_answers", { id });
  assert.equal(partial.progress, "partial");
  assert.deepEqual(partial.answers, { audience: { option_id: "ops", text } });
  assert.deepEqual(partial.unanswered, ["focus"]);
  assert.equal(partial.expires_at, updated.expires_at);
  const list = await c.call("preview_list");
  const entry = list.previews.find((item) => item.id === id);
  assert.equal(entry.answered, 1);
  assert(!entry.url && !entry.answers && !entry.questions && !entry.token);
  assert(!JSON.stringify(entry).includes(url.hash.slice(1)));
  const fromOther = await browser.newPage();
  fromOther.setDefaultTimeout(7000);
  await fromOther.goto(second + "/previews");
  assert(!(await fromOther.content()).includes("Keep rollback steps"));
  await fromOther.getByRole("link", { name: /Release feedback.*1 of 2 saved/ }).click();
  assert.equal(fromOther.url(), p.url);
  assert.equal(await fromOther.locator("textarea").first().inputValue(), text);
  assert(await fromOther.getByLabel("Operators").isChecked());
  await fromOther.close();
  await assert.rejects(c.call("preview_update", { ...content, id, revision: 2 }), /saved/);
  await desktop.reload();
  assert.equal(await desktop.locator("textarea").first().inputValue(), text);
  await desktop.getByText("Clear selection").click();
  assert.equal(await desktop.locator("textarea").first().inputValue(), text);
  await desktop.locator("textarea").last().fill("Explain rollback.");
  await save(desktop, 2);
  assert((await previewList()).includes("2 of 2 saved"));
  const complete = await c.call("preview_answers", { id });
  assert.equal(complete.progress, "complete");
  assert.deepEqual(complete.answers, { audience: { text }, focus: { text: "Explain rollback." } });
  await desktop.locator("textarea").last().fill("");
  await save(desktop, 1);
  assert((await previewList()).includes("1 of 2 saved"));
  for (const f of fs.readdirSync(process.env.XDG_CACHE_HOME, { recursive: true })) {
    const path = process.env.XDG_CACHE_HOME + "/" + f;
    if (fs.statSync(path).isFile()) assert(!fs.readFileSync(path).includes("Keep rollback steps"));
  }
  assert.deepEqual(fs.readdirSync(root), []);
  await c.call("preview_remove", { id });
  await a.call("preview_remove", { id });
  assert(!(await previewList()).includes(id));
  await a.call("preview_remove", { id: ordinary.id });
  await desktop.getByText(/expired, was removed/).waitFor();
  await assert.rejects(c.call("preview_answers", { id }), /expired/);
  await desktop.close();
  const short = await a.call("preview_create", { ...content, ttl_seconds: 1 });
  await new Promise((resolve) => setTimeout(resolve, 1100));
  assert(!(await previewList()).includes(short.id));
  await assert.rejects(c.call("preview_answers", { id: short.id }), /expired/);
  await other.stop();
  const gone = await a.call("preview_create", content);
  await server.stop();
  await assert.rejects(a.call("preview_answers", { id: gone.id }), /unavailable/);
  await assert.rejects(a.call("preview_create", content), /unavailable/);
  server = await serve(new URL(base).port);
  assert(!(await previewList(base)).includes(gone.id));
  await assert.rejects(a.call("preview_answers", { id: gone.id }), /expired/);
  await c.stop();
  assert.deepEqual(errors, []);
  console.log("PASS: mixed preview list, rich prompts, partial saves, conflicts, reconnect and disposal");
  return server;
};

// Exercise the published example through separate processes on a managed
// root. Compare the live index as well as the durable files before querying.
async function managedExample({ browser, client, serve, root, a, base }) {
  const project = root + "-managed";
  fs.mkdirSync(project);
  const run = (...args) =>
    require("node:child_process").execFileSync("bin/projmo", [...args, "--root", project]);
  run("init");
  run(
    "catalog",
    "add",
    "type",
    "risk",
    "--label",
    "Risk",
    "--root-dir",
    "risks/",
    "--prefix",
    "RSK",
    "--digits",
    "3",
    "--required",
    "type,id,status",
    "--statuses",
    "open,closed",
  );
  const server = await serve("0", project);
  const agent = await client(project);
  const { call } = agent;
  const before = await call("check");
  const files = () =>
    Object.fromEntries(
      fs
        .readdirSync(project, { recursive: true })
        .sort()
        .flatMap((f) => {
          const p = project + "/" + f;
          return fs.statSync(p).isFile()
            ? [
                [
                  f,
                  require("node:crypto")
                    .createHash("sha256")
                    .update(fs.readFileSync(p))
                    .digest("hex"),
                ],
              ]
            : [];
        }),
    );
  const original = files();
  const sample = JSON.parse(
    fs.readFileSync("docs/previews.md", "utf8").match(/```json\n([^]*?)\n```/)[1],
  );
  const { url, id } = await call("preview_create", sample);
  await assert.rejects(a.call("preview_answers", { id }), /unavailable/);
  assert(!(await (await fetch(base + "/previews")).text()).includes(id));
  const page = await browser.newPage({ viewport: { width: 390, height: 840 } });
  page.setDefaultTimeout(7000);
  await page.goto(server.base + "/previews");
  await page.getByRole("link", { name: /Release note/ }).click();
  assert.equal(page.url(), url);
  await page.locator("img.diagram").waitFor();
  assert.equal(await page.locator(".question table").count(), 1);
  assert(await page.locator(".share-bar").evaluate((el) => el.offsetHeight < 110));
  await page.getByLabel("Operators").focus();
  await page.keyboard.press("Space");
  await page.getByLabel("Feedback (optional)").fill("Include developers on call");
  await page.getByText("Save answers", { exact: true }).click();
  await page.getByText("1 of 2 saved").waitFor();
  const partial = await call("preview_answers", { id });
  assert.deepEqual(partial.answers, {
    audience: { option_id: "ops", text: "Include developers on call" },
  });
  assert.deepEqual(partial.unanswered, ["focus"]);
  await page.getByLabel("Your answer").fill("Discuss RSK-999 and rollback");
  await page.getByText("Save answers", { exact: true }).click();
  await page.getByText("2 of 2 saved").waitFor();
  assert.equal((await call("preview_answers", { id })).progress, "complete");
  assert.deepEqual(files(), original);
  await call("preview_remove", { id });
  assert.deepEqual(files(), original);
  assert.deepEqual((await call("search", { query: "rollback" })).results, []);
  assert.deepEqual(await call("check"), before);
  const next = await call("reserve_id", {
    type: "risk",
    title: "First risk",
    request_id: "first-risk",
  });
  assert.equal(next.id, "RSK-001");
  await page.close();
  await agent.stop();
  await server.stop();
  console.log(
    "PASS documented exchange, managed root isolation, files, index, search, history and next ID",
  );
}
