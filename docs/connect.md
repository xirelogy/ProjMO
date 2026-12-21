# Connect an MCP client

ProjMO uses Model Context Protocol (MCP) over standard input and output. The client launches the binary, passes one PMO root and keeps the process alive. The [browser](running.md#browse-a-pmo-locally) runs separately. Its HTTP address is for a human reader.

Start with [Claude Code](#claude-code-in-one-project), [Codex](#codex-in-one-project) or [another stdio client](#other-stdio-clients). Your client may display the server as **ProjMO** or use the configured key, such as `projmo`.

After [upgrading](install.md#upgrade-projmo), restart each client and the reader. Call [project_status](mcp.md#project_status) to check the running build and stored project format. Review any suggested migration with the owner before changing the catalog.

## Prepare the paths

[Install ProjMO on Linux](install.md) or [build it on macOS](install.md#build-on-macos). Choose an existing directory. A folder of ordinary Markdown works for discovery. For a new PMO, [initialize an empty directory](getting-started.md#start-a-new-pmo) first.

From the project you want to connect, check the executable and PMO paths. For a source build, set `projmo_bin` to the absolute path printed after building, for example `/Users/alex/src/projmo/bin/projmo` on a Mac.

```sh
projmo_bin="$HOME/.local/bin/projmo"
printf '%s\n' "$projmo_bin"
(cd ./pmo && pwd -P)
"$projmo_bin" status --root ./pmo
```

Use the two absolute paths in the client configuration. A client may skip shell expansion of `~` and `$HOME`. Keep the launcher path to follow the active release, or [pin a version](install.md#pin-or-switch-a-release). Give the client access to execute the binary and read the folder. Managing records requires write access for both the agent’s source edits and ProjMO’s project files.

Use the same PMO root for the reader and MCP server. For persistent queries and previews, give both processes private write access to [local storage](reconciliation.md#rebuild-local-data). Restart both after a storage conversion.

For [preview questions](previews.md#ask-questions-in-a-preview), check that `tools/list` includes `preview_answers`. Start the reader before creating questions. Both processes need access to the same private preview folder and permission to communicate through a Unix socket there. If the reader is unavailable, check the root, user, cache directory and socket permissions. Restarting a reader discards its interactive previews. No schema upgrade is required.

## Share one PMO

For [advisory reservations](agent-workflow.md#coordinate-local-agents), point each client and the reader at the same ProjMO executable and the same physical managed PMO root. Source worktrees can share that path. Separate PMO directories, clones and machines coordinate independently. No PMO schema change is required. Check [private storage](reconciliation.md#local-reservation-storage) before starting.

In each thread call `project_status` and compare `reservation_holder_pid`. Threads using a single MCP server process share one identity. For independent holders, use separate server processes. A restarted server receives a new private identity even if its PID is reused. Isolated process environments can display the same PID. Use the reservation ID to identify a particular intention.

Revoking another holder's reservation requires a client that supports MCP form elicitation and presents the confirmation to the user. Check that the client shows the target, both PIDs, purpose, reason, expiry and justification before approving. ProjMO relies on the client's reply and cannot independently identify the person who responded. If the client lacks this feature or approval times out, contact the holder or wait for expiry.

### Test a reservation handoff

From a source checkout with Python 3 and Go, run the following commands. The script uses a new temporary PMO each time and removes it on exit.

```sh
make build
python3 tests/reservation-elicitation.py
```

One MCP process reserves `inbox/release-check.md` for editing. A second requests revocation for a handoff. The terminal displays the server's `elicitation/create` message. Type `decline` to keep the reservation or `approve` to revoke it. Press Enter to cancel this terminal's request. The script then checks the original reservation by ID. If another client already revoked it while this form was open, the script reports that it is no longer active. Try `renew-then-approve` to let the holder renew while the request is open. The original approval should fail and the reservation should remain. The script checks the result through the holder.

To check a Codex client's own prompt, run `python3 tests/reservation-elicitation.py --codex`. This mode starts only the holder. Enter checks the reservation without answering any form. Keep the script running. In a second terminal on the same machine, run the printed command. It adds an MCP server named `handoff` for that session only. Give Codex this task.

> Using only the handoff MCP server, list reservations on inbox/release-check.md. Request revocation of the test reservation with a unique request ID because the release review is changing hands. Let me answer the MCP form. Check the reservation again and report the result.

Decline the first form and press Enter in the first terminal to check that the reservation remains. Repeat with a fresh request ID and explicitly confirm the second form. Press Enter again and expect the holder to report that the test reservation is no longer active. To test stale approval, enter `renew` in the first terminal before answering a form. A generic prompt to run a tool is separate from the confirmation form. If the client lacks form support, the operation should fail safely and leave the reservation active. The script exits when the test reservation disappears. Use `quit` to stop early and close the temporary client session.

## Claude Code in one project

From the trusted project root, [check the paths](#prepare-the-paths) first. These commands assume the `claude` CLI is installed and your PMO is in `./pmo`. For a source build, replace `"$HOME/.local/bin/projmo"` with your absolute executable path. Change `./pmo` if your folder is elsewhere.

```sh
pmo_root=$(cd ./pmo && pwd -P) &&
  claude mcp add --scope local --transport stdio projmo -- \
    "$HOME/.local/bin/projmo" mcp --root "$pmo_root"
claude mcp get projmo
```

Expect **Connected**, transport `stdio` and the absolute path to your PMO. The `--` separates Claude Code's options from the command it launches. The shell expands both paths when you register the server. The browser can stay closed for document work.

Start a new `claude` session in the same project. Use `/mcp` to inspect `projmo`, then [verify the connection](#verify-the-connection) before editing.

**Registration scope.** `local` saves the entry for you in this project. For a team configuration, `--scope project` writes a shareable `.mcp.json`. Review the command and replace machine-specific paths before sharing it. `--scope user` makes the same PMO available across projects. See [Claude Code's MCP guide](https://code.claude.com/docs/en/mcp) for scope and approval details.

If the PMO moves or you need to correct the local entry, run the following from the same project and repeat the setup with the new path. Removing the registration leaves your PMO files intact.

```sh
claude mcp remove --scope local projmo
```

## Codex in one project

In the trusted project's `.codex/config.toml`, add this table once. Keep machine-specific paths local to your environment.

```toml
[mcp_servers.projmo]
command = "/home/alex/.local/bin/projmo"
args = ["mcp", "--root", "/home/alex/projects/atlas/pmo"]
```

Open a new Codex session in that project. Use `/mcp` to check that `projmo` is connected. Project configuration applies to trusted projects. Check your user configuration for an existing global entry if ProjMO also appears in unrelated folders.

### Optional global configuration

For a single PMO available across projects, register it in the Codex user configuration. This command makes the same root available in other sessions too. Skip this step for project-only setup.

```sh
codex mcp add projmo -- /home/alex/.local/bin/projmo mcp --root /home/alex/projects/atlas/pmo
```

## Other stdio clients

Use the client's configuration format. For clients that accept `mcpServers`, use this configuration.

```json
{
  "mcpServers": {
    "projmo": {
      "command": "/home/alex/.local/bin/projmo",
      "args": ["mcp", "--root", "/home/alex/projects/atlas/pmo"]
    }
  }
}
```

## Verify the connection

Ask the agent to perform this check before editing.

> Call ProjMO's project_status and catalog with action list. Show the file count, management state and type keys. Search for up to three files and show their relative paths. Leave the documents alone.

Compare the result with the `status` output from [Prepare the paths](#prepare-the-paths). An unmanaged folder can have files and an empty catalog. For an initialized empty PMO expect an inbox and zero documents. Continue to [choose what to track](getting-started.md#2-decide-what-to-track), [preview existing files](getting-started.md#2-preview-without-making-changes) or [edit a managed record](agent-workflow.md).

## Troubleshooting

| Symptom | Check |
| --- | --- |
| No server or tools | Verify the trusted project, client configuration, executable permission and absolute paths. Restart the client after configuration changes or a rebuild. |
| Claude Code cannot find `projmo` or reports a duplicate | Run `claude mcp get projmo` from the project where you registered it. Check the scope and PMO path before removing or replacing an entry. |
| Unexpected records | Compare the configured root with the browser and CLI roots. Relative paths depend on the launching process. |
| The terminal appears to wait after `projmo mcp` | A stdio server waits for protocol messages. Let the MCP client launch it. Keep wrapper logs on stderr. |
| Tools can read but updates fail | Check write access to the PMO, including hidden state, and the client's workspace permissions. Review the tool error before retrying. |
