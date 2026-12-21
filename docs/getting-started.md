# Getting started with ProjMO

A PMO is the folder where you keep project records and supporting files. Your agent writes the files and tells ProjMO what changed and why. You can read the Markdown directly or use the browser to search records and follow links.

| What do you have today? | Where to begin |
| --- | --- |
| A new project or an empty records folder | [Start a new PMO](#start-a-new-pmo) |
| Notes, registers or attachments you want to keep | [Import existing project files](#import-existing-project-files) |
| A folder already managed by ProjMO | [Connect to that folder](connect.md) and [find a record](#find-a-record) |

First, [install ProjMO on Linux](install.md) or [build it on macOS](install.md#build-on-macos). The examples use a folder called `pmo` inside your project. Substitute your own folder name throughout. Copy the prompts into your agent's chat and adapt the project details.

## Start a new PMO

### 1. Create the folder

Choose a new or empty folder. If it already contains documents, [import the files](#import-existing-project-files) instead.

From your project directory, run this once. For a source build, replace the launcher with the absolute path to your `bin/projmo`.

```sh
"$HOME/.local/bin/projmo" init --root ./pmo
```

ProjMO creates the folder if needed. Expect a managed project with zero files and a default inbox for unnumbered notes. The hidden `.projmo/` directory holds the configuration and history. The inbox directory appears when you file something there.

[Connect your agent](connect.md) to the new folder. Use the same folder for the browser.

### 2. Decide what to track

The **catalog** tells your agent where records belong, which fields they need and how to number them. Start with one kind of work you actually track.

> We track delivery risks and keep informal notes. Use ProjMO to inspect the current catalog. Suggest a simple folder layout, a numbering scheme for risks and a way to mark them open or closed. Show me an example before changing anything.

If the proposal fits, tell the agent which rules to apply.

> Keep the inbox for notes. Add a risk type under `risks/` with IDs starting at RSK-001. Require a type, ID and status. Allow open and closed. Show me the resulting catalog.

### 3. File the first record

> Record an open risk called “Supplier delay”. Dispatch moved from Monday to Thursday, putting Friday delivery at risk. Check for duplicates first. Save the record through ProjMO, verify it was accepted and give me its ID and path.

With the example catalog and no earlier risks, expect **RSK-001** and this layout.

```text
pmo/
├── .projmo/
└── risks/
    └── supplier-delay.md
```

[Find the record](#find-a-record) to check the result. You can [extend the catalog](catalog.md) later as new kinds of work appear.

## Import existing project files

### 1. Prepare a working copy

Keep a backup of the originals, including ignored files and any hidden project state. If your records already live together, copy that folder. If they're spread across a repository, copy the records and supporting files you want to manage into a separate folder, preserving relative paths where possible. Leave unrelated source code out.

For example, a team has a note titled **RSK-017 — Supplier delay** that links to a spreadsheet export. Its working copy looks like this.

```text
pmo/
├── notes/
│   └── vendor.md
└── evidence/
    └── dates.csv
```

**Skip `init` for this folder.** [Connect your agent](connect.md) to the working copy and make sure it can edit files there. An existing folder can be inspected without a ProjMO configuration.

### 2. Preview without making changes

> Use ProjMO's read-only import preview on the connected folder. Confirm which folder you're inspecting. Summarize the files, existing IDs, links outside the folder and any missing attachments. Suggest how to organize them. Leave all files unchanged.

In the example, expect two unregistered files. Check the counts and sample paths against your originals. If anything is missing, resolve that before starting the import. You can stop here and keep browsing the existing files.

### 3. Review the proposed catalog

> Start the guided import in the working copy. Use our existing terminology and numbering. Show me ProjMO's catalog review with counts, examples, proposed moves, exceptions and warnings. Wait for my approval before applying the catalog or editing documents.

Starting the import saves progress. For a folder without a catalog, ProjMO asks for a review before it accepts the new structure. Counts reflect **current locations**. For example, a proposed `risks/` folder can show zero matches because `notes/vendor.md` still needs a destination.

Check where each exception will go. Confirm which documents own existing IDs, which numbers are retired and which files must stay together. Ask for a revised proposal if needed.

### 4. Approve and verify the import

Approve the proposal only when it matches your project. Include your decisions about any exceptions.

> I approve the reviewed catalog. File `notes/vendor.md` as an open risk in `risks/supplier-delay.md`. Keep RSK-017, the original wording and the link to `evidence/dates.csv`. Keep the CSV as supporting evidence. Repair affected links and report each change to ProjMO. Ask me before excluding any files. Finish the import, run the checks and list any exclusions or unresolved findings.

Expect the following result in the working copy.

```text
pmo/
├── .projmo/
├── risks/
│   └── supplier-delay.md
└── evidence/
    └── dates.csv
```

Restart the agent connection and reader after import. [Find RSK-017](#find-a-record), follow the CSV link and compare the contents with the originals. Check that both files were accepted. Review exclusions even if the import says it is complete. Keep the originals until you've verified the copy.

If interrupted, ask the agent to **resume the guided import** in the same folder. See [guided import](first-migration.md) for recovery, external files and historical numbers.

## Find a record

Ask the agent to look up the ID from your example.

> Find RSK-001 in ProjMO. Show me its status, source path and latest change reason. Quote the sentence about Friday delivery.

For the import example, substitute **RSK-017**. To check the file yourself, [start the reader](running.md#browse-a-pmo-locally) on the same folder, open the [local catalog](http://127.0.0.1:8787/) and search for the ID. Open the record and review **Change history**.

When the supplier confirms delivery, ask the agent to [update the existing record](agent-workflow.md#4-update-a-record).

> The supplier confirmed delivery on Friday. Close this risk and add the outcome. Show me the change history so I can check the original concern and the resolution.
