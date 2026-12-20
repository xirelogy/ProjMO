# Import an existing PMO

Connect the [MCP client](connect.md) to the existing folder. No project configuration is required. ProjMO queues tasks and checks reports. The agent chooses filing rules with the project owner, edits source files and explains each decision.

## 1. Discover what the project needs

Start with this prompt.

> Use ProjMO to preview the PMO. Summarize the inventory, external dependencies and possible catalog. Leave the files unchanged.

Call `import_pmo` with `{"action":"preview"}`. Review the counts and sample. Use `check` for the full findings. A repeated ID in a title may indicate supporting material. Check the documents and backlinks before choosing an owner.

Before starting, make a recoverable working copy including ignored files and existing hidden project state. Point the agent and client at the copy. Call `import_pmo` with `{"action":"start"}` to begin. Keep `import_id` and follow the returned `next_task`.

## 2. Establish the target structure

Use separate types for independent numbering, lifecycles or required metadata. Group related material in one recursive fallback even across many directories and formats. For an unmanaged PMO the first task is `establish_catalog`. Read the suggested files. Choose [types and destinations](catalog.md) for the project's actual work, independent of its old folder names. A managed PMO uses its existing catalog.

Identify historical numbers whose primary records are missing. For example, if an old register lists a retired risk `RSK-042`, include `"legacy_ids":["RSK-042"]` alongside `catalog` in `result`. The review shows a source path for each proposed number. Check the source with the owner, exclude examples and references to other projects, then repeat the approved list with the review ID. Changing that list requires a new review. Omit IDs that already have primary records. Adopt those records before issuing new numbers.

Suppose `notes/vendor.md` describes an existing risk RSK-017, links to a CSV outside the folder and needs a permanent home. Call `report_changes` with the returned import and task IDs. Use fresh request IDs for this session.

```json
{
  "request_id": "choose-catalog",
  "import_id": "<import_id>",
  "task_id": "catalog",
  "reason": "The project tracks numbered risks and informal notes.",
  "result": {
    "reasons": {"risk": "Independent risk sequence", "inbox": "Notes awaiting classification", "evidence": "Shared verification files"},
    "catalog": {
      "types": {
        "risk": {"root": "risks/", "id": {"prefix": "RSK", "digits": 3}}
      },
      "fallbacks": {
        "inbox": {"root": "inbox/", "default": true},
        "evidence": {"root": "evidence/"}
      }
    }
  }
}
```

Expect `state` of `review_catalog` and `accepted` of `false`. Show the owner each entry's candidate count, examples and reason, plus the exceptions and warnings. Counts reflect current paths. Here the vendor note still needs placement. Revise the proposal if needed. The catalog and source files remain unchanged during review.

After the owner approves, repeat the proposal with the same `catalog` and `reasons`, adding `"review_id":"<review_id>"` **inside** `result`. Use the returned token, a fresh `request_id` and a reason recording the decision. A changed inventory or proposal requires another review. After interruption, resume and resubmit the proposal if needed. The accepted response records the catalog and issues the first file task. The agent creates directories when needed.

## 3. Review external dependencies

For `review_artifacts`, resolve references from the original document location before moving it. ProjMO identifies local dependencies without reading external targets. Inspect only authorized evidence. Treat inline paths as hints. Never execute a linked file as part of discovery.

- Copy necessary evidence under the PMO and update every referring document. Keep one copy for shared evidence.
- For bulky reproducible output, retain a concise finding, limitations and reproduction steps when adequate. Explain any removed references. Leave external originals intact.
- Flag missing or sensitive evidence. Get a decision before discarding unique material or resolving ambiguous ownership. For `resolve_identity`, distinguish a primary record from supporting references.

Include `task: true` on numbered types selected for [effort tracking](effort.md). Review existing field meanings and units before enabling it. Adopt referenced implementations first or report the connected records together.

## 4. Execute and verify a batch

For the example file task, use `guide` with `{"type":"risk","title":"Supplier"}` for placement. Preserve the existing ID during adoption. Reserve numbers only for new records. Move the note to `risks/supplier.md`, retain the original prose and add the metadata and corrected link shown here.

```markdown
---
type: risk
id: RSK-017
---
# RSK-017 — Supplier

[Results](../evidence/RSK-017/results.csv)
```

Copy the approved CSV to the linked location and repair inbound links. Include the issued path and any connected edits in one `report_changes` batch. Substitute `next_task.id` from the latest response.

```json
{
  "request_id": "adopt-supplier",
  "import_id": "<import_id>",
  "task_id": "<next_task.id>",
  "reason": "Preserved the supplier risk and brought its evidence into the PMO.",
  "changes": [
    {"old_path": "notes/vendor.md", "path": "risks/supplier.md"},
    {"path": "evidence/RSK-017/results.csv", "container": "evidence", "attachment_to": "RSK-017"}
  ]
}
```

For an intentional exclusion, send `"result": {"exclude": true}` in place of `changes` with a specific reason and the current task identifiers. Exclusion leaves the file outside the accepted inventory. It can still appear in `check`.

## 5. Resume and finish

- Follow each receipt's `next_task`. After interruption call `import_pmo` with `{"action":"resume"}`. Use the newly issued task ID. For `recover` inspect partial moves before editing. Report the original and current path together.
- Inspect warnings on `needs_input`. On `complete` review `excluded`, run `check`, and verify important links and heading fragments manually.
- Keep the import inventory and issued task with the PMO. Restart the reader and agent after adoption so temporary previews use the new local directory.
- Reopen a detached copy with a [fresh SQLite cache](reconciliation.md). Find the adopted record, read the evidence metadata and verify backlinks and history without the original checkout.
