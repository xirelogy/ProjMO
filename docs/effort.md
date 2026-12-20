# Engineering effort

ProjMO records values supplied by people or their agents. It never estimates effort. Use a temporary comparison to ask what fits in eight engineering hours without assigning tasks or reserving time.

## Enable a task type

Start with the disposable project from [Status categories](catalog.md#status-categories) and its [delivery batches](catalog.md#delivery-batches). Use its existing `root` in the repository shell. Back up real projects including `.projmo/` before changing a catalog. [Check compatibility](install.md#compatibility) for all clients and readers. Enabling a task type or setting effort rules can raise the catalog schema.

Inspect the complete definition before updating it. Preserve existing flags when adding `--task`. For the example project, run the following commands.

```sh
bin/projmo catalog show type risk --root "$root"
bin/projmo catalog update type risk --root "$root" --task \
  --label Risk --root-dir risks/ --template '{slug}.md' --prefix RSK --digits 3 \
  --required type,id,status --open-statuses open,pending,in-progress,deferred \
  --closed-statuses closed,cancelled
bin/projmo catalog effort --root "$root" --hours-per-day 8 --rounding-minutes 1 --rounding up
```

Through MCP, use [catalog](mcp.md#catalog) with `action: "update"` and add `"task":true` to the complete numbered type definition. Enable any implementing type first. Existing records are checked when opting in. Keep unrelated types unchanged. A numbered type can be a task or a batch. Fallbacks and attachments never carry task effort.

The equivalent project-wide settings use a separate `catalog` call. Include all three settings when replacing the rules.

```json
{"action":"effort","effort":{"hours_per_day":8,"rounding_minutes":1,"rounding":"up"}}
```

Defaults are eight hours per day and rounding estimates up to a whole minute. A day must convert to 1–1440 whole minutes. Choose `up` or `nearest` (ties round up) and a 1–1440 minute increment. For example, a project can use 7.5 hours per day and five-minute increments. These settings affect future conversions only. Stored minutes stay unchanged.

## Numeric priority

Use `priority: 1` in task or batch front matter for the highest rank. Use a positive whole number, leave it unquoted and omit it for an unranked record. Equal values are allowed. A batch and each of its tasks have independent priorities. The order of `members` stays as authored.

Call `guide`, edit the record and use `report_changes` as for other metadata. Check existing `priority` values before enabling a task or batch type. Other catalog types keep their own field semantics. To list ranked work first across catalogs, call `search` with `{"sort":"priority"}`. For example, ranks 1, 2 and 10 appear in that order, followed by unranked records. The reader labels them **P1**, **P2** and **P10**.

## Record supplied values

Use [guide](mcp.md#guide) for the task path. Inspect `effort_rules`. For human input such as `1h 30m` use [convert_effort](mcp.md#convert_effort) and write its returned minutes. The converter rounds an estimate once after combining units. Reported time and temporary limits must convert exactly to whole minutes. Direct integer front matter is already in canonical minutes.

For the fictional supplier risk, add these fields inside its existing front matter. Preserve the rest of the document.

```yaml
priority: 2
effort: 300
spent_effort: 240
remaining_effort: 120
```

- `effort` records the original estimate. `spent_effort` is the cumulative reported time. Replace it with the new total on each update.
- `remaining_effort` is an explicit forecast. Here the budget balance is 1h (5h estimated less 4h spent), while the forecast total is 6h (4h spent plus 2h remaining).
- Omit unknown amounts. Zero means an explicitly reported zero. Status changes never supply missing effort. Cancelled tasks retain reported time.
- If a separate task implements this risk, replace `implemented_by: []` with the implementing IDs, for example `implemented_by: [FIX-01]` after accepting that task. Give each record only its own contribution. Keep investigation time on the risk and implementation time on the fix. Ordinary links have no effect on totals.

Use [report_changes](mcp.md#report_changes) with the current base version and a reason. Report new interdependent records together. Duplicate targets, missing task IDs, cycles and invalid amounts fail validation. Correct the source and verify the receipt before comparing.

## Estimate a range

Call `guide` and check `effort_ranges`. If it is false, [enable ranges](reconciliation.md#enable-effort-ranges) before storing a pair of values. A single number still works. For a supplied estimate of 4–8h, 6h spent and a revised forecast of 2–4h, the agent writes the following front matter fields and reports the change.

```yaml
effort: [240, 480]
spent_effort: 360
remaining_effort: [120, 240]
```

Both endpoints must be nonnegative whole minutes, lower first. Equal bounds count as one value. Spent time and comparison limits always take a single value. Here the budget balance runs from 2h over to 2h left. The forecast total is 8–10h.

Mixed demand uses the explicit 2–4h forecast. Without it, subtract 6h from both original bounds and clamp negative remaining work to zero. The result is approximately 0–2h. At 8h spent on an open task, request a revised forecast. Closed tasks stay outside future demand.

Add lower bounds and upper bounds separately across distinct tasks. For example, 4–6h plus 2h gives 6–8h. Against a 7h limit the work may fit, with a balance from 1h over to 1h left. These bounds describe supplied estimates. They carry no probability or implied midpoint.

## Compare a selection

Call [workload](mcp.md#workload) with current IDs. In the delivery example the risk is already inside the nested wave. Including it directly still counts it once.

```json
{"ids":["WAV-02","RSK-001"],"limit":"8h"}
```

With the supplier values above and no additional contributors, the original estimate is 300 minutes. The 480-minute limit leaves 180 minutes. Set `"basis":"remaining_effort"` to compare the explicit forecast instead, leaving 360 minutes. An unknown forecast stays unknown even if time spent is available. Check `provisional` and the itemized contributions before deciding what fits. ProjMO leaves the selection to the planner.

Totals follow accepted membership and `implemented_by` recursively. The same task can appear in multiple plans. Query their IDs together for a combined total because adding separate totals could count shared work twice. The [reader](running.md#engineering-effort) shows engineering hours rounded for display. All arithmetic uses stored minutes.

## Mixed planning demand

To compare work at different stages, call `workload` using `mixed`. This uses accepted data, writes no estimates and leaves the original and remaining effort comparisons available.

```json
{"ids":["WAV-02","RSK-001"],"basis":"mixed","limit":"8h"}
```

The example supplier risk contributes its explicit 120 minutes once. The limit leaves 360 minutes. For every distinct task, apply the first matching rule in this table.

| Inputs | Demand | Source |
| --- | --- | --- |
| Status grouped as closed, including cancellation | Excluded from future demand. Historical figures stay visible. | `closed` |
| Explicit remaining forecast, including zero | Known, using that forecast | `remaining_effort` |
| No estimate or remaining forecast | Unknown | `missing_estimate` |
| Original estimate with zero or unreported time spent | Known, using the original estimate. Missing time leaves progress unconfirmed. | `effort` |
| Reported positive time has reached or exceeded the estimate | Unknown. Request a revised forecast. | `estimate_exhausted` |
| Positive time spent below the estimate | Approximate, using original estimate minus spent time | `effort_minus_spent` |

Only a project's [closed status group](catalog.md#status-categories) excludes a task. Unclassified statuses are included with a warning. Each task uses its own state even inside a closed batch. An approximation never changes `remaining_effort`. An exhausted estimate cannot establish completion.

For example, suppose one task has a 4h estimate and no reported time. Another has a 3h remaining forecast. A third has a 6h estimate, 4h spent and no forecast. Known demand is 7h. Adding the approximate 2h gives 9h. Against 8h that leaves 1h on known demand and runs 1h over including the approximation. These scenarios are provisional. Unknown contributions remain visible outside both totals.
