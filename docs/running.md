# Running ProjMO

For an installed copy, use `"$HOME/.local/bin/projmo"` in place of `bin/projmo` in the examples below. See [Linux installation](install.md) or [building on macOS](install.md#build-on-macos) for details. To build for your machine with Go 1.25, run from the source directory.

```sh
CGO_ENABLED=0 go build -buildvcs=false -o bin/projmo ./cmd/projmo
```

To inspect a folder, replace `./pmo` with the path to your project records.

```sh
bin/projmo status --root ./pmo
bin/projmo check --root ./pmo
```

Project commands accept `--root` and default to `./pmo`. Choose an existing folder except when initializing a new one. Inspection commands output JSON. A nonzero exit indicates an execution error. Review the findings and warnings even after a successful check.

| Command after `bin/projmo` | Purpose |
| --- | --- |
| `version`, `versions`, `install`, `use VERSION` | Inspect or manage [local releases](install.md) without opening a PMO |
| `status` | Inspect management state, counts and scan warnings |
| `check` | Verify sources, links and indexes without changing project files |
| `sync` | Refresh SQLite and [repair legacy indexes](reconciliation.md) |
| `upgrade` | [Convert a backed-up PMO to incremental history](reconciliation.md#convert-project-storage) |
| `upgrade --effort-ranges` | [Enable ranges for estimates and forecasts](reconciliation.md#enable-effort-ranges) |
| `init` | Initialize an empty or new PMO with an inbox |
| `catalog list`, `catalog show`, `catalog add`, `catalog update` | Inspect or change [types and fallback containers](catalog.md) |
| `catalog rename`, `catalog delete`, `catalog migrate`, `catalog consolidate` | [Preview and apply catalog changes](catalog.md#change-a-managed-catalog) |
| `mcp` | Run the [stdio server](connect.md) for a client |
| `serve` | Start the local reader. Stop it with Ctrl+C. |

## Browse a PMO locally

From the project directory, start a separate process pointing at the same folder as the MCP client.

```sh
bin/projmo serve --root ./pmo
```

Open the [catalog](http://127.0.0.1:8787/) and select a record type or fallback container to see its files. The catalog shows configured destinations even when empty. [All files](http://127.0.0.1:8787/all) includes material awaiting classification. Search across the PMO from the catalog or narrow a list by phrase, ID or status.

The header stays visible as you scroll. Use the ProjMO logo to return to the catalog or **Previews** to open the preview list. On larger screens, column headings stay above long document lists. On short screens, the **Save answers** bar moves to the end of the questions to leave more space for reading.

Open **Options** (the gear in the header) to see the current theme and language. The last row shows the version of ProjMO serving the page, including any development suffix. Compare it with the `version` field from the serving executable’s `version` command.

Select Theme or Language to open its choices. A checkmark shows the current choice. Select an item to apply it and return to Options. Use the back arrow or Escape to return without changing the setting. Escape from Options closes the menu.

Choose **Options → Theme** to select **System**, **Light** or **Dark**. System is the default and follows changes to the device setting while you read. Light and Dark keep the selected appearance. To try it, choose Dark, open a document and reload. Switch back to System to follow the device again.

### Choose a reader language

Open **Options → Language** to choose **Browser default**, **English**, **简体中文** or **繁體中文**. Browser default uses the first supported language in your browser preferences. Explicit Chinese script preferences take precedence over the region. For example, zh-SG selects Simplified Chinese and zh-HK selects Traditional Chinese. Unsupported languages and missing translations fall back to English.

Switching changes the reader controls, including previews and questions, without reloading the page. Dates and times use your browser time zone. Project labels, status values, Markdown, prompts, choices and replies keep their original wording. Two browser profiles can read the same PMO in different languages. The terminal and MCP interface stay in English.

Theme and language choices need JavaScript. Your browser remembers these preferences for the reader address, including its port, and shares them across tabs at that address. A different port has its own settings. If browser storage is blocked, choices apply only to the current page. Preferences stay out of the PMO. Images, static diagrams and archived HTML retain their original colors.

### Read documents and browse collections

Widen the window to fit more catalog cards in a row and give lists, documents and previews more room. Tables, diagrams, code blocks and embedded Kanban boards can use the available width. Paragraphs and answer fields keep a comfortable line length. You can resize the window while drafting a reply.

Markdown table columns adjust to the content. Long links and code can wrap. If a wide table still needs more room, scroll inside it or focus it with Tab and use the arrow keys.

Expand **Reservations** in the catalog to see each purpose and open any target by ID or path. The count is the number of reservations, even if one reservation covers several documents. The catalog shows **Reservations (0)** when none are active. On a reserved document, expand **Reservations** to see the reason, holder and expiry. **Also reserved** links to any other documents covered by the same reservation.

The countdown uses your browser clock. Reload to see new reservations, renewals or releases. A storage warning means activity could not be checked. Use [MCP](agent-workflow.md#coordinate-local-agents) to coordinate changes.

Choose **Previews** to see [temporary explanations and visuals](previews.md) at `/previews`. The same list shows a **Questions** badge and saved count for interactive previews. Open one to review or edit saved answers.

Select **Catalog** in the breadcrumb to choose another list. The **Status** badge shows the record status from front matter or reported metadata. A dash means no status is set. Open the document to see its index state in the sidebar.

A record keeps the same badge color across List, both Kanban views, document metadata, batch members, parent links and effort contributions. The sidebar shows the category separately when mapped.

| Badge color | Example statuses |
| --- | --- |
| Slate | draft, proposed |
| Blue | open, ready, planned |
| Purple | active, in progress |
| Orange | review, testing |
| Yellow | paused, deferred |
| Red | blocked, failed |
| Green | done, completed, closed, resolved |
| Gray | cancelled, rejected, unfamiliar labels |

With JavaScript enabled, the reader also colors labels in Markdown tables headed **Status**. It preserves the text and ignores capitalization when matching labels. A cell has no record type, so it stays gray if different types use different colors for that label. Empty cells, dashes, code samples and images stay as written.

Each catalog card shows its full name and folder path above the file total and arrow. [Grouped types](catalog.md#status-categories) also show the open count. On narrow cards the counts can stack. Select anywhere on a card to open it.

Use **Open** and **Closed** to filter by the project's status categories. Counts apply to matching files in the current folder and its descendants before pagination. Text and exact status filters narrow the counts. **All** includes files without a status. Switching categories keeps the other filters and returns to the first page. **Clear filters** resets the category, exact status and search term.

When a collection mixes files with and without a status, **Tracked** keeps every nonempty status, including unmapped values. List starts on **All** and Kanban starts on **Tracked**, including in **All files**. An explicit choice follows you across view changes and refreshes. For example, open `/all/category/all/view/kanban` to include files without a status. **Tracked** disappears when the matching files all have a status or all lack one.

A batch catalog shows **Target version** and **Target date** alongside **Document** and **Status**. Each target column appears when at least one batch in that catalog has a value. The columns stay in place when filtering or paging. Phones show labels beside the available targets. A target date is a calendar day and stays the same in every time zone. The actual completion date is separate.

The reader shows **Batch members** above change history for a [batch](catalog.md#delivery-batches). Follow links to individual tasks or sub-batches. Each badge shows the latest accepted status, including when a task has reopened since delivery. Changed and missing files are flagged. Open and closed counts cover distinct task IDs across the plan and exclude the batch records themselves. **Member of** in the sidebar links back to direct parents.

In **Batch members**, choose **List** or **Kanban** to switch in place. Expanded contributions stay open. The address and **Permalink** follow the selected view, so you can bookmark it or use Back and Forward. With JavaScript disabled, the same links open the selected view on a new page.

Numbered catalogs show the highest ID first. For example, RSK-100 comes before RSK-99 even with a two-digit numbering rule. The number indicates sequence only. To change the order, choose **ID descending**, **ID ascending** or **Path ascending** and select **Apply**. You can set a status at the same time. The list address preserves the selection across pages, Refresh and the document breadcrumb. In either ID order, records with missing or invalid IDs come last and ties use ascending relative path.

In List, unnumbered catalogs, containers and **All files** default to ascending relative path. Text searches put titles that equal or start with the search phrase first. Within each group, results sort by relevance, then by path. **Clear filters** restores the selected list order.

In List, recursive catalogs offer two choices near **Refresh**. **Entire catalog** lists matching documents at every level. **By folder** shows one level at a time, with folder counts for matching descendants. A checkmark identifies the current choice. Use the breadcrumb to return to a parent folder. Choosing Entire catalog from a subfolder returns to the root with your filters and sort order. Numbered types default to **Entire catalog**. Unnumbered types and fallbacks with nested content default to **By folder**.

Choose **Refresh** on the catalog or a list to rescan the PMO from disk, including files whose size and timestamp stayed the same. The browser keeps the applied filters and page. This can take longer on large folders. Refresh leaves unreported changes pending.

| View | Example path |
| --- | --- |
| Record type | `/catalog/work_order` |
| Outstanding items across types | `/all/category/open` |
| Deferred risks classified as open | `/catalog/risk/category/open/status/deferred` |
| Exact status `open` by ascending ID | `/catalog/work_order/status/open/sort/id-asc` |
| Nested folder | `/containers/evidence/folders/team-a/run-1` |
| All files in a fallback | `/containers/evidence/view/flat` |
| Fallback container | `/containers/inbox` |
| Filtered list | `/catalog/work_order/status/open/search/migration` |
| Second page of all files | `/all/page/2` |
| Accepted record | `/docs/WO-001` |
| Unnumbered file | `/files/notes/meeting.md` |
| Embedded image | `/images/evidence/chart.png` |

Type and container paths use the keys in the project's catalog. A record ID gives `WO-001` a stable address across file moves and renames. Retired catalog keys and vacated IDs redirect after a migration. When an ID is reassigned, its URL opens the current owner. Update bookmarks to the previous owner's new ID. The breadcrumb returns to the originating filtered list when the same-origin referrer is available. Direct visits return to the record's catalog or its containing folder for recursive unnumbered material. Older query-based links and search form submissions redirect to the corresponding path.

**Priority · 1 first** is available on task and batch catalogs and **All files** when the project has either type. For example, `/all/sort/priority` ranks a cross-catalog list. It also works within each Kanban column and with Planned today. Ties retain the underlying path or text relevance order. Unranked records come last. A batch document preserves its own member sequence.

## Planning views

Choose **Planned today** on the catalog home page to open today's work in **List**. Choose **Kanban** to group the same results by workflow stage. In either view, select **Planned today** to toggle the date filter. You can do this across the project, in a catalog or folder, or inside a batch. The reader creates no board documents.

| Scope | Example |
| --- | --- |
| All files by workflow stage | `/all/view/kanban` |
| All files by exact status | `/all/view/status` |
| Today's tasks and batches in List | `/all/planned/today` |
| Today's tasks and batches in Kanban | `/all/planned/today/view/kanban` |
| Open [risks](catalog.md) scheduled for today | `/catalog/risk/category/open/planned/today` |
| Today's members of a [delivery batch](catalog.md#delivery-batches) | `/docs/WAV-02/planned/today` or `/docs/WAV-02/planned/today/view/kanban` |

**List** keeps the usual document rows, badges, folder navigation, batch target columns and 25-row pages. Status counts reflect the whole filtered selection. Switching views preserves the date, search, sort and status filters. Use **Refresh** to rescan the files. Older bookmarks ending in `/view/today` redirect to the filtered List.

Kanban defaults to descending numeric IDs within each column, including **All files**, **Planned today** and batch boards. Each prefix has its own sequence. For example, ACT-12 comes before ACT-9, then RSK-100 follows the ACT group. Ties and unnumbered cards use ascending path order, with unnumbered cards last. Text search retains relevance ordering. The batch List preserves the order in the batch record.

### Choose how Kanban groups cards

**Workflow** is the default on every Kanban board, including individual catalogs, folders, **All files** and batch members. Five colored headings stay in place even when a stage has no cards. The badge on each card keeps its original status and has its own color. For example, a blocked task has a red badge under the purple **In Progress** heading.

| Column | Typical statuses |
| --- | --- |
| Backlog | draft, proposed, new |
| Ready | open, planned, pending |
| In Progress | active, implementing, blocked |
| Verification | review, testing, QA |
| Done | closed, done, completed |

ProjMO uses the project's [status categories](catalog.md#status-categories) to distinguish open work from closed work. Closed records go to **Done** except for cancelled, rejected or abandoned work. **Deferred**, **Cancelled** and **Unmapped** appear after Done when needed. Unclassified labels and unfamiliar open stages appear in **Unmapped** until you map them. Choose **All** in a mixed collection to include **No status** at the far right.

To choose a bucket and badge color together, start the reader with one `--kanban-map` per status. From the source directory, for a project in `./pmo` with a type named `risk` and a configured status named `triage`, run the following command.

```sh
bin/projmo serve --root ./pmo --kanban-map risk:triage=verification,red
```

Open **All files → Kanban**. Matching risks appear in Verification with a red **triage** badge. Other types can use the same label differently. Use an exact type key and label, a bucket of `backlog`, `ready`, `progress`, `verification`, `done`, `deferred`, `cancelled` or `unmapped`, and a color of `slate`, `blue`, `purple`, `orange`, `green`, `yellow`, `red`, `gray`, `teal` or `indigo`. The bucket controls placement in Workflow. The badge color follows the record throughout the reader. Open the risk to check its red badge in the sidebar. Filters and completion counts still use the original category. Restart without the flag to clear it.

**By status** shows one column per exact label. In this mode, single-type catalogs follow the status order in their definition. Switch grouping on any board and bookmark the resulting address to reopen it with the same grouping and filters.

On **All files** and batch boards, ProjMO combines the [status sequences](catalog.md#status-categories) across the project before applying filters. For example, if one type uses `draft → review` and another uses `review → deferred`, the board shows **draft → review → deferred**. Hiding review leaves draft before deferred. Sorting the cards leaves the columns in place.

Open stages come first, followed by flat status lists, unmapped labels and closed stages. When one label is both open and closed across types, its column stays with open work. ProjMO aligns parallel sequences by step. At the same step, batch stages come first for open work and last for closed work. Remaining ties follow label order. Conflicting sequences use a stable order across filters.

To choose a different order for mixed boards, pass `--kanban-order` when starting the reader. The preference applies when you select **By status**. For example, from the source directory with a project that defines both `review` and `triage` as open statuses, run the following command.

```sh
bin/projmo serve --root ./pmo --kanban-order triage,review
```

Open **All files → Kanban → By status**. When both stages have cards, triage and review appear first in that order. Listed labels take priority within their own group. Other labels keep their relative order. Use exact, distinct labels from the project. The preference applies to everyone using this reader until it stops. Omit the flag to return to automatic ordering. The command leaves project files unchanged.

In a catalog, folder or **All files**, Kanban fits below the search and filter controls. If the controls leave too little room for cards, scroll the page to bring the board into view. Scroll a long column independently. Its heading and total stay above the cards. Scroll sideways to see more columns. With focus on a column or card, use Left and Right to move between columns and Up and Down to move between cards. Home and End reach the first and last cards.

**Planned today** uses each task or batch’s [planned date](agent-workflow.md#schedule-a-task) and the browser's local calendar. The displayed day changes at local midnight. With JavaScript disabled, the reader labels and uses the server date. Completed tasks stay visible on their planned day unless filtered out. Scheduling a batch adds that batch to the day. Members need their own planned dates. Batch target dates and completion dates never schedule work.

Kanban includes matching files in descendant folders across all list pages. Inside a batch, List shows the accepted membership hierarchy and Kanban shows distinct tasks across nested batches. With Planned today active, both show each scheduled member once, including explicitly scheduled sub-batches. The main catalog reflects observed files.

## Engineering effort

[Range estimates](effort.md#estimate-a-range) appear in lists, Kanban and record totals. For mixed demand with unequal bounds, the solid bar reaches the lower estimate, stripes extend to the upper estimate and the line marks available hours. The comparison updates in the tab as you change the limit.

[Enable task tracking](effort.md) to see estimated, spent and remaining hours in List and Kanban. Open a task or batch for the full accepted totals, including linked work and nested batches. Standalone tasks show their totals without a separate breakdown.

For batches with tracked tasks and tasks with [`implemented_by` links](effort.md#record-supplied-values), expand **Show contributions** to compare each task’s **Status**, **Estimated**, **Spent** and **Remaining** hours side by side. **Own effort** identifies hours recorded directly on the task you opened. Linked implementation work appears in separate rows. Each task appears once, even if several sub-batches include it. On narrow screens the status sits beside the task, with the three effort values below. The breakdown and totals cover the complete record even when the member list is filtered to today. Each unknown count identifies missing inputs. A dash means no known value. Budget balance and forecast total use different inputs.

When no task has reported hours, the reader shows **No effort recorded**. Closed tasks still contribute any recorded hours to the totals. If all tasks are closed, the reader omits **Planning demand**.

For outstanding work, **Planning demand** separates known hours from [approximations](effort.md#mixed-planning-demand). If all outstanding tasks lack a usable estimate or forecast, the reader shows a warning and hides the comparison. An explicit zero-hour forecast counts as known. Each contribution explains how the task affects demand and flags missing forecasts. The available hours field starts at one engineering day, using the project's [`hours_per_day` setting](effort.md#enable-a-task-type). With an 8h day and 7h of demand, the reader immediately shows **1h left**. Enter a different value such as `7.5` to try another limit, or clear the field to hide the result. Reloading restores the project default. This comparison requires JavaScript and reserves no capacity. The totals and breakdown work without it.

## File previews

The reader renders Markdown as HTML, including headings, tables, task lists, fenced code, block quotes and relative links. Indexed PNG, JPEG, WebP and GIF images can appear inline. Remote images and embedded raw HTML are disabled.

To display a diagram in a Markdown file or numbered record, use a fenced `mermaid` block.

```mermaid
flowchart LR
  Draft --> Review --> Publish
```

With JavaScript enabled, the reader renders a static image offline. Expand **Diagram source** to read the original code. A background tab waits until you open it to lay out the diagram. If JavaScript is off or the diagram cannot render, the source stays visible. As in [temporary previews](previews.md), omit configuration directives, links and actions from diagrams.

| File | Behavior |
| --- | --- |
| PNG, JPEG, GIF, WebP | Fit the image to the document pane. Image requests verify the file signature. |
| TXT, JSON, JSONL, YAML, YML, LOG, CSV, XML, TOML and extensionless text | Search and view literal UTF-8 source up to 2 MiB, without NUL bytes. Invalid JSON or YAML remains readable. |
| HTML and HTM | Same source limits. **Open rendered HTML** opens an isolated reading copy in a new tab. Only basic formatting survives. Scripts, styles, forms, navigation and linked resources are disabled. |
| PDF, other formats and text outside those limits | Inspect metadata or download the original. |

**Download original** returns the unchanged file as an attachment. Opening a downloaded file outside ProjMO can run active content. Inspect untrusted files safely.

**Change history** appears beneath the document frame, newest first. ProjMO displays timestamps in the browser's local time zone, with UTC as a fallback when JavaScript is disabled. Dates written in Markdown remain as authored. The sidebar contains record metadata, the heading outline and backlinks. Refresh to see edits made by the agent. The browser can run independently of Codex.

**Backlinks** counts distinct source documents. Each path appears once. A label such as **2 references** shows how often that document points here. Use MCP [`related`](mcp.md#related) to see individual link locations.

The server listens only on IPv4 loopback, has no login and keeps PMO documents read-only. Anyone with access to that machine's loopback port can read the indexed documents. They can also find [preview questions](previews.md#ask-questions-in-a-preview) and edit the shared replies. Keep it local. Use `--port 8788` for a second PMO or `--port 0` to select a free port. The server prints its address at startup. Press Ctrl+C to stop it.

## Connect an agent

Follow [MCP setup](connect.md). The browser and MCP process can use the same folder concurrently. Start and stop the web server from the terminal.

## New project

[Start a new PMO](getting-started.md#start-a-new-pmo) to create a folder, choose a catalog and file your first record.

## Import an existing folder

[Import existing project files](getting-started.md#import-existing-project-files) to preview a copy, review proposed changes and verify the result.

## Storage and recovery

Keep the PMO together with its hidden `.projmo/` directory. See [index recovery and current limits](reconciliation.md).

## Current limits

Use a single shared root to coordinate numbering. Keep a separate backup for historical document text. Review [recovery limits](reconciliation.md#current-limits) before migration.
