# BAsana documentation

BAsana is Captain's in-house replacement for Asana: Projects, Tasks, Board / List / Gantt, @-comments, Automations, Google Drive / Gmail / Calendar links, signed in and notified through Captain's Tools. These documents are the build specification for v0.1.0. `../CONTEXT.md` is the glossary (use its words exactly); `adr/` holds the decisions and why.

## Read in this order

| # | Document | What it settles |
|---|---|---|
| 01 | [Product spec](01-product-spec.md) | Purpose, scope, requirement IDs, Asana vs BAsana |
| 02 | [Architecture](02-architecture.md) | Stack, repo and Go file map, start-up, container |
| 03 | [Data model](03-data-model.md) | SQLite schema, entities, invariants, limits, seeds |
| 04 | [Sync protocol](04-sync-protocol.md) | Bootstrap, stream, deltas, commands, conflicts |
| 05 | [API reference](05-api-reference.md) | Endpoints and every command |
| 06 | [Permissions](06-permissions.md) | Who can do what |
| 07 | [UI and UX](07-ui-ux.md) | Tokens, components, motion, palette, shortcuts |
| 08 | [Views and layouts](08-layouts.md) | Board, List, Gantt, My Tasks, Dashboard, Admin |
| 09 | [Automations](09-automations.md) | Engine, registry, catalogue, safety |
| 10 | [Google integration](10-google-integration.md) | Setup, OAuth, polling, Picker, Gmail, Calendar |
| 11 | [Captain's Tools integration](11-captains-tools-integration.md) | SSO, notifications, read sync |
| 12 | [PWA and performance](12-pwa-and-performance.md) | Budgets, caching, service worker |
| 13 | [Security](13-security.md) | Threats and controls |
| 14 | [Operations](14-operations.md) | Env vars, Docker, backups, release |
| 15 | [Testing](15-testing.md) | Required tests, guards, manual checklist |
| 16 | [Build plan](16-build-plan.md) | Work packages WP0 to WP11 with prompts |
| 17 | [Assumptions and open items](17-assumptions-and-open-items.md) | What was assumed; deviation log |

`standards/` is an unmodified copy of Inter-app standards set 1.2. Where it disagrees with these docs, it wins.

## ADRs

0001 Go stdlib, SQLite, vanilla JS, scratch image · 0002 Project access layered on Captain's Tools access · 0003 Browser holds the working set · 0004 One Task, many Placements · 0005 Status replaces the checkbox · 0006 Per-User Google OAuth, read-only · 0007 Poll Google first, webhook-ready · 0008 Automations run on the server · 0009 One tab except Google and Captain's Tools links
