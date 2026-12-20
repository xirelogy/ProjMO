# Install ProjMO for local agents

The CLI, MCP server, SQLite engine and browser assets travel together in one executable. Each MCP client launches its own process with a PMO root. On Linux, install a release once per user. On a Mac, [build from source](#build-on-macos) and use the executable directly.

## Build on macOS

Install [Go](https://go.dev/dl/) 1.25 for your Mac. Choose the **arm64** installer for Apple silicon or **amd64** for Intel. In Terminal, open the ProjMO source directory containing `go.mod` and run these commands.

```sh
go version
go env GOOS GOARCH
CGO_ENABLED=0 go build -buildvcs=false -o bin/projmo ./cmd/projmo
bin/projmo version
printf '%s\n' "$PWD/bin/projmo"
```

Check that `platform` is `darwin/arm64` or `darwin/amd64`. The final line prints the absolute executable path for [MCP setup](connect.md#prepare-the-paths). A direct build reports a development version. It needs no separate SQLite installation and leaves your launcher settings unchanged.

To try the reader, replace the example folder with an existing directory. Open the local URL printed by `serve`. Press Ctrl+C to stop it.

```sh
bin/projmo check --root "$HOME/projects/atlas/pmo"
bin/projmo serve --root "$HOME/projects/atlas/pmo"
```

Use the same executable for the reader and MCP client. The [versioned installation](#build-and-install) below uses GNU command-line tools. The direct Go build works without those tools.

### Cross-compile for macOS

From the source directory on another build host with Go, choose the command for your target Mac. Both commands can run in the same source tree.

```sh
# Apple silicon
GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go build -buildvcs=false -o bin/projmo-darwin-arm64 ./cmd/projmo
# Intel
GOOS=darwin GOARCH=amd64 CGO_ENABLED=0 go build -buildvcs=false -o bin/projmo-darwin-amd64 ./cmd/projmo
```

Transfer the matching executable through a trusted channel and preserve its executable permission. Run its `version` command on the Mac and use its actual filename in place of `bin/projmo`. Cross-compilation checks the build only. Verify the reader and [MCP connection](connect.md#verify-the-connection) on the target Mac before using it with your project.

## Install a packaged binary

Use a trusted build for your Linux architecture. From the directory containing `projmo` and its `SHA256SUMS`, run as your normal user.

```sh
sha256sum -c SHA256SUMS && ./projmo install
"$HOME/.local/bin/projmo" version
"$HOME/.local/bin/projmo" versions
```

Check that the expected release is active. If the checksum fails, obtain a fresh copy from a trusted source. The checksum detects accidental changes. Verify the origin of the files separately.

## Build and install

On Linux, use Go 1.25, GNU Make, Bash, GNU coreutils and GNU findutils. From the matching release source directory, enter the release number from the [changelog](../CHANGELOG.md) in `MAJOR.MINOR.PATCH` form when prompted. The build uses the number you supply.

```sh
read -r -p 'Release number for this source tree? ' version
make test && make install VERSION="$version"
"$HOME/.local/bin/projmo" version
"$HOME/.local/bin/projmo" versions
```

`make install` builds with CGO disabled, verifies the executable against its generated checksum and activates it. To try a development checkout, use [`make build`](running.md) and run `bin/projmo` directly. The installer accepts release builds only.

## Connect a client

| Location under your home directory | Purpose |
| --- | --- |
| `.local/bin/projmo` | Stable launcher for clients |
| `.local/share/projmo/current` | Symlink to the active release |
| `.local/share/projmo/versions/<version>/` | Installed executable and `SHA256SUMS` |

Use the absolute launcher path in [MCP setup](connect.md). To use the short command in your shell, run `export PATH="$HOME/.local/bin:$PATH"`.

## Upgrade ProjMO

1. Run `"$HOME/.local/bin/projmo" check --root ./pmo` with your current installation. Substitute your project root. Review the [changelog](../CHANGELOG.md) for changes that affect your project.
2. Install the new build. If you pinned any clients, update their paths. Copy any decisions you need from interactive previews into project documents before stopping a reader. Even saved replies live only in reader memory.
3. Restart every MCP client and reader sharing the PMO. Existing processes keep the binary they loaded. In each client, call [project_status](mcp.md#project_status) and check that `build.version` matches the launcher's `version` output.
4. Repeat `check` and compare counts and findings. Installing a release and opening the project leave its format unchanged.

## Compatibility

`project_schema` identifies the stored PMO format. `build.pmo_schema` is the highest format a client supports. Check the [compatibility table](../CHANGELOG.md#schema-compatibility) before enabling catalog features that raise the schema. Back up the full PMO, including hidden metadata, before any format change.

For an optional `upgrade` suggestion, review its benefit and steps with the owner. Follow the guide to [convert project storage](reconciliation.md#convert-project-storage) or [enable effort ranges](reconciliation.md#enable-effort-ranges). Verify each conversion before proceeding to the next.

## Pin or switch a release

To pin a client, use the absolute path ending in `.local/share/projmo/versions/<version>/projmo`, replacing `<version>` with an installed number. Other clients can follow the stable launcher. Reinstalling an identical binary is safe. The installer refuses a different binary with the same version or an unrelated launcher.

To switch the stable launcher, choose a compatible installed release.

```sh
"$HOME/.local/bin/projmo" versions
read -r -p 'Installed release to activate? ' version
"$HOME/.local/bin/projmo" use "$version"
"$HOME/.local/bin/projmo" version
```

Activation verifies the checksum and switches the symlink atomically. Restart clients and readers and confirm the selection with `project_status`.

**Rollback after a format change.** Switching binaries leaves project data untouched. If the selected release cannot read your PMO, return to a compatible binary or restore a complete pre-conversion backup and reconcile later edits separately. Never remove a schema marker to force compatibility.

## Copy a build to another machine

From the release source directory, set `version` as in [Build and install](#build-and-install) and run `make release VERSION="$version"`. Transfer `dist/$version/projmo` and `dist/$version/SHA256SUMS` through a trusted channel to a Linux machine with the same architecture. Preserve the executable permission and [install the packaged binary](#install-a-packaged-binary). The receiving machine needs no Go toolchain or source checkout.

`projmo version` reports the application version, platform, Go toolchain, source checksum, Git revision when available and supported PMO and SQLite schemas. The release source checksum covers Go files, module files, embedded browser assets and the Makefile. An unavailable Git revision appears as `unknown`.
