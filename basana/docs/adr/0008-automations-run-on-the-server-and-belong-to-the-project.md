# Automations run on the server, belong to their Project, and are guarded against loops

Everything else in BAsana prefers the browser, but Automations must act when nobody has a tab open (a due date arrives overnight), must act across Users, and must never be able to run twice because two browsers both noticed the same change. They therefore run in the Go server, in one worker, each run as one database transaction acting as "Automation: <name>". The browser only edits definitions (a generic form built from a registry of Triggers, Conditions and Actions that Go sends as JSON, so new ones need no UI work) and shows run history.

An Automation belongs to a Project, not to its author: once created it keeps running whoever later leaves. Cross-Project actions are checked against the creator's rights when saved and again when run; if the creator has lost the right, the Automation pauses with a reason. Reuse is by copying (Snippets, the Library, import from another Project), never by linking, so an edit never changes something elsewhere unexpectedly.

Loops are prevented by construction: every run belongs to a chain, an Automation cannot run twice in one chain, chains stop at depth 5, an Automation that runs more than 30 times a minute is paused and its creator and the Project Owner notified, and five failures in a row also pause it. Paused Automations show the reason.

## Considered Options

- Running Automations in the browser: cheap, but they would not fire when no one is online and two users would double-fire them.
- Linking Snippets instead of copying: rejected by the owner; an imported copy is fully owned by the importer.
- A visual node-graph editor: more power than needed; When / If / Do in Home-Assistant style is simpler and covers the use case.
- Per-User Automations: rejected; Automations that outlive their author are the point.

## Consequences

The registry in `autoreg.go` is the single source of what Automations can do and is part of the API contract with the UI. Date-based Triggers need the scheduler and a table of "already fired" marks. Every new Action must declare what context it needs so the validator can reject impossible Automations before they run.
