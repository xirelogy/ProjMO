const assert = require("node:assert/strict");
const { spawnSync } = require("node:child_process");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const test = require("node:test");
const { filename, sha256, targets } = require("../scripts/release-assets.cjs");
const publish = require("../scripts/publish.cjs");

test("only stable numeric tags yield build versions", () => {
  for (const tag of ["v0.0.0", "v0.1.8", "v12.33.444"]) {
    const result = spawnSync("bash", ["scripts/release.sh", "tag", tag]);
    assert.equal(result.status, 0);
    assert.equal(result.stdout.toString(), tag.slice(1) + "\n");
  }
  for (const tag of ["", "0.1.8", "v0.1", "v01.1.8", "v0.01.8", "v0.1.08", "v0.1.8-rc.1",
    "v0.1.8+build", "v0.1.8/other", "v0.1.8\n", "v0a1b8"]) {
    assert.equal(spawnSync("bash", ["scripts/release.sh", "tag", tag]).status, 1, tag);
  }
});

function fixture(t) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "projmo-publish-"));
  t.after(() => fs.rmSync(dir, { recursive: true, force: true }));
  const env = { VERSION: "1.2.3", GITHUB_REF_NAME: "v1.2.3", COMMIT: "b".repeat(40) };
  const names = targets.map(target => filename(env.VERSION, target));
  fs.writeFileSync(path.join(dir, "SHA256SUMS"), names.map(name => {
    const data = Buffer.from("example " + name);
    fs.writeFileSync(path.join(dir, name), data);
    return sha256(data) + "  " + name + "\n";
  }).join(""));
  const state = { drafts: [], head: env.COMMIT, changes: [], fail: "", corrupt: "" };
  const repos = {
    listReleases() {},
    createRelease(options) {
      assert.equal(options.draft, true);
      assert(options.generate_release_notes);
      const draft = { ...options, id: 1, assets: [] };
      state.drafts.push(draft);
      state.changes.push("create");
      return { data: draft };
    },
    getRelease({ release_id }) {
      assert.equal(release_id, 1);
      return { data: state.drafts[0] };
    },
    deleteReleaseAsset({ asset_id }) {
      const draft = state.drafts[0];
      assert(draft.draft);
      draft.assets = draft.assets.filter(a => a.id !== asset_id);
      state.changes.push("delete");
    },
    uploadReleaseAsset({ name, data }) {
      const draft = state.drafts[0];
      assert(draft.draft);
      state.changes.push(name);
      const asset = { id: state.changes.length, name, state: "starter" };
      draft.assets.push(asset);
      if (name === state.fail) throw Error("interrupted upload");
      asset.state = "uploaded";
      asset.digest = name === state.corrupt ? "bad" : "sha256:" + sha256(data);
    },
    updateRelease({ draft }) {
      assert.equal(draft, false);
      assert.deepEqual(state.drafts[0].assets.map(a => a.name).sort(), [...names, "SHA256SUMS"].sort());
      state.changes.push("publish");
      state.drafts[0].draft = false;
      return { data: { html_url: "https://example.invalid/release" } };
    },
  };
  const git = {
    getRef: () => ({ data: { object: { type: "tag", sha: "annotated" } } }),
    getTag: () => ({ data: { object: { type: "commit", sha: state.head } } }),
  };
  const github = { rest: { repos, git }, paginate: () => state.drafts };
  return { state, names, dir, run: () => publish(github, { owner: "example", repo: "sample" }, env, dir) };
}

test("resume an interrupted draft and leave a published tag untouched", async t => {
  const { state, names, run } = fixture(t);
  state.fail = names[2];
  await assert.rejects(run(), /interrupted/);
  assert(state.drafts[0].draft);
  state.fail = "";
  await run();
  assert.deepEqual(state.changes, ["create", ...names.slice(0, 3), "delete", ...names.slice(2), "SHA256SUMS", "publish"]);
  const published = structuredClone(state);
  await run();
  assert.deepEqual(state, published);
});

test("remote checksum mismatch blocks publication until repaired", async t => {
  const { state, run } = fixture(t);
  state.corrupt = "SHA256SUMS";
  await assert.rejects(run(), /remote SHA-256/);
  assert(state.drafts[0].draft);
  state.corrupt = "";
  await run();
  assert.deepEqual(state.changes.slice(-3), ["delete", "SHA256SUMS", "publish"]);
});

test("missing and corrupted local assets never create a release", async t => {
  const { state, dir, names, run } = fixture(t);
  fs.writeFileSync(path.join(dir, names[0]), "damaged");
  await assert.rejects(run(), /checksum mismatch/);
  fs.unlinkSync(path.join(dir, names[0]));
  await assert.rejects(run(), /ENOENT/);
  assert.deepEqual(state.changes, []);
});

test("leave unrelated drafts and moved tags alone", async t => {
  const { state, run } = fixture(t);
  state.drafts.push({ id: 1, tag_name: "v1.2.3", body: "manual", draft: true });
  await assert.rejects(run(), /unrelated/);
  state.head = "different";
  await assert.rejects(run(), /tag moved/);
  assert.deepEqual(state.changes, []);
});
