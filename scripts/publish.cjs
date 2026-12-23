// The workflow grants contents:write only to this job. Never run downloaded
// binaries here. Native smoke tests run in read-only jobs.
const fs = require("node:fs");
const path = require("node:path");
const { assets, sha256 } = require("./release-assets.cjs");

module.exports = async function publish(github, repo, { VERSION, COMMIT, GITHUB_REF_NAME, recoveryRun }, dir) {
  const tag = "v" + VERSION;
  if (GITHUB_REF_NAME !== tag) throw Error("Tag and build version disagree");
  const { repos, git } = github.rest;
  async function verifyTag() {
    const ref = await git.getRef({ ...repo, ref: "tags/" + tag });
    let object = ref.data.object;
    while (object.type === "tag") {
      object = (await git.getTag({ ...repo, tag_sha: object.sha })).data.object;
    }
    if (object.type !== "commit" || object.sha !== COMMIT) throw Error("Release tag moved");
  }

  await verifyTag();
  const releases = await github.paginate(repos.listReleases, { ...repo, per_page: 100 });
  const matches = releases.filter(r => r.tag_name === tag);
  if (matches.some(r => !r.draft)) {
    console.log(tag, "already published. No changes.");
    return;
  }
  if (matches.length > 1) throw Error("Multiple drafts for " + tag);

  const names = assets(dir, VERSION);
  const marker = `<!-- projmo-release ${COMMIT} -->`;
  const base = `https://github.com/${repo.owner}/${repo.repo}/blob/${tag}`;
  const body = [
    `[Changelog](${base}/CHANGELOG.md) · [Download and install](${base}/docs/install.md)`,
    "Choose Linux or macOS (darwin) and amd64 (Intel/AMD) or arm64 (including Apple silicon). Verify the archive with SHA256SUMS before extracting it.",
    `Built from ${COMMIT}.`, marker,
  ].join("\n\n");
  const draft = matches[0] || (await repos.createRelease({
    ...repo, tag_name: tag, target_commitish: COMMIT, name: "ProjMO " + VERSION,
    body, draft: true, generate_release_notes: true,
  })).data;
  const request = { ...repo, release_id: draft.id };

  async function snapshot() {
    const { data } = await repos.getRelease(request);
    if (!data.draft || data.tag_name !== tag || !data.body?.includes(marker)) {
      throw Error("Refusing to modify a published or unrelated release");
    }
    if (data.assets.some(a => !names.includes(a.name))) throw Error("Unexpected release assets");
    return data;
  }

  // Resume our own draft. Keep matching bytes and replace incomplete uploads.
  const digests = new Map();
  for (const name of names) {
    const data = fs.readFileSync(path.join(dir, name));
    const digest = "sha256:" + sha256(data);
    digests.set(name, digest);
    const existing = (await snapshot()).assets.find(a => a.name === name);
    if (existing?.state === "uploaded" && existing.digest === digest) continue;
    if (existing) await repos.deleteReleaseAsset({ ...repo, asset_id: existing.id });
    await repos.uploadReleaseAsset({ ...request, name, data, headers: {
      "content-type": name.endsWith(".gz") ? "application/gzip" : "text/plain",
      "content-length": data.length,
    } });
    console.log("Uploaded", name, digest);
  }

  await verifyTag();
  const { assets: uploaded, body: notes } = await snapshot();
  if (uploaded.length !== names.length || names.some(name =>
    !uploaded.some(a => a.name === name && a.state === "uploaded" && a.digest === digests.get(name)))) {
    throw Error("Release incomplete or remote SHA-256 mismatch");
  }
  // Add the disclosure atomically with publication, including when resuming a draft.
  const update = { ...request, draft: false };
  if (recoveryRun) {
    const run = `https://github.com/${repo.owner}/${repo.repo}/actions/runs/${recoveryRun}`;
    update.body = `**Apple Silicon verification exception.** GitHub could not assign a macOS ARM64 runner in [the release run](${run}). The archive and executable checksums and ARM64 format were verified. Native execution was not tested.\n\n${notes}`;
  }
  const { data } = await repos.updateRelease(update);
  console.log("Published", data.html_url);
};
