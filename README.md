# ProjMO

[![Latest stable release](https://img.shields.io/github/v/release/xirelogy/ProjMO)](https://github.com/xirelogy/ProjMO/releases/latest)

**English** · [简体中文](README.zh-CN.md)

ProjMO helps you and your coding agents manage a project in a folder of Markdown records and supporting files. Agents use a local MCP server to find documents, reserve record numbers and report edits. The browser lets you read records, follow links and review why a file changed.

## Get started

[Download a Linux or macOS archive](docs/install.md#download-a-release) from a release with binary assets. You can also [install ProjMO on Linux](docs/install.md) or [build it on macOS](docs/install.md#build-on-macos) from source. Then choose a walkthrough with prompts you can give your agent.

- **[Start a new PMO](docs/getting-started.md#start-a-new-pmo)** — Create a folder, choose what to track and file your first record.
- **[Import existing project files](docs/getting-started.md#import-existing-project-files)** — Preview a working copy, review the proposed structure and verify that your IDs and links survived the move.

Already have a managed PMO? Connect [Claude Code](docs/connect.md#claude-code-in-one-project), [Codex](docs/connect.md#codex-in-one-project) or [another MCP client](docs/connect.md#other-stdio-clients), then [verify the connection](docs/connect.md#verify-the-connection).

## Browse your project

From a project directory with a PMO in `./pmo`, run the following commands with the installed launcher. For a source build, replace `"$HOME/.local/bin/projmo"` with the absolute path to your `bin/projmo`. Substitute your own folder if it has a different name.

```sh
"$HOME/.local/bin/projmo" status --root ./pmo
"$HOME/.local/bin/projmo" check --root ./pmo
"$HOME/.local/bin/projmo" serve --root ./pmo
```

Open the [local reader](http://127.0.0.1:8787/). Browse a catalog, search for an ID or choose [Planned today](docs/running.md#planning-views). The reader keeps project documents read-only. Choose [Options → Language](docs/running.md#choose-a-reader-language) for English, 简体中文 or 繁體中文.

An agent can also share [temporary previews](docs/previews.md) with diagrams and questions. Save partial answers and return to them through **Previews**. Ask the agent to record decisions in the appropriate document before the preview expires or you stop the reader with Ctrl+C.

## Keep your records portable

Back up the documents, attachments and durable files in `.projmo/` together. Exclude `.projmo/.live/` from shared copies. ProjMO can rebuild its local SQLite cache from project data. See [reconciliation and recovery](docs/reconciliation.md) for details.

[User guide](docs/README.md) · [MCP tool reference](docs/mcp.md) · [Changelog and schema compatibility](CHANGELOG.md)
