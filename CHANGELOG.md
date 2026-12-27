# ProjMO changelog

Use `projmo version` to identify your executable. For a managed folder, `projmo status --root ./pmo` reports the format in `project_schema`. See [how to upgrade](docs/install.md#upgrade-projmo) for installation, checks and rollback.

## Schema compatibility

| Release | Release date | PMO schemas supported | SQLite schema | What changes the PMO format |
| --- | --- | --- | --- | --- |
| [0.1.10](#0110) | 2026-12-26 | 1–7 | 2 | No change |
| [0.1.9](#019) | 2026-12-22 | 1–7 | 2 | No change |
| [0.1.8](#018) | 2026-12-21 | 1–7 | 2 | No change |
| [0.1.7](#017) | 2026-12-20 | 1–7 | 2 | No change |
| [0.1.6](#016) | 2026-12-19 | 1–7 | 2 | No change |
| [0.1.5](#015) | 2026-12-17 | 1–7 | 2 | Optional effort ranges require schema 7 |
| [0.1.4](#014) | 2026-12-17 | 1–6 | 2 | New PMOs and explicit storage conversions use schema 6 |
| [0.1.3](#013) | 2026-12-17 | 1–5 | 2 | Batches require schema 4. Task types and effort rules require schema 5 |
| [0.1.2](#012) | 2026-12-16 | 1–3 | 2 | Grouped statuses require schema 3 |
| [0.1.1](#011) | 2026-12-16 | 1–2 | 2 | Recursive catalog roots require schema 2 |
| [0.1.0](#010) | 2026-12-16 | 1 | 1 | Original path-based catalogs |

New PMOs start on **schema 6**. Opening an existing PMO preserves its format. Adding a catalog feature can raise the schema to the minimum shown above. Before changing the format, back up the full PMO and check every client and reader against the target schema. The SQLite schema applies only to the rebuildable cache.

## 0.1.10

- [Catalog cards](docs/running.md#read-documents-and-browse-collections) keep counts and arrows aligned below full names and folder paths, even when labels wrap.
- [Catalogs, documents and previews](docs/running.md#read-documents-and-browse-collections) use the available window width while keeping paragraphs and answer fields readable.

Upgrading from 0.1.9 requires no PMO or SQLite conversion. Save any decisions from temporary previews before restarting the reader.

## 0.1.9

- [Markdown files and numbered records](docs/running.md#file-previews) render Mermaid diagrams offline with expandable source.
- [Markdown previews and questions](docs/previews.md) open HTTP and HTTPS links in a new tab and keep heading links local.
- The [effort breakdown](docs/running.md) aligns task statuses in their own column and keeps each badge beside its task on small screens.
- Recursive catalog lists show both **Entire catalog** and **By folder** with a checkmark on the current scope.
- Switching batch members between List and Kanban keeps the document open and preserves expanded contributions.

Upgrading from 0.1.8 requires no PMO or SQLite conversion. Save any decisions from temporary previews before restarting the reader.

## 0.1.8

- A [stable version tag](docs/releases.md) starts GitHub Actions to test and package Linux and macOS binaries for AMD64 and ARM64. [Verify the checksums](docs/install.md#download-a-release) before installation.
- Open [Options](docs/running.md#browse-a-pmo-locally) to see the running ProjMO version below Theme and Language.
- MCP connection instructions and task guidance now recommend [reporting work in progress](docs/agent-workflow.md#show-work-in-progress) as soon as work starts, using the project’s configured status.
- [Kanban](docs/running.md#choose-how-kanban-groups-cards) defaults to **Workflow** on every board, including individual catalogs. It shows five fixed columns with colored headings and independent status badges. Standalone boards use the available width. Use `serve --kanban-map` to customize placement and colors.
- [Status badges](docs/running.md#read-documents-and-browse-collections) keep their colors across reader views, including per-type overrides. Finished statuses share green. Markdown tables use gray when a label has conflicting colors.
- **By status** keeps exact columns in workflow order across searches, filters and card sorts. Use `serve --kanban-order` to prioritize specific stages.

Upgrading from 0.1.7 requires no PMO or SQLite conversion. Save any decisions from temporary previews before restarting the reader.

## 0.1.7

- Choose English, Simplified Chinese or Traditional Chinese for the [reader and preview controls](docs/running.md#choose-a-reader-language). The header keeps Previews visible and groups theme and language under Options.
- Use **Tracked** in mixed collections. [Kanban](docs/running.md#planning-views) starts with records that have a status, orders numbered cards by descending ID within each prefix and scrolls long columns independently.
- [Markdown tables](docs/running.md#read-documents-and-browse-collections) use more space and support horizontal keyboard scrolling in documents, previews and questions.
- Follow the [getting started guide](docs/getting-started.md) to create a PMO or import existing project files. The [README is also available in Simplified Chinese](README.zh-CN.md).

Upgrading from 0.1.6 requires no PMO or SQLite format change. Save any decisions from temporary previews before restarting the reader.

## 0.1.6

- Added [Markdown questions](docs/previews.md#ask-questions-in-a-preview) to temporary previews. Readers can save partial replies, add free text to a choice and return through **Previews**. Agents retrieve replies with `preview_answers`. Stopping the hosting reader discards the exchange.
- Fixed overlapping Mermaid labels when a preview opens in a background tab.
- Added [theme choices and sticky navigation](docs/running.md#browse-a-pmo-locally). Reservations expand on demand and link to other reserved documents.
- The release source checksum now follows Go's list of embedded browser assets, including the theme script.

Upgrading from 0.1.5 requires no PMO conversion. Restart the MCP client and reader to use questions.

## 0.1.5

- Fixed [number allocation](docs/reconciliation.md#number-allocation) when Markdown fragments or examples resemble record IDs. Imports can preserve historical numbers after owner review. Update every writer before [correcting a numbering jump](docs/agent-workflow.md#correct-a-numbering-jump).
- Added [advisory reservations](docs/agent-workflow.md#coordinate-local-agents) for agents sharing a PMO. Reservations and the numbering fix work across supported schemas.
- Added ranges for estimates and remaining forecasts. [Enable schema 7](docs/reconciliation.md#enable-effort-ranges) explicitly from schema 6. Spent time remains exact.

## 0.1.4

- Added schema 6 with incremental JSON Lines history and automatic recovery of local query data in `.projmo/.live/`. Existing PMOs on schemas 1–5 can [convert their storage](docs/reconciliation.md#convert-project-storage) with owner approval.
- Added upgrade suggestions on MCP connection and in project status. The `build.pmo_schema` field reports the highest supported schema separately from the project's stored format.
- Removed empty legacy index directories during moves, deletions, reclassification and synchronization.

## 0.1.3

- Added [nested batches](docs/catalog.md#delivery-batches), member status, numerical priorities, Kanban and [Planned today](docs/running.md#planning-views).
- Added [engineering effort](docs/effort.md), duration conversion and workload comparisons. Shared tasks count once across a selection.

## 0.1.2

- Added [open and closed status groups](docs/catalog.md#status-categories) and filters across workflows. Flat status lists still support exact matches.
- Added status badges to the reader and category information to MCP results.

## 0.1.1

- Added [recursive catalogs](docs/catalog.md#recursive-roots), fallback consolidation, attachment ownership, metadata for files without front matter and [review of import proposals](docs/first-migration.md#2-establish-the-target-structure).
- Added [temporary previews](docs/previews.md) and [direct file views](docs/running.md#file-previews). Numbered catalogs sort by ID and backlinks group references by source document.
- Changed the local cache to SQLite schema 2. ProjMO creates a separate cache file and rebuilds it from project data.

## 0.1.0

- Introduced local installation, the CLI, the stdio MCP server and the browser for Markdown records.
- Added path-based catalogs, numbered records, guided import, change reports, history and reconciliation. Unversioned catalogs use schema 1. This release applies import catalog proposals immediately, so obtain approval before submitting them.
