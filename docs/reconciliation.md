# Managed files and index recovery

Run `bin/projmo check --root ./pmo` or call [check](mcp.md#check) with `{}`. Compare observed files with the accepted inventory. Review `warnings` first, especially skipped symlinks or inaccessible locations. Resolve scan problems before concluding that files were removed.

## Reconcile in both directions

| Finding | Action |
| --- | --- |
| `unregistered` | Inspect the file. Choose a type or fallback and report its placement. Use [import](first-migration.md) to adopt existing numbered records. |
| `changed` | Compare the source with the accepted metadata and history. Reconcile edits and report against the accepted version. |
| `missing` | Look for a move. Restore the file, report both paths, or confirm an intentional deletion. |
| `invalid_metadata`, `duplicate_id` or `review_identity` | Check the catalog, primary owner and supporting documents before changing any ID. |
| `broken_link` or `check_anchor` | Check the target and heading. Repair links and report the edited documents. |
| `external` or `review_path` | Inspect the original context. Bring required evidence inside the PMO and resolve stale references. |
| `index_mismatch` or `orphan_index` | Run `sync`, then repeat `check`. Investigate remaining orphans against accepted history. |

`search` can show unregistered and changed files before acceptance. Use [report_changes](mcp.md#report_changes) to accept reviewed edits. An index repair preserves the prior accepted inventory.

## What survives a rebuild

Keep Markdown, attachments and the durable contents of `.projmo/` together in backups or version control. Exclude the disposable `.projmo/.live/` directory. `project.yaml` holds the catalog, `imports/` holds session state and `events/` preserves accepted changes, claims and number allocations. Restore lost catalog or event data from backup. Metadata and hashes cannot recover deleted prose.

Events also preserve container or type, attachment owner and metadata for files without front matter. On a move, report `old_path` and `base_version`. If the path leaves its destination, supply the new assignment. Rebuilding the cache never infers a different owner from a newer root.

## Convert project storage

New PMOs use incremental history and [rebuildable local data](#rebuild-local-data). If your PMO uses per-document JSON indexes, conversion replaces those indexes with a local cache and compacts accepted history. You can also [repair the existing indexes](#legacy-index-repair) without converting.

Check `status`, `check` or MCP [project_status](mcp.md#project_status) for a storage upgrade. Compare `upgrade.to_schema` with the [formats supported by every client and reader](../CHANGELOG.md#schema-compatibility). If the suggested upgrade is for effort ranges, skip to [Enable effort ranges](#enable-effort-ranges). Proceed with conversion only after owner approval.

1. Finish any pending catalog operation. Save decisions you need as source records before stopping connected clients and readers. Back up the complete PMO, including hidden metadata, outside the project. Keep this backup for rollback.
2. For a managed folder at `./pmo`, inspect the initial check, run the conversion and compare the resulting counts and findings.

```sh
bin/projmo check --root ./pmo
bin/projmo upgrade --root ./pmo
bin/projmo status --root ./pmo
bin/projmo check --root ./pmo
```

3. Verify that `project_schema` matches the suggested target. Review warnings, pending paths and history. Commit the catalog, ignore rule, event replacements and verified index removals together. Restart all clients with the new binary.

The upgrade stages JSON Lines files alongside the original events, verifies replay, then switches the catalog. Cleanup removes matching old events and generated JSON entries. Inspect any remaining files under `.projmo/index/` before deciding what to keep. If interrupted, retry `upgrade` on the same root. For conflicting files or damaged history, keep the failed copy for investigation and restore the whole backup before retrying. To return to the original release, restore the backup and reconcile any subsequent edits separately.

Each file in `.projmo/events/` represents one transaction. Input references identify earlier accepted records by event and result number. Changed fields, link symbols, headings and ID mentions occupy separate lines. A checksum and the preceding event's hash help detect damaged or divergent history. Preserve the entire sequence. Do not merge concurrent allocations by renumbering event files.

## Enable effort ranges

Check `guide.effort_ranges` on a task. If true, the project already supports ranges. If `project_status` recommends a storage upgrade, [convert project storage](#convert-project-storage) first and check again. You can continue to use single estimates without enabling ranges.

When `project_status` offers [estimate ranges](effort.md#estimate-a-range), get owner approval and confirm that every client and reader supports `upgrade.to_schema`. Stop them and back up the full PMO including hidden files outside the project. Substitute your actual root for `./pmo`.

```sh
bin/projmo check --root ./pmo
bin/projmo upgrade --effort-ranges --root ./pmo
bin/projmo check --root ./pmo
```

Compare counts and findings. The command updates the catalog schema and leaves task files and accepted history intact. Restart clients and verify that `project_schema` matches the suggested target and `guide.effort_ranges` is true. To roll back the conversion, restore the backup and reconcile later work separately.

## Rebuild local data

For projects with incremental history, commit `.projmo/.gitignore` with the final rule below.

```gitignore
/.live/
```

SQLite and ordinary previews live under `.projmo/.live/`. [Previews with questions](previews.md#ask-questions-in-a-preview) use this directory for reader discovery and a Unix socket. The exchange itself lives only in reader memory. An ignore rule cannot hide previously tracked files. If `check` flags them, review them and remove them from Git's index before sharing. Keep this directory private. Exclude it from copies and exports even when Git is absent.

After a fresh checkout, `status`, `sync`, the reader and ordinary MCP queries automatically build query data from source files. The event log supplies the accepted comparison baseline. A missing, changed or unregistered document retains its state. A missing source or temporary preview cannot be recovered from the log. To test, open a copy without `.live` and run `status` followed by `check`. The CLI `check` command uses memory and leaves a missing directory absent. If private storage is unavailable, queries can use memory and previews may be unavailable. Check permissions and the ignore rule. Stop clients before clearing local storage.

## Local reservation storage

ProjMO stores [advisory reservations](agent-workflow.md#coordinate-local-agents), retry receipts and the last 100 revocations in `.projmo/.live/reservations.sqlite`. Every supported managed schema can use this feature. For an older PMO, add `/.live/` as the final rule in `.projmo/.gitignore` and commit the ignore file. Keep the directory private to the current user and writable. If storage is unavailable, fix access and call `reservations` again. An empty list confirms the check succeeded.

Restarting clients or rebuilding the query index preserves active reservations. Removing `.live` or restoring without it loses all local coordination state. Old revisions become invalid. Check with the other agents and obtain fresh revisions before reserving again. Permanent number allocations and accepted history survive in the events.

## Legacy index repair

For projects using per-document JSON indexes, ProjMO prunes empty index parents after a move, deletion or reclassification. A `sync` also removes previously empty branches below the index root. It leaves unrelated files and symlinks alone.

Per-document JSON under `.projmo/index/` and the local SQLite cache are derived. To repair indexes, run the following from the repository root.

```sh
bin/projmo sync --root ./pmo
bin/projmo check --root ./pmo
```

`sync_findings` lists discrepancies encountered during repair. The subsequent `index_findings` shows what remains. ProjMO rewrites mismatched entries and only removes orphan entries it can identify from history.

For these legacy schemas on Linux, SQLite lives below the user's cache directory under `projmo`. An unwritable cache can lead to in-memory SQLite. To test rebuilding without disturbing your normal cache, use a new directory for one process.

```sh
XDG_CACHE_HOME=$(mktemp -d) bin/projmo status --root ./pmo
```

## Number allocation

ProjMO derives each sequence from permanent allocations, accepted record identities and [historical numbers confirmed at import](first-migration.md#2-establish-the-target-structure). Deleting a record leaves its number occupied. A [corrected ID](agent-workflow.md#correct-a-numbering-jump) remains unavailable for reuse and stops advancing the sequence. Leading zeros and prefix case do not create independent numbers.

Markdown mentions remain searchable. If an import recorded a claim without its source, ProjMO skips that number when reached. A distant claim leaves the next number unchanged. An unreported ID declaration at the next number requires reconciliation. Running `check` or rebuilding SQLite preserves accepted history.

[Update all clients](install.md#upgrade-projmo) that issue numbers before [correcting a numbering jump](agent-workflow.md#correct-a-numbering-jump). No format conversion is needed.

## Current limits

- Recheck after large edits or missed filesystem notifications. Path hints and heading fragments need human review.
- Clients sharing one root coordinate reservations. Independent clones can allocate the same number.
- Accepted history records reasons, metadata and hashes. Use backups or version control to compare earlier document text.
