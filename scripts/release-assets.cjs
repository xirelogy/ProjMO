// Run on each target host with the same artifact that will be published.
const assert = require("node:assert/strict");
const { execFileSync } = require("node:child_process");
const { createHash } = require("node:crypto");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");

const targets = ["linux-amd64", "linux-arm64", "darwin-amd64", "darwin-arm64"];
const sha256 = (bytes) => createHash("sha256").update(bytes).digest("hex");
const filename = (version, target) => `projmo-${version}-${target}.tar.gz`;

function assets(dir, version) {
  const files = targets.map(target => filename(version, target));
  const sums = files.map(name => `${sha256(fs.readFileSync(path.join(dir, name)))}  ${name}\n`).join("");
  assert.equal(fs.readFileSync(path.join(dir, "SHA256SUMS"), "utf8"), sums, "Archive checksum mismatch");
  return [...files, "SHA256SUMS"];
}

function verify(dir, { VERSION, TARGET, COMMIT, SOURCE }) {
  assets(dir, VERSION);
  const arch = process.arch === "x64" ? "amd64" : process.arch;
  assert.equal(TARGET, `${process.platform}-${arch}`);
  const archive = path.resolve(dir, filename(VERSION, TARGET));
  const cwd = fs.mkdtempSync(path.join(os.tmpdir(), "projmo-install-"));
  try {
    const run = (cmd, ...args) => execFileSync(cmd, args, {
      cwd, encoding: "utf8", env: { ...process.env, HOME: cwd },
    });
    assert.equal(run("tar", "-tzf", archive), "projmo\nSHA256SUMS\n");
    run("tar", "-xzf", archive);
    const hash = sha256(fs.readFileSync(path.join(cwd, "projmo")));
    assert.equal(fs.readFileSync(path.join(cwd, "SHA256SUMS"), "utf8"), hash + "  projmo\n");
    const info = JSON.parse(run("./projmo", "version"));
    assert.equal(info.platform, TARGET.replace("-", "/"));
    assert.equal(info.version, VERSION);
    assert.equal(info.commit, COMMIT);
    assert.match(SOURCE, /^[0-9a-f]{64}$/);
    assert.equal(info.source_sha256, SOURCE);
    if (process.platform === "linux") {
      run("./projmo", "install");
      assert.deepEqual(JSON.parse(run("./.local/bin/projmo", "version")), info);
    }
    console.log(archive, info);
  } finally {
    fs.rmSync(cwd, { recursive: true, force: true });
  }
}

if (require.main === module) verify(process.argv[2], process.env);
module.exports = { assets, sha256, targets, filename };
