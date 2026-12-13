# 06. Permissions

> One table decides every write. The server enforces it in `access.go`; the browser mirrors it only to hide or disable controls (never as the defence). See ADR-0002 for why access is layered on Captain's Tools.

## 1. Roles

| Role | Who | Notes |
|---|---|---|
| **Viewer** | Captain's Tools access `viewer` | Read-only everywhere on the server. Sees **no** projects by default: only projects they were added to as a Collaborator (and tasks they own). May change only personal preferences (see 3) |
| **Editor** | Captain's Tools access `editor` | Can work on what they can see, per the table below |
| **Owner** | The single Owner of a Project | Editor only |
| **Collaborator** | Added to a Project by its Owner | Editors get full project rights. A Viewer may be added to read the project; they stay read-only |
| **Admin** | `BASANA_ADMINS` env plus in-app additions | Editor; extra rights in 4 |
| **Task Collaborator** | Added to a Task | Helps on one Task or a personal Task |

The access level is taken from the SSO token at sign-in and refreshed at every sign-in. An edit by an Admin of Captain's Tools takes effect at the User's next sign-in (sessions are short, `SSO_SESSION_HOURS`).

## 2. Visibility (what a User can see)

- **Team project**: every **editor** sees it, its Tasks, comments, files, Automations. A Viewer sees it only if added as a Collaborator.
- **Private project**: only the Owner and Collaborators. Admins do **not** see Private Projects. They can only reassign an orphaned one (see 5).
- **Task**: visible if any of its Placements is in a visible Project, or it is personal and the User is its owner or a Task Collaborator, or it is a Subtask of a visible Task.
- Everyone sees the list of Users (names, roles), Statuses, custom fields, Snippets, library Automations and Project templates.

## 3. Permission matrix

`✔` allowed, `✖` denied, `own` own items only. "Team" and "Private" refer to the Project's visibility.

| Action | Viewer | Editor (not a member) | Collaborator | Owner | Admin (not a member) |
|---|---|---|---|---|---|
| See a Team project | only if added | ✔ | ✔ | ✔ | ✔ |
| See a Private project | ✖ | ✖ | ✔ | ✔ | ✖ |
| Create a Project | ✖ | ✔ | ✔ | ✔ | ✔ |
| Edit Project name, description, colour, fields, folder | ✖ | Team ✖ | ✔ | ✔ | Team ✔ |
| Read, add, edit, pin, delete Project Notes and their files | read ✔ (anyone who can see the Project) | read ✔ | ✔ | ✔ | Team ✔ |
| Change visibility, add or remove Collaborators, transfer, archive, delete, save as template | ✖ | ✖ | ✖ | ✔ | Team ✔ |
| Reassign owner of an orphaned Project | ✖ | ✖ | ✖ | n/a | ✔ |
| Create Task in a Project | ✖ | Team ✔ | ✔ | ✔ | Team ✔ |
| Edit, move, status, assign Task in a Project | ✖ | Team ✔ | ✔ | ✔ | Team ✔ |
| Delete a Task in a Project | ✖ | Team: creator or Assignee | ✔ | ✔ | Team ✔ |
| Place a Task into a Project | ✖ | Team ✔ (and can edit the Task) | ✔ | ✔ | Team ✔ |
| Comment on a visible Task | ✖ | ✔ | ✔ | ✔ | ✔ |
| Edit or delete own comment | ✖ | own | own | own | own |
| Delete any comment in a Project | ✖ | ✖ | ✔ | ✔ | ✔ |
| Create, edit, enable Automations in a Project | ✖ | ✖ | ✔ | ✔ | Team ✔ |
| Save Snippets; import Snippets or library Automations | ✖ | ✔ | ✔ | ✔ | ✔ |
| Create personal Task (no Project) | ✖ | ✔ | ✔ | ✔ | ✔ |
| Edit a personal Task | ✖ | own or Task Collaborator | same | same | same |
| Follow or unfollow a Task | own | own | own, and others | own, and others | own |
| Link Drive files, attach Gmail threads | ✖ | ✔ | ✔ | ✔ | ✔ |
| Upload Attachments | ✖ | ✔ (where they may edit the Task) | ✔ | ✔ | ✔ |
| Connect own Google account | ✖ | ✔ | ✔ | ✔ | ✔ |
| Export a Project | ✔ | ✔ | ✔ | ✔ | ✔ (only visible Projects) |
| Star a Project, preferences, dashboard, notification settings, saved filters | ✔ | ✔ | ✔ | ✔ | ✔ |
| My Tasks Sections and slots | own (✔) | ✔ | ✔ | ✔ | ✔ |
| Edit Statuses, custom fields, global settings, Admins | ✖ | ✖ | ✖ | ✖ | ✔ |
| Mark a User inactive | ✖ | ✖ | ✖ | ✖ | ✔ |
| View Storage page, remove Attachments, purge Trash, backups | ✖ | ✖ | ✖ | ✖ | ✔ |

