// Only a hosted runner acquisition failure can replace the Apple Silicon smoke test.
const assert = require("node:assert/strict");
const { execFileSync } = require("node:child_process");
const path = require("node:path");
const { assets, filename, sha256 } = require("./release-assets.cjs");

const apple = "verify (darwin-arm64, macos-15)";
const required = [
  "build",
  "verify (linux-amd64, ubuntu-24.04)",
  "verify (linux-arm64, ubuntu-24.04-arm)",
  "verify (darwin-amd64, macos-15-intel)",
];

async function recovery(github, repo, tag, runID) {
  const version = execFileSync("bash", ["scripts/release.sh", "tag", tag], { encoding: "utf8" }).trim();
  assert.match(runID, /^[1-9][0-9]*$/);
  const { actions, checks } = github.rest;
  const request = { ...repo, run_id: runID };
  const { data: run } = await actions.getWorkflowRun(request);
  assert(run.path === ".github/workflows/release.yml" && run.event === "push" &&
    run.head_repository.full_name === repo.owner + "/" + repo.repo && run.head_branch === tag &&
    run.status === "completed" && run.conclusion === "failure", "Expected failed Release push for this tag");

  const jobs = await github.paginate(actions.listJobsForWorkflowRun, { ...request, filter: "all", per_page: 100 });
  const latest = jobs.filter(job => job.run_attempt === run.run_attempt);
  assert.equal(latest.length, required.length + 2, "Unexpected release job set");
  for (const name of required) {
    assert(latest.some(job => job.name === name && job.conclusion === "success"), name + " must pass");
  }
  assert(latest.some(job => job.name === "publish" && job.conclusion === "skipped"), "Expected skipped publication");
  const missing = latest.find(job => job.name === apple);
  assert(missing, "Missing macOS ARM64 job");
  for (const job of jobs.filter(job => job.name === apple)) {
    assert(job.conclusion === "cancelled" && !job.runner_id && !job.runner_name && job.steps.length === 0,
      "macOS ARM64 verification failed or started");
  }
  const annotations = await github.paginate(checks.listAnnotations, {
    ...repo, check_run_id: new URL(missing.check_run_url).pathname.split("/").pop(),
  });
  assert(annotations.some(a => a.annotation_level === "failure" &&
    a.message === "The job was not acquired by Runner of type hosted even after multiple attempts"),
    "GitHub did not confirm a hosted runner acquisition failure");

  const packages = (await github.paginate(actions.listWorkflowRunArtifacts, request))
    .filter(a => a.name === "packages");
  assert.equal(packages.length, 1, "Expected one packages artifact");
  const [artifact] = packages;
  assert(!artifact.expired && artifact.workflow_run.head_sha === run.head_sha &&
    /^sha256:[a-f0-9]{64}$/.test(artifact.digest), "Expired or mismatched artifact");
  return { version, commit: run.head_sha, artifact: String(artifact.id) };
}

// Inspect the original binary as data on Linux. Never execute a release artifact here.
function inspectApple(dir, version) {
  assets(dir, version);
  const file = path.join(dir, filename(version, "darwin-arm64"));
  const tar = (...args) => execFileSync("tar", args, { maxBuffer: 128 * 1024 * 1024 });
  assert.equal(tar("-tzf", file).toString(), "projmo\nSHA256SUMS\n");
  const binary = tar("-xOzf", file, "projmo");
  assert.equal(tar("-xOzf", file, "SHA256SUMS").toString(), sha256(binary) + "  projmo\n");
  // Little-endian Mach-O 64, CPU_TYPE_ARM64, MH_EXECUTE.
  assert(binary.readUInt32LE(0) === 0xfeedfacf && binary.readUInt32LE(4) === 0x0100000c &&
    binary.readUInt32LE(12) === 2, "Expected a macOS ARM64 executable");
}

module.exports = { recovery, inspectApple };
