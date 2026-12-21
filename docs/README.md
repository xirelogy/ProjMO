# ProjMO user guide

Use this guide to connect an agent, manage a folder of records and browse your work. See the [changelog](../CHANGELOG.md) for release history and schema compatibility.

**[Getting started](getting-started.md)** walks through a first project with prompts you can copy, example folders and checks you can do in the reader.

Examples using `bin/projmo` assume a shell in the source directory. From another folder, use the absolute path to your build or the installed launcher and substitute your PMO root.

| I want to… | Start here |
| --- | --- |
| Start with an empty folder and file my first record | [Start a new PMO](getting-started.md#start-a-new-pmo) |
| Keep existing documents, numbers and attachments | [Import existing project files](getting-started.md#import-existing-project-files) |
| Download and verify a binary archive | [Linux and macOS downloads](install.md#download-a-release) |
| Publish a stable release as a maintainer | [Tag, verify and recover a release](releases.md) |
| Install, pin or switch a local release on Linux | [Local installation](install.md) |
| Build for Apple silicon or Intel | [Build on macOS](install.md#build-on-macos) · [Cross-compile for macOS](install.md#cross-compile-for-macos) |
| Build ProjMO, inspect a folder or browse documents | [CLI and local browser](running.md) |
| Choose English, 简体中文 or 繁體中文 | [Reader language](running.md#choose-a-reader-language) |
| Connect one project to an agent | [Claude Code](connect.md#claude-code-in-one-project) · [Codex](connect.md#codex-in-one-project) · [Other MCP clients](connect.md#other-stdio-clients) |
| Check the connection or fix a setup problem | [MCP verification and troubleshooting](connect.md#verify-the-connection) |
| Handle external files, retired numbers or an interrupted import | [Guided import](first-migration.md) |
| Choose types, numbering rules and fallback containers | [Project catalog](catalog.md) |
| Create, edit or move records and explain changes | [Agent workflow](agent-workflow.md) |
| Coordinate agents in one PMO | [Advisory reservations](agent-workflow.md#coordinate-local-agents) |
| Look up a tool's arguments, effects and results | [MCP tool reference](mcp.md) |
| Share a temporary diagram or explanation | [Temporary previews](previews.md) |
| Collect temporary answers to Markdown questions | [Preview questions](previews.md#ask-questions-in-a-preview) |
| Browse subfolders, view HTML safely or download a file | [File previews](running.md#file-previews) |
| Find open work across workflows | [Status categories](catalog.md#status-categories) |
| Filter List or Kanban to today's work | [Planning views](running.md#planning-views) |
| Group tasks into batches and sub-batches | [Delivery batches](catalog.md#delivery-batches) |
| Rank tasks and batches, record effort and compare mixed demand | [Engineering effort](effort.md) |
| Record estimates with lower and upper bounds | [Effort ranges](effort.md#estimate-a-range) |
| Rename a type, remove an empty entry or combine catalogs | [Catalog migration](catalog.md#change-a-managed-catalog) |
| Combine existing fallbacks without moving their files | [Consolidation](catalog.md#consolidate-snapshot-folders) |
| Repair a mistaken allocation | [Correct a numbering jump](agent-workflow.md#correct-a-numbering-jump) |
| Find unreported changes or rebuild an index | [Reconciliation and recovery](reconciliation.md) |
| Upgrade ProjMO or roll back | [Installation and upgrade checks](install.md#upgrade-projmo) |
| Convert project storage or enable estimate ranges | [Storage conversion](reconciliation.md#convert-project-storage) · [Effort ranges](reconciliation.md#enable-effort-ranges) |
