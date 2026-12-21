package cli

const usage = `projmo <command> [--root ./pmo]
  version              show build and supported schema versions
  install              install this release in ~/.local and activate it
  versions             list installed releases
  use VERSION          activate an installed release for future launches
  init                 create a managed PMO with an inbox
  mcp                  run the MCP server over stdio
  serve [--port 8787]  browse documents and previews at http://127.0.0.1:8787/
      [--kanban-order LABEL,LABEL,...]  prefer this status order on mixed boards
      [--kanban-map TYPE:STATUS=BUCKET,COLOR]  set a Kanban bucket and reader badge color
  status               show inventory counts
  check                verify file contents, links and index entries
  sync                 refresh SQLite and repair legacy JSON entries
  upgrade              convert a backed-up PMO to schema 6
  upgrade --effort-ranges   opt in to schema 7 from schema 6
  catalog list
  catalog effort --hours-per-day 8 --rounding-minutes 1 --rounding up
  catalog show <type|fallback> KEY
  catalog consolidate fallback KEY --sources KEY,KEY [--root-dir DIR]
      [--apply PLAN_ID --request-id ID --reason TEXT]
  catalog <rename|delete|migrate> <type|fallback> KEY [--target KEY]
      [--map OLD=NEW,...] [--documents FILE.json]
      [--apply PLAN_ID --request-id ID --reason TEXT]
  catalog <add|update> <type|fallback> KEY (--root-dir DIR [--template NAME] [--recursive=false] | --path 'folder/{slug}.md')
      [--label NAME] [--prefix PREFIX --digits 3] [--batch | --task] [--default]
      [--required type,status] [--statuses open,closed | --open-statuses draft,active --closed-statuses done]`
