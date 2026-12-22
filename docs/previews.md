# Share a temporary preview

Use a preview to discuss a diagram, mockup or explanation without filing it in the PMO. A preview can change while someone is reading it. It expires 24 hours after the last successful write by default.

## Start the reader

Point the [MCP client](connect.md) and the [local browser](running.md) at the same project. Start with an existing project folder, even an empty one. In a separate terminal run the following from the repository root.

```sh
bin/projmo serve --root ./pmo --port 0
```

Open the printed loopback address and choose **Previews** in the header. Port 0 selects a free port. Use the same user, project root and writable local storage for both processes. If the agent publishes before the reader starts, open **Previews** once it is running, or ask the agent to list previews again for the full link.

## Try a discussion

1. Ask the agent, “Use `preview_create` to explain how a number is reserved. Draw a Mermaid flowchart and give me the link. Keep this temporary.” Open the link. Check the Temporary label, revision 1 and the expiry in your local time.
2. Ask, “Update that preview with a retry branch and a table showing what happens with a repeated request ID.” The agent sends the same ID, current revision and complete replacement content using `preview_update`. The tab checks for changes every two seconds. The URL stays the same and the revision advances. Enable JavaScript for automatic updates, diagrams, code highlighting and local time.
3. Ask the agent to call `preview_list` to confirm the new revision and expiry. Ask it to call `preview_remove` with the ID when the discussion ends. The tab explains that the preview expired or was removed.

See [the tool examples](mcp.md#preview_create) for exact inputs and limits. Ordinary Markdown tables, fenced code with a language name, supplied raster images and Mermaid diagrams work offline. Use a fenced `mermaid` block without configuration directives, links or actions. Diagrams render as static images in the reader. Expand **Diagram source** to see the original. If rendering fails, the source stays visible. Raw HTML, scripts and external images are disabled.

A preview opened in a background tab waits until the tab is visible to lay out Mermaid diagrams. Switching to the tab renders them automatically and keeps any unsaved feedback in place. If the browser cannot measure the labels, the reader leaves the diagram source visible.

In previews and question prompts, select an absolute HTTP or HTTPS link to open it in a new tab. Your draft answers stay in the preview. A link such as `[Details](#details)` jumps to a heading in the same preview. Relative file paths and unsupported links appear as text. The reader makes no external requests when displaying or updating the preview.

## Ask questions in a preview

Start the [reader](#start-the-reader) before creating questions. Enable JavaScript. Keep the reader running. Closing a tab or reconnecting MCP preserves saved replies, but stopping the reader loses the whole preview, including images and replies.

Use [Options → Language](running.md#choose-a-reader-language) to change the controls while answering. Your selection and unsaved text stay in the form. Changing languages leaves the questions and saved replies unchanged.

Ask the agent to call `preview_create` with the following arguments.

```json
{
  "title": "Release note",
  "questions": [
    {
      "id": "audience",
      "prompt": "**Who will read this?**\n\n| Audience | Needs |\n| --- | --- |\n| Operators | Rollback steps |\n| Developers | API changes |",
      "options": [
        {"id": "ops", "label": "Operators"},
        {"id": "dev", "label": "Developers"}
      ]
    },
    {
      "id": "focus",
      "prompt": "**What should we highlight?**\n\n~~~mermaid\nflowchart LR\n  Deploy --> Verify\n  Verify -->|Failure| Rollback\n~~~"
    }
  ]
}
```

1. Choose **Previews** in the reader and open **Release note**. Look for the **Questions** badge and **0 of 2 saved**. The agent's full link opens the same form. The first prompt includes a table and the second a diagram. A shared introduction in `markdown` is optional. Each prompt supports the same Markdown, code highlighting, Mermaid and supplied images as an ordinary preview.
2. Choose **Operators**, add “Include developers on call” and select **Save answers**. Verify **1 of 2 saved**. You can also give text alone. **Clear selection** leaves the text in place. Only saved answers are visible to the agent. Unsaved edits are lost on tab close.
3. Tell the agent to check the preview. It calls [preview_answers](mcp.md#preview_answers) with the returned ID. Expect `partial` with both `option_id` and `text` for `audience` and `focus` still unanswered. Saving sends no automatic notification or approval.
4. Return to **Previews**. Check **1 of 2 saved**, reopen **Release note** and confirm your choice and comment are still there. Answer the second question and save again. Ask the agent to verify `complete`. To withdraw an answer, clear both fields and save. If another tab saved first, review the latest version in a separate tab and copy across edits you still want.
5. Ask the agent to remove the preview when finished. To retain a decision, have the agent update the appropriate document through the [normal workflow](agent-workflow.md) before expiry. ProjMO stores no questionnaire or reply history.

The list shows active previews for the same project, newest content update first. Reload an open list to see changes. If multiple readers share the project, the link opens the reader holding the answers.

Anyone with access to the local reader can find these previews and read or edit the same answers. Other MCP clients with access to the same project storage can retrieve replies. Browser history and agent transcripts may retain shared material. Avoid sensitive information.

## Keep an explanation by request

If you want a permanent copy, ask the agent to save it before it expires. For example, “Keep this as a design note including the chart. Verify it before removing the preview.”

The agent should retain the approved Markdown and image bytes. The list tool returns metadata only. Use [the filing workflow](agent-workflow.md) to choose a type with `guide`, reserve an ID if needed, write the note and attachments inside the PMO and repair relative references. Report the connected changes with the reason. Verify the accepted note, attachments and history independently of the cache. If the report fails, preserve the preview and reconcile the edited files before retrying. The original expiry still applies.

## Storage and privacy

- For ordinary previews, the local reader has no login. Anyone with access to its loopback port can list and read active previews. Avoid secrets. Previews may also appear in agent transcripts.
- Projects with [local query storage](reconciliation.md#rebuild-local-data) store ordinary previews under `.projmo/.live/previews/`. Removing local storage discards previews. Restart both processes after adoption, conversion or clearing the directory. Save important discussions as project records first.
- For unmanaged folders and projects with [legacy indexes](reconciliation.md#legacy-index-repair), previews live in `projmo/<project-hash>/previews` under the user cache. On Linux the cache is `$XDG_CACHE_HOME` or `~/.cache`. On macOS it is `~/Library/Caches`. The key uses the canonical PMO path. Moving the root or changing the cache directory changes which previews are visible.
- On macOS, long paths can exceed the Unix socket limit for interactive previews. If the reader is running but questions are unavailable, check the [shared storage and permissions](connect.md#prepare-the-paths). For a managed PMO with local query storage, a short project path leaves more room for the socket name.
- For ordinary previews the cache holds the latest revision and its attachments. It survives normal restarts but can be cleared by the operating system. Reading never extends the lifetime. Expired content is denied on access. The reader and MCP service sweep this project's expired files at startup and every minute while running. If both stop, cleanup resumes at next startup.
- Publication does not change the catalog, search index, history, numbering, inventory or imports. Cache removal cannot remove material already saved in the PMO.
