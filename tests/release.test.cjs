const assert = require("node:assert/strict");
const { execFileSync, spawnSync } = require("node:child_process");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const test = require("node:test");
const { filename, sha256, targets } = require("../scripts/release-assets.cjs");
const publish = require("../scripts/publish.cjs");
const { recovery, inspectApple } = require("../scripts/recover-release.cjs");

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
    updateRelease({ draft, body }) {
      assert.equal(draft, false);
      assert.deepEqual(state.drafts[0].assets.map(a => a.name).sort(), [...names, "SHA256SUMS"].sort());
      state.changes.push("publish");
      if (body) state.drafts[0].body = body;
      state.drafts[0].draft = false;
      return { data: { html_url: "https://example.invalid/release" } };
    },
  };
  const git = {
    getRef: () => ({ data: { object: { type: "tag", sha: "annotated" } } }),
    getTag: () => ({ data: { object: { type: "commit", sha: state.head } } }),
  };
  const github = { rest: { repos, git }, paginate: () => state.drafts };
  return { state, names, dir, env, run: () => publish(github, { owner: "example", repo: "sample" }, env, dir) };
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
  assert.doesNotMatch(published.drafts[0].body, /verification exception/);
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

function outage() {
  const run = {
    path: ".github/workflows/release.yml", event: "push", head_repository: { full_name: "example/sample" },
    head_branch: "v1.2.3", head_sha: "b".repeat(40), status: "completed", conclusion: "failure", run_attempt: 2,
  };
  const apple = {
    name: "verify (darwin-arm64, macos-15)", run_attempt: 2, conclusion: "cancelled",
    runner_id: 0, runner_name: "", steps: [], check_run_url: "https://api.github.com/repos/example/sample/check-runs/9",
  };
  const jobs = [
    ...["build", "verify (linux-amd64, ubuntu-24.04)", "verify (linux-arm64, ubuntu-24.04-arm)",
      "verify (darwin-amd64, macos-15-intel)"].map(name => ({ name, run_attempt: 2, conclusion: "success" })),
    { name: "publish", run_attempt: 2, conclusion: "skipped" }, apple, { ...apple, run_attempt: 1 },
  ];
  const artifacts = [{ name: "packages", id: 77, digest: "sha256:" + "1".repeat(64), expired: false,
    workflow_run: { head_sha: run.head_sha } }];
  const annotations = [{ annotation_level: "failure",
    message: "The job was not acquired by Runner of type hosted even after multiple attempts" }];
  const actions = {
    getWorkflowRun: () => ({ data: run }),
    listJobsForWorkflowRun: ({ filter }) => { assert.equal(filter, "all"); return jobs; },
    listWorkflowRunArtifacts: () => artifacts,
  };
  const checks = { listAnnotations: ({ check_run_id }) => { assert.equal(check_run_id, "9"); return annotations; } };
  const github = { rest: { actions, checks }, paginate: (fn, params) => fn(params) };
  return { run, apple, jobs, artifacts, annotations, check: () =>
    recovery(github, { owner: "example", repo: "sample" }, "v1.2.3", "12345") };
}

test("recover the original artifact only after a confirmed hosted runner outage", async () => {
  assert.deepEqual(await outage().check(), { version: "1.2.3", commit: "b".repeat(40), artifact: "77" });
  for (const change of [
    f => f.run.event = "pull_request", f => f.run.path = ".github/workflows/other.yml",
    f => f.run.head_branch = "v1.2.4", f => f.run.status = "in_progress",
    f => f.jobs[0].conclusion = "failure", f => f.jobs[2].conclusion = "skipped",
    f => f.jobs[4].conclusion = "failure", f => f.apple.runner_id = 5,
    f => f.apple.steps = [{ name: "Set up job" }], f => f.apple.conclusion = "failure",
    f => f.jobs.at(-1).conclusion = "failure", f => f.annotations[0].message = "User cancelled",
    f => f.artifacts.pop(), f => f.artifacts[0].expired = true,
    f => f.artifacts[0].workflow_run.head_sha = "a".repeat(40),
  ]) {
    const f = outage();
    change(f);
    await assert.rejects(f.check(), { name: "AssertionError" }, String(change));
  }
});

test("recovery checks the Apple Silicon executable checksum and format without executing it", t => {
  const { dir, names, env } = fixture(t);
  const binary = Buffer.alloc(32);
  binary.writeUInt32LE(0xfeedfacf, 0);
  binary.writeUInt32LE(0x0100000c, 4);
  binary.writeUInt32LE(2, 12);
  const pack = checksum => {
    fs.writeFileSync(path.join(dir, "projmo"), binary);
    fs.writeFileSync(path.join(dir, "SHA256SUMS"), checksum + "  projmo\n");
    execFileSync("tar", ["-czf", filename(env.VERSION, "darwin-arm64"), "projmo", "SHA256SUMS"], { cwd: dir });
    fs.writeFileSync(path.join(dir, "SHA256SUMS"), names.map(name =>
      sha256(fs.readFileSync(path.join(dir, name))) + "  " + name + "\n").join(""));
  };
  pack(sha256(binary));
  inspectApple(dir, env.VERSION);
  pack("0".repeat(64));
  assert.throws(() => inspectApple(dir, env.VERSION), assert.AssertionError);
  binary.writeUInt32LE(0x01000007, 4);
  pack(sha256(binary));
  assert.throws(() => inspectApple(dir, env.VERSION), /ARM64/);
});

test("recovery discloses the exception even when resuming an interrupted draft", async t => {
  const { state, names, env, run } = fixture(t);
  state.fail = names[1];
  await assert.rejects(run(), /interrupted/);
  state.fail = "";
  env.recoveryRun = "12345";
  const notes = state.drafts[0].body;
  await run();
  assert.match(state.drafts[0].body, /Apple Silicon verification exception.*actions\/runs\/12345.*Native execution was not tested/);
  assert(state.drafts[0].body.endsWith(notes));
  assert.equal(state.drafts[0].draft, false);
});
