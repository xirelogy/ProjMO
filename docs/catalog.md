# Project catalog and fallback containers

The catalog in `.projmo/project.yaml` determines where files belong, which front matter to require and how to number records. The CLI and MCP tool use the same definitions.

## Establish a catalog

For a disposable project, [build ProjMO](running.md) and run these commands from the repository root. Save the printed root and use it when [connecting your client](connect.md). For a folder that already contains records, follow [guided import](first-migration.md) instead.

```sh
root=$(mktemp -d)
printf '%s\n' "$root"
bin/projmo init --root "$root"
bin/projmo catalog add type risk --root "$root" \
  --label Risk --root-dir risks/ --template '{slug}.md' --prefix RSK --digits 3 \
  --required type,id,status --statuses open,closed
bin/projmo catalog list --root "$root"
bin/projmo catalog show type risk --root "$root"
```

`init` creates the default inbox definition. It refuses a managed root or one containing visible source files. The catalog now has a numbered `risk` type and an unnumbered `inbox` fallback. The agent creates directories as it files records.

An agent can perform the same addition with [catalog](mcp.md#catalog) after initialization. Choose one interface for the addition. Repeating `add` for an existing key fails.

```json
{
  "action": "add",
  "kind": "type",
  "key": "risk",
  "definition": {
    "label": "Risk",
    "root": "risks/",
    "template": "{slug}.md",
    "id": {"prefix": "RSK", "digits": 3},
    "required": ["type", "id", "status"],
    "statuses": ["open", "closed"]
  }
}
```

## Project rules

| Field | Meaning |
| --- | --- |
| `path` | Legacy unique, single-directory Markdown pattern such as `risks/{slug}.md`. Choose either `path` or `root`. |
| `root` | Relative directory for a type or fallback. The CLI uses `--root-dir`. |
| `recursive` | Include descendants by default. Use `--recursive=false` to accept direct children only. |
| `template` | Optional new filename with one `{slug}`. Defaults to `{slug}.md`. Numbered primary records require Markdown. |
| `label` | Optional display name. Use the key in front matter and tool arguments. |
| `id` | Optional type-only sequence. Use a unique prefix and a minimum width of 1–16 digits. Omit for unnumbered types. |
| `required` | Fields a typed record must supply through front matter or reported metadata |
| `statuses` | Allowed labels in order, either as a flat list or in [groups](#status-categories). |
| `task` | Enable [engineering effort](effort.md) on a numbered task type with `true` or CLI `--task`. Choose either `task` or `batch`. |
| `batch` | Enable an ordered `members` list on a numbered type with `true` or CLI `--batch`. |
| `register` | Optional type setting via MCP. Give a Markdown `path` and named `section` for a generated table. |
| `default` | Select at most one fallback as the default. Fallbacks accept no type schema. |

Tasks and batches support optional [numeric priority](effort.md#numeric-priority). Review any existing `priority` fields before enabling either type.

For an existing register, supply exactly one marker pair such as `<!-- projmo:begin risks -->` and `<!-- projmo:end risks -->` for section `risks`. Keep authored prose outside that region.

Use `catalog update type risk` with a **complete replacement** definition, including unchanged options. Use `show` first. Placement, numbering and register changes are restricted when the key has accepted records or reservations. Adding a definition leaves existing files in place.

## Status categories

Each type can define which statuses mean **open** (outstanding) or **closed** (finished). A pending task and a deferred risk can both be open. The same label can have a different meaning on another type.

The first grouped definition can raise the catalog schema. Back up the PMO including `.projmo/` and [check compatibility](install.md#compatibility) for every client and reader before enabling groups.

On the disposable risk project above, use `catalog show` to check the current definition. To replace it, call MCP `catalog` with the complete definition, keeping the other options unchanged.

```json
{
  "action": "update",
  "kind": "type",
  "key": "risk",
  "definition": {
    "label": "Risk",
    "root": "risks/",
    "template": "{slug}.md",
    "id": {"prefix": "RSK", "digits": 3},
    "required": ["type", "id", "status"],
    "statuses": {
      "open": ["open", "pending", "in-progress", "deferred"],
      "closed": ["closed", "cancelled"]
    }
  }
}
```

The equivalent CLI command uses the same `root` shell variable as the setup example.

```sh
bin/projmo catalog update type risk --root "$root" \
  --label Risk --root-dir risks/ --template '{slug}.md' --prefix RSK --digits 3 \
  --required type,id,status --open-statuses open,pending,in-progress,deferred \
  --closed-statuses closed,cancelled
```

The resulting `statuses` field in `.projmo/project.yaml` can be read as follows.

```yaml
statuses:
  open: [open, pending, in-progress, deferred]
  closed: [closed, cancelled]
```

- Use exact, nonempty labels once per type. Supply at least one label. Templates use the first open label, or the first closed label if there are no open labels. The agent writes only `status`.
- The groups define the allowed values for new reports. Keep all labels that existing records will still use. Changing a mapping takes effect on the next query without modifying documents, accepted history or per-file indexes.
- A flat `statuses` array or CLI `--statuses` still validates exact labels and leaves them unclassified, even if a label is literally `open`. Unmapped and missing statuses also remain unclassified. Use **All** or an exact status search to find them.
- Verify with `catalog show` and [search](mcp.md#search) using `{"status_category":"open","type":"risk"}`. An accepted risk with `status: deferred` appears as open. Remove `type` to search every mapped workflow.

## Delivery batches

Adding the first batch type can raise the catalog schema. Back up the full PMO including `.projmo/` and [check compatibility](install.md#compatibility) for every client and reader first.

A batch is a numbered record with its own status. Any numbered type can opt in. Each project chooses its type key, label, prefix and number width. For example, a type named `wave` with `batch: true` can issue `WAV-01`. For the disposable project above, first [file a risk](agent-workflow.md) and then run the following from the repository root with the same `root`.

```sh
bin/projmo catalog add type wave --root "$root" --root-dir waves/ \
  --prefix WAV --digits 2 --batch --required type,id,status \
  --open-statuses planned,active --closed-statuses delivered,cancelled
```

For MCP `catalog`, set `"batch": true` in the definition. To convert an existing type, use `show` and `update` with the complete definition. Check existing `members` fields first. Omitting the field in a document means an empty batch. Other types retain their own metadata semantics.

1. Call `guide` and `reserve_id` for two waves titled **Supplier review** and **Launch**. Reserve both before writing files. Assume the returned IDs are `WAV-01` and `WAV-02` and the accepted risk is `RSK-001`. Substitute the actual IDs and use the returned paths and templates.
2. In the first template replace `members: []` with `members: [RSK-001]`. In the second, use the first wave as a sub-batch. For example, the second file could read as follows.

```markdown
---
id: WAV-02
type: wave
status: active
target_version: "2.4"
target_date: "2027-03-10"
members: [WAV-01]
---
# WAV-02 — Launch
```

3. Report both files together with their reservation tokens, a reason and a unique request ID. Check the receipt, then call `related` with `{"path":"WAV-02"}`. Expect a wave and its risk with their latest accepted statuses. Open the [reader](running.md#browse-a-pmo-locally) at `/docs/WAV-02` to see both.

Use current IDs, including already closed work. Ordinary Markdown links and mentions have no effect on membership. Parent, child and task statuses change independently. Quote `target_version` as a string to preserve values such as `"2.10"`. Use quoted YYYY-MM-DD dates for optional `target_date` and actual `completed_on`. An earlier completion date leaves the acceptance timestamp intact.

A report can introduce members and parents together. It rejects unknown IDs, repeated direct members and cycles. When correcting or removing an ID, update all referring batches in the same report. A task can appear in several branches. The reader counts each task ID once. Check direct parents through `member_of` before moving work. A task status update requires only the task file.

## Recursive roots

Group reports, logs and images by the purpose they share. For example, after initialization, run the following to file a whole verification tree under one fallback.

```sh
bin/projmo catalog add fallback evidence --root "$root" --root-dir verification/
```

The equivalent MCP definition is `{"root":"verification/"}`. Both `verification/team-a/report.json` and `verification/team-b/report.json` keep their names. A template like `{slug}.log` or `{slug}` only suggests a filename for creation. Use relative subfolders under the root. Hidden components, traversal, absolute paths and symlinks are rejected.

A report preserves the accepted assignment on edits and moves within its destination. To change membership explicitly, supply a valid `type` or `container` and keep front matter consistent. A new file uses the explicit assignment or declared type first, then the most specific matching root. Equal candidates require a choice. Legacy typed patterns still require typed front matter. Adding a more specific root leaves previously accepted files alone. To widen a single-directory pattern to a recursive root, back up the PMO and [check compatibility](install.md#compatibility) first. Use `catalog show`, replace `"path":"notes/{slug}.md"` with `"root":"notes/"` and send the full definition with `update`. Check that all accepted paths still fit. Repeat for each entry you want to change.

## Choose a destination

Use a numbered type for work with an independent lifecycle. Use an unnumbered type for material with a known purpose such as meeting notes. For unclassified material call `guide` with `{"container":"inbox","title":"Vendor call"}`. File the note at the suggested path and report it with `container` set to `inbox`. Skip reservation. Use `search` with `{"container":"inbox"}` to review the queue.

## Classify an item later

Read the note and check its backlinks. Get its accepted version with `guide` by relative path. Separately request a template for the new type and [reserve a number](agent-workflow.md) if needed. Move the file, add required fields, preserve its wording and repair incoming links. Report the destination, `old_path`, `base_version`, reservation and any other edited paths together. Verify the new record's history.

## Change a managed catalog

Back up the entire PMO, including hidden state. Use the same build for all connected clients. Reconcile outstanding edits, missing files and scan warnings first. Keep other editors idle during application. ProjMO locks the root for cooperating clients. Direct filesystem edits bypass that lock.

Each operation starts with a preview and requires a separate apply request. The examples below are independent. Substitute your own root, catalog keys and IDs.

| Operation | Effect |
| --- | --- |
| `rename` | Change a key to an unused key, keeping the definition, paths and numbering. Update typed front matter or fallback membership. |
| `delete` | Remove an empty definition. Existing records and outstanding reservations block removal. |
| `migrate` | Move all records into an existing type or fallback of the same kind and retire the source key. Preserve statuses and filename slugs under the destination path template. |

For example, on the disposable risk project above, either of these commands prints a plan without changing project files.

```sh
bin/projmo catalog rename type risk --target exposure --root "$root"
bin/projmo catalog delete fallback inbox --root "$root"
```

### Consolidate snapshot folders

Suppose four fallbacks named `alpha`, `beta`, `gamma` and `delta` hold accepted files under `snapshot/`. Preview one new parent container on your backup copy.

```sh
bin/projmo catalog consolidate fallback evidence --root "$root" \
  --sources alpha,beta,gamma,delta --root-dir snapshot/
```

For MCP use `catalog` with `{"action":"consolidate","kind":"fallback","key":"evidence","sources":["alpha","beta","gamma","delta"],"definition":{"root":"snapshot/"}}`. For an existing recursive destination, omit `--root-dir` or `definition`. Leave the destination out of the source list.

Inspect `affected`, `conflicts`, the resulting catalog and the empty `moves` and `documents`. Resolve missing or modified members and choose a root covering all source members. Unrelated edits can stay pending. After reviewing the preview, set `plan_id` to the returned value and apply once.

```sh
bin/projmo catalog consolidate fallback evidence --root "$root" \
  --sources alpha,beta,gamma,delta --root-dir snapshot/ \
  --apply "$plan_id" --request-id combine-snapshot-1 \
  --reason "Keep one verification tree with its original filenames."
bin/projmo check --root "$root"
```

Verify `updated` and `history`. Each reassigned member gains one version with the same hash and path. ProjMO replaces the affected JSON entries, preserves links and counters, retires the source keys and carries forward any default. Existing artifacts or unregistered files outside those assignments require separate review. Report them explicitly to include them. For other migrations involving a root, the destination must already cover the current paths. Plan separate moves with link repairs if needed.

### Combine two numbered types

Suppose `case` holds CS-01 and `ticket` already owns T-001. To keep the first case's sequence number, assign T-002 to the existing ticket in the **same mapping**. Use this CLI preview on a project with these two types.

```sh
bin/projmo catalog migrate type case --target ticket \
  --map CS-01=T-001,T-001=T-002 --root "$root"
```

Through MCP, call [catalog](mcp.md#catalog) with these arguments.

```json
{
  "action": "migrate",
  "kind": "type",
  "key": "case",
  "target": "ticket",
  "mapping": {"CS-01": "T-001", "T-001": "T-002"}
}
```

All assignments take effect together. The previous ticket retains its own history under T-002. Anyone using its former T-001 link will now see the case. Share the new link with those readers. Vacated CS-01 links redirect to T-001.

Both types must use numbering or both must be unnumbered. Omit the mapping for unnumbered types and fallback containers. The destination must accept each record's existing status and required fields. ProjMO rejects conflicting paths, duplicate target IDs, incomplete mappings and protected numbers. Resolve outstanding reservations before retiring a key.

### Review and apply

Inspect `moves` (destination to source), `documents` (final Markdown by destination) and the resulting `catalog`. Check the meaning of ID references in prose, code and examples. Automatic substitutions can affect a historical example that uses the same ID. Review local links, fragments and references outside the PMO separately.

For exceptions, supply `--documents edits.json` on both calls, or use MCP `documents`. This JSON object maps **original** relative paths to complete, reviewed final Markdown strings. Include all required edits and new metadata for each supplied file. ProjMO uses that content in place of automatic substitutions for the file and regenerates managed register sections. Preview again after any change.

To apply the reviewed mapping, substitute the returned `plan_id` and use a request ID unique within the PMO.

```sh
bin/projmo catalog migrate type case --target ticket \
  --map CS-01=T-001,T-001=T-002 --root "$root" \
  --apply "$plan_id" --request-id combine-cases-1 \
  --reason "Consolidate the support queue while preserving each record's history."
bin/projmo check --root "$root"
```

Use the same three apply flags on a reviewed rename or delete. For MCP add `plan_id`, `request_id` and `reason` to the preview arguments. The operation records one event and updates any legacy text indexes. Check the receipt, links, history and findings. No separate file report is needed for these changes.

If a preview becomes stale, inspect the current inventory before generating a new plan. Once application begins, keep the exact request, including any supplied Markdown. After an interruption, rerun that request to finish the pending operation. Other operations return an error until recovery completes. Preserve `.projmo/pending-catalog.json` until ProjMO clears it. If an editor changed a file mid-operation, save the edit separately and reconcile it against the backup and reviewed output before retrying.