Notes:

1. **Team projects are open to all editors** for working on Tasks. Only structure (name, Sections, fields, Automations, membership) needs membership. This matches "visible to everyone if public".
2. A Viewer's own personal preferences (dashboard layout, starred Projects, saved filters, theme, notification levels, My Tasks arrangement) are allowed because they affect only that Viewer. They never create or change shared data.
3. **Assignees** and Owners must be editors who can see the Task. A Viewer is never an Assignee or Owner; they can be a read-only Collaborator on a Project.
4. A Task in both a Team and a Private Project is editable by anyone who can edit it through **either** Placement. Visibility of the Private Placement is not disclosed to others (04 section 5).
5. An Admin gains nothing over Private data: the Admin permission set adds configuration and storage rights only.

## 4. Admin-only rights

Statuses and custom field library; Admin list; mark Users inactive; notification and automation limits; Trash purge; Storage page (list large or old Attachments, remove them leaving a tombstone); manual backup, download of backups; view all Project **names and owners** in an Admin screen (name, owner, visibility, task count) without Private contents, so orphans can be found.

Admin Project listing shows Private Projects by **name and Owner only**. It never shows Tasks, descriptions, comments or Collaborators of Private Projects.

## 5. Orphaned Projects and departures

A Project is **orphaned** when its Owner is inactive (`users.active = 0`), or has lost editor access at last sign-in. The Admin screen flags them. An Admin may run `project.reassign_owner` to any active editor. The Project's Collaborators are unchanged. A notification goes to the new Owner (`project.ownership_received`), and to the Collaborators (`project.owner_reassigned`). The Admin still cannot read a Private Project unless they become the Owner or a Collaborator through that act; if the Admin makes themselves Owner, they have knowingly taken access and the activity log records it.

Tasks assigned to an inactive User stay assigned. An Admin screen lists them for reassignment. Automation actions never assign to inactive Users (the validator reports it).

## 6. Where access is enforced

- Every command handler starts with `a := access.Check(user, op, target)` returning allow or a typed error; handlers never test roles inline.
- The sync layer (`sync.go`) applies the visibility rules in 04 section 5. The same predicate functions are used by commands, so there is one definition of "can see".
- File downloads, exports, Gmail thread search and Picker tokens each check the same predicates.
- Automations run with the **Project's** rights but may not do what the creator could not: at save time the validator rejects cross-Project actions the Automation's creator lacks rights for (09).
- `viewer` is checked at the top of every command handler except the personal-preference ops listed in 3.

- **Followers** never grant access. When a task stops being visible to a follower (removed from the Team project they saw it through, collaborator removed, task reassigned), the follower is removed automatically; anyone who can edit a task can remove any follower. A task in no project shows a **Private** lock.

## 7. Required tests

A table-driven test iterates every op in [`05-api-reference.md`](05-api-reference.md) with every role and visibility combination, and asserts the matrix above. Adding an op without a matrix entry fails the build (the test enumerates the registry). See [`15-testing.md`](15-testing.md).


## 7. Automations in Team projects (decision, v0.3.0)

- **Anyone can trigger.** An Automation fires on a change to a Task in its Project no matter who made the change (an editor who is not a member, a Collaborator, another Automation up to the chain depth limit).
- **Actions run with the creator's rights.** Each Automation acts as a system actor "Automation: <name>", limited to its own Project and the triggering Task, and only while its creator is still an active editor and a member (Owner or Collaborator) of that Project. If the creator leaves, loses editor access or is removed from the Project, the Automation is skipped and shows "paused" in its run history until someone with rights re-saves it.
- **Non-members never gain structure rights through an Automation.** An editor who is not a member can move, edit and assign Tasks in a Team project (matrix above), but cannot create, edit or enable Automations. What the Automation does to those Tasks is what the member who built it authorised.
- **Attribution.** Changes made by an Automation are logged in the Task's activity as the Automation, with the creator named.
- **Personal Automations** (My tasks) run only for Tasks assigned to their creator, or personal Tasks they created.
