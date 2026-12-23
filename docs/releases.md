# Publish a stable release

Pushing a tag with three numeric components starts the [release workflow](../.github/workflows/release.yml). Use a repository with GitHub Actions enabled, Linux and macOS runners for AMD64 and ARM64 and permission for the publishing job to write repository contents. Restrict who can push release tags. The tagged commit supplies the workflow and scripts that receive this permission.

## Rehearse before tagging

From a clean checkout of the intended commit on Linux, review the [changelog](../CHANGELOG.md), including compatibility and rollback notes. Use the [source build prerequisites](install.md#build-and-install), Git, GNU tar, gzip and Node.js 22 or later. Enter the intended tag when prompted.

```sh
read -r -p 'Stable tag including the leading v? ' tag
version=$(bash scripts/release.sh tag "$tag") &&
  make test && node --test tests/release.test.cjs &&
  make packages VERSION="$version"
```

The script accepts `vMAJOR.MINOR.PATCH` with no leading zeroes except a single zero. Suffixes and prereleases are excluded. The command creates four archives and a checksum file under `dist/$version/archives/`. It leaves the local installation alone. The Node tests simulate the GitHub API and interrupted uploads.

Verify the matching binary on each target machine. Copy the archives, checksum file and `dist/$version/source.sha256` to the same paths in an identical checkout. For example, on Linux AMD64 run the following command with the same version variable.

```sh
VERSION="$version" TARGET=linux-amd64 COMMIT="$(git rev-parse HEAD)" \
  SOURCE="$(cat "dist/$version/source.sha256")" \
  node scripts/release-assets.cjs "dist/$version/archives"
```

Use `linux-arm64`, `darwin-amd64` or `darwin-arm64` on the other hosts. The check verifies every archive checksum and the selected executable's checksum, version, commit, source digest and platform. On Linux it also installs into a temporary home and compares the launcher output.

## Push the tag

First rehearse in a disposable GitHub repository with its own remote. A successful push publishes a release there. Confirm the remote, commit and version before repeating in the production repository. Run the following only when ready to publish.

```sh
git remote get-url origin
git status --short
git log -1 --oneline
```

With a clean working tree and the reviewed commit checked out, create and push just that tag.

```sh
git tag -a "$tag" -m "ProjMO $version" HEAD &&
  git push origin "refs/tags/$tag"
```

Follow **Actions → Release**. Branch pushes and tag deletions cannot publish. The build checks the tag, runs tests, race checks and vet and packages the commit. Four read-only jobs verify those same archives on matching hosts. Only after all four succeed does the publishing job create a draft, add release notes and upload the assets. It checks the remote SHA-256 digests and tag target before making the release public.

Record the run URL, tag, commit and five asset names. Follow the [download checks](install.md#download-a-release) on each platform. Compare the output with the native job logs. GitHub also provides source downloads separately.

## Recover a failed run

- If a test, build or native check fails, inspect the failing job. For a temporary runner outage, rerun the failed jobs. If the artifact has expired, rerun all jobs.
- If an upload stops, leave the draft private. Rerun the failed job for the same tag. It reuses matching assets and replaces incomplete or mismatched uploads in its own draft. Rehearse this in the test repository by cancelling during upload, then verify the five assets after retrying.
- If a draft belongs to someone else, contains unexpected files or has lost the workflow marker, the job stops. Review it with the release owner. Never publish a partial draft by hand.
- Rerunning a published tag leaves its release and assets unchanged. If a fix requires a new commit, choose a new version and tag. Keep existing tags in place. See [rollback instructions](install.md#pin-or-switch-a-release) for installed clients.

### Recover a macOS ARM64 runner outage

If GitHub repeatedly fails to assign a hosted Apple Silicon runner, a maintainer with write access can publish the original packages with an explicit exception. Keep the tag in place. The [recovery workflow](../.github/workflows/recover-release.yml) runs from the default branch, so it can handle a tag created before that workflow was added.

1. Open the failed **Release** run. Confirm that the build, both Linux jobs and Intel macOS passed. Check that the Apple Silicon job never started and GitHub reported that a hosted runner could not acquire it. Copy the numeric run ID immediately following `/actions/runs/` in the URL.
2. Open **Actions → Recover release → Run workflow**. Select the default branch. Enter the existing tag including `v` and the failed run ID.
3. Review the loss of native coverage. The workflow checks the archive manifest, executable checksum and ARM64 Mach-O header on Linux. These checks cannot establish that the program launches on Apple Silicon.
4. To authorize publication of all four archives and `SHA256SUMS`, check the confirmation box and click **Run workflow**. The release notes disclose the missing native check and link to the original run.

Recovery requires the original unexpired `packages` artifact and a matching tag and commit. It stops if the Apple Silicon job started on any attempt, GitHub's runner failure annotation is absent, another required job failed or the package checks fail. Inspect the original run and rerun the normal workflow if needed. After publication, verify the downloads and record the native check as outstanding until tested on Apple Silicon.
