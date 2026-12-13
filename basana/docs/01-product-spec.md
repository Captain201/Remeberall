# 01. Product spec

> Part of the BAsana docs set. Vocabulary is defined in [`../CONTEXT.md`](../CONTEXT.md): use those words exactly. Decisions and their reasons are in [`adr/`](adr/). Requirement ids (for example `TSK-7`) are used by the build plan and the test plan to trace work.

## 1. Purpose

BAsana is Captain's in-house replacement for Asana. The office uses Asana for a lot of admin work and cannot justify its cost for the few features it actually uses. BAsana provides those features, only those, with a first-class fast UI, and it joins the existing internal tools through Captain's Tools (sign-in and notifications) and the shared Google Workspace (Drive, Calendar, Gmail).

The name is written **BAsana**, with exactly that capitalisation, everywhere a person can read it. Technical ids are lowercase `basana` (app id, `SSO_AUDIENCE`, image, container, module, cookie prefix).

## 2. Principles

1. **Speed first.** The main reason this exists is that cloud task tools feel slow. Everything a User may see lives in their browser; screens never wait on the server to draw (ADR-0003, [`12-pwa-and-performance.md`](12-pwa-and-performance.md)).
2. **One app, one look.** Every screen follows the same design rules ([`07-ui-ux.md`](07-ui-ux.md)), so the app feels like one product. No screen invents its own controls.
3. **Never leave the flow.** No browser `alert()`, `confirm()`, `prompt()` or pop-up windows. Everything is a modal, a panel or a popover inside the one tab. The only exceptions are links that leave BAsana for Google or Captain's Tools, which open in a new tab so the app keeps its place.
4. **Small and readable.** Go standard library only, vanilla JavaScript modules, no build step except `docker build` (ADR-0001). One person must be able to read all of it.
5. **Not a clone.** If Asana has a feature and it is not in this document, it is out.
6. **Server enforces, browser draws.** Every access rule is checked on the server. The browser is fast because it already holds the data, never because it is trusted.

## 3. Who uses it, and how big it is

- **Users:** Captain staff signed in through Captain's Tools (ADR-0002). No guests, no clients, no subcontractors.
- **Today (after about a year in Asana):** 1,439 Tasks and 26 Projects. Design budgets are **ten times that**: about 15,000 Tasks, 250 Projects, 150,000 Comments in total, and 25 Users.
- **Devices:** desktop browsers and phones (installed PWA), on the office LAN or the WireGuard VPN. Nothing is exposed to the internet.
- **Time and format:** Australia/Brisbane. Dates are `dd/mm/yyyy` on screen and date-only (`YYYY-MM-DD`) in storage and the protocol. The week starts on Monday.

## 4. Scope

### 4.1 In the first build (v0.1.0)

Everything in section 5 except the items in 4.2. The first build is intended to be a **fully usable app**, with only minor changes and bug fixes needed on the way to v1.0.

### 4.2 Not in v0.1.0

| Item | Why / when |
|---|---|
| Automation "wait N minutes/days" action | Needs durable scheduling. Planned for v0.2. |
| Google push webhooks | ADR-0007. Polling first; the sync is built so a webhook can trigger it later. |
| Offline writes | Cache is read-only offline (ADR-0003). |
| Light theme | Dark only. The CSS variables are structured so a light set can be added. |
| Guests / external collaborators | SSO covers staff only. |
| Asana import | Starting fresh. |
| Forms, approvals, portfolios, goals, workload, reporting dashboards, time tracking, likes, tags | Not used, or covered by a dropdown field. |
| Sending email, writing to Calendar, changing Drive sharing, creating Drive folders | BAsana only reads Google (ADR-0006). |

## 5. Functional requirements

Each line is one testable requirement. "Owner", "Collaborator", "editor", "viewer" are as in `CONTEXT.md`. Access rules are in full in [`06-permissions.md`](06-permissions.md).

### 5.1 Projects (PRJ)

- **PRJ-1** Any editor can create a Project: name, optional description, visibility (Team or Private, default **Private**), colour, and optionally a template (PRJ-11). The creator becomes its Owner.
- **PRJ-2** Only the Owner adds or removes Collaborators. A Collaborator can leave a Project themselves.
- **PRJ-3** Only the Owner can transfer ownership, to any User who can be an Owner (an editor). The previous Owner becomes a Collaborator unless they choose to leave.
- **PRJ-4** Only the Owner can switch a Project between Team and Private. Switching a Team project to Private shows a modal listing who will lose sight of it.
- **PRJ-5** The Owner and Collaborators can add, rename, reorder and delete Sections. Deleting a Section with Tasks requires choosing where those Tasks move.
- **PRJ-6** Each Project has three Layouts (Board, List, Gantt) over the same data. The last Layout used in a Project is remembered per User.
- **PRJ-7** A Project can be **archived** (hidden from lists, read-only, restorable by the Owner) or **deleted** (moved to Trash for 30 days, restorable by the Owner, then purged).
- **PRJ-8** Users can star Projects. The sidebar shows starred first, then recent.
- **PRJ-9** A Project chooses which fields from the field library it shows (see TSK-13).
- **PRJ-10** A Project can have one Linked folder (GGL-8).
- **PRJ-11** A Project can be saved as a **Project template** (Sections, Tasks, Subtasks, fields, Dependencies, Automations, and dates stored as offsets from the Project start). Creating a Project from a template asks for a start date and applies the offsets.
- **PRJ-12** A Project can be exported to CSV and JSON. There is no import.
- **PRJ-13** An Admin can reassign a Project whose Owner is inactive (ADM-6). The reassignment is logged and notified.

### 5.2 Tasks (TSK)

- **TSK-1** Quick-add: type a title and press Enter in a Section (Board), at the end of a Section (List), or from `C` / the palette. A new Task has Status = the default Status, no Assignee, and one Placement (or none if made from My Tasks).
- **TSK-2** A Task has: title (1 to 200 characters), description (light formatting, up to 20,000 characters), Assignee (zero or one User), start date, due date, Status, milestone flag, custom field values, Subtasks, Dependencies, Comments, Attachments, Linked files, Linked email threads, Followers and Task Collaborators.
- **TSK-3** **Status.** There is no checkbox. A Task is complete when its Status type is done. Completing sets `completed_at`; moving away from done clears it.
- **TSK-4** **Subtasks** nest to any depth (the UI stops showing indentation past 8 levels but still allows it). A Subtask is a Task with a parent. Drag to reorder and re-parent. A Subtask appears under its parent in every Project the parent is in, and can also have Placements of its own.
- **TSK-5** **Placements.** A Task can be placed in several Projects, each with its own Section and position (ADR-0004). Adding a Task from a Private project to a Team project requires confirming a modal warning.
- **TSK-6** **Assignment.** A Task has at most one Assignee, who must be an editor who can see the Task. Assigning someone adds them as a Follower and notifies them.
- **TSK-7** **Personal Tasks** (no Placement). The Assignee is the owner. Assigning a personal Task to someone else hands it over: they become its owner, and the previous owner stays as a Task Collaborator. Only the owner of a personal Task changes its Task Collaborators.
- **TSK-8** **Task Collaborators** help on a Task. For a personal Task they grant access. For a Project Task they are display and notification only, because access comes from the Project.
- **TSK-9** **Followers** are notified of changes. The Assignee, commenters and mentioned Users follow automatically and can unfollow.
- **TSK-10** **Dependencies.** A Task can be blocked by other Tasks (any depth, any Project, cycles refused). A blocked Task cannot be set to a done Status until all its blockers are done; the Status change is refused with a modal listing the open blockers. Where the blocker is in a Private project the viewer cannot see, the modal says "a Task you can't see" (ADR-0004).
- **TSK-11** **Parent completion.** Setting a parent Task to done while it has open Subtasks shows a warning modal with a "Mark all Subtasks complete" button. The user may also proceed anyway.
- **TSK-12** **Milestone.** A Task flagged as a milestone is drawn as a diamond on the Gantt and has a single date.
- **TSK-13** **Custom fields.** A global field library (types: text, number, date, single dropdown, multi-select, person). Values belong to the Task, so they are the same in every Project. Priority is a default dropdown field.
- **TSK-14** **Recurrence.** A Task can repeat (every N days/weeks/months/years, with weekdays for weekly). Default mode: when the Task is set to done, the next copy is created with dates shifted, Subtasks reset, and Placements kept. Optional mode: create on the schedule regardless.
- **TSK-15** **Duplicate** a Task (with Subtasks, optionally with Placements).
- **TSK-16** **Delete** moves a Task (and its Subtasks) to Trash for 30 days. The Owner of its Project, or the Assignee/owner for a personal Task, can restore it.
- **TSK-17** **Bulk actions** in List and Board: select several Tasks, then set Status, Assignee, due date, Section, or delete.
- **TSK-18** **Autosave** everywhere. There is no Save button; a small "Saved" indicator shows state.

### 5.3 Comments and the Timeline (CMT)

- **CMT-1** Comments use light formatting (bold, italic, lists, links, inline code), typed with markdown shortcuts or a small toolbar. Pasted images become Attachments.
- **CMT-2** `@` opens a picker of Users who can see the Task. A Mention notifies that User and makes them a Follower. In a Private project only the Owner can add a missing person as a Collaborator.
- **CMT-3** Authors edit or delete their own Comments (shown as "edited"). The Owner of the Project can delete any Comment.
- **CMT-4** Each Task has one **Timeline** merging Comments and changes ("Sam moved it to Waiting", "Automation: Weekly tidy set the due date"). Newest at the bottom, comment box fixed below.
- **CMT-5** An unsent comment draft survives closing the panel.

### 5.4 Layouts and navigation (LAY, NAV)

- **LAY-1** Board, List, Gantt: see [`08-layouts.md`](08-layouts.md).
- **LAY-2** **My Tasks** holds every Task assigned to the User plus their personal Tasks, in Sections only they see (defaults: Recently assigned, Today, Next, Later). Moving a Task between My Tasks Sections never changes its Project Section. Each card shows whether it is personal (green edge), team (blue) or assigned to me (amber).
- **LAY-3** **Dashboard** with drag-and-drop widgets that each User can show or hide: Due today and overdue, Assigned to me, Projects I own, Recent mentions, Helping with, Starred projects, Automations needing attention, Google Calendar (read-only agenda and month, optional Task due-date overlay).
- **LAY-4** Saved filters per User per Project.
- **LAY-5** Board can group by Section (default) or by Status.
- **NAV-1** Global search and command palette on `Ctrl/Cmd+K`, searching Projects, Tasks (title, description, Comment text, field values, linked file names, email thread subjects), People, pages and actions. All search is local.
- **NAV-2** Shortcuts: `C` new Task, `G` then `D` / `M` / `P` for Dashboard / My Tasks / Projects, `/` focuses search, `?` lists shortcuts, `Esc` closes the top layer.
- **NAV-3** Every Project, Task and page has a stable deep link (`#/project/12`, `#/task/345`). Notification links `/?task=345` and `/?project=12` resolve to them.
- **NAV-4** A full page refresh is never required: all data updates arrive live.

### 5.5 Automations (AUT)

Specified in [`09-automations.md`](09-automations.md).

- **AUT-1** Automations belong to a Project. The Owner and Collaborators create and edit them.
- **AUT-2** Each has one or more Triggers (any one fires it), optional Conditions (and / or / not, nested), and one or more Actions.
- **AUT-3** Triggers, Conditions and Actions come from a built-in registry that can be extended by adding one entry each.
- **AUT-4** Snippets: save a Trigger, Condition or Action (or a group) and insert it into another Automation. Import copies; the result is fully owned by the Automation.
- **AUT-5** Import a whole Automation from another Project the User can access, or from the shared Automation library. "Copy setup from a User" copies personal setup for onboarding (LAY-3 layout, My Tasks Sections, saved filters).
- **AUT-6** Recursion prevention: no Automation runs twice in one chain, chain depth is capped, and an Automation that runs too often is paused automatically with a reason and a notification.
- **AUT-7** Each Automation has a run history (last 50 runs) with result, trigger, and the reason for any failure, skip, warning or pause.
- **AUT-8** An Automation belongs to its Project, not to its creator. The creator is shown for information.

### 5.6 Notifications (NTF)

Specified in [`11-captains-tools-integration.md`](11-captains-tools-integration.md).

- **NTF-1** An in-app bell lists notifications and keeps their read state.
- **NTF-2** Every notification is also queued and sent to Captain's Tools as a signed event with a level set per type in Settings (including "none").
- **NTF-3** Read status sync is adopted: reading in either place marks both read.
- **NTF-4** BAsana never sends email, desktop alerts or messages by any other route.

### 5.7 Google (GGL)

Specified in [`10-google-integration.md`](10-google-integration.md). Optional: with no Google settings BAsana runs fully and these features explain how to connect.

- **GGL-1** Each User connects their own Google account once (read-only scopes).
- **GGL-2** Dashboard shows the User's Google Calendar, read-only, one-way, kept in sync by polling.
- **GGL-3** A Task can have **Linked files** from Drive, chosen with the Google picker in a modal, with name, icon, thumbnail and an "Open in Drive" link (new tab).
- **GGL-4** A Task can have **Linked email threads** chosen by searching the User's own Gmail in a modal. BAsana keeps subject, participants, message count, last-reply time and a short snippet per message in sync and shows "Open in Gmail" (new tab).
- **GGL-5** A new reply on a Linked email thread updates the Task, shows in its Timeline and can notify Followers.
- **GGL-6** If the attaching User's connection fails, their threads show a "sync paused" badge; another Collaborator can take over by re-attaching.
- **GGL-7** BAsana never creates folders, changes sharing, sends mail or writes to a calendar.
- **GGL-8** A Project has one **Linked folder** for quick access.

### 5.8 Files (FIL)

- **FIL-1** Attachments are uploaded into `./data/files`, up to `MAX_UPLOAD_MB` (default 25), with image and PDF previews inside the app.
- **FIL-2** Admins have a Storage page to find large or old Attachments and delete them in bulk, to empty Trash early, and to remove old backups (ADM-7).

### 5.9 Administration (ADM)

- **ADM-1** Admins are the users in `BASANA_ADMINS` (always) plus any added in Settings.
- **ADM-2** Admins configure the global Status list (name, colour, type).
- **ADM-3** Admins configure the custom field library.
- **ADM-4** Admins set notification levels per type (Settings, same pattern as quote-register).
- **ADM-5** Admins see Google connection health per User.
- **ADM-6** Admins mark a User inactive and reassign Projects whose Owner is inactive (PRJ-13).
- **ADM-7** Admins use the Storage page (FIL-2).

### 5.10 Platform (PLT)

- **PLT-1** Sign-in only through Captain's Tools SSO. The server enforces `editor` / `viewer`; a viewer's write is refused with 403 whatever the screen shows.
- **PLT-2** Installable PWA with an app-shell cache and a read-only offline copy of data ([`12-pwa-and-performance.md`](12-pwa-and-performance.md)).
- **PLT-3** Nightly backup into `./data/backups` with a documented, tested restore ([`14-operations.md`](14-operations.md)).
- **PLT-4** `GET /api/health` is public and returns only `{"ok":true}`. Version and commit are shown to signed-in Users.
- **PLT-5** Built and released per the app baseline (`docs/standards/APP-BASELINE.md`).
- **PLT-6** Accessible: keyboard operable, visible focus, modals trap focus, drag has a keyboard alternative ([`07-ui-ux.md`](07-ui-ux.md)).

## 6. What BAsana keeps from Asana, and what it drops

| Asana feature | BAsana |
|---|---|
| Projects, Sections, Tasks, Subtasks | Yes (Subtasks to any depth) |
| List, Board, Timeline (Gantt) | Yes. Calendar Layout for Tasks: no (the Dashboard calendar is Google's) |
| Multi-homing | Yes (Placements) |
| Dependencies | Yes (hard block on done) |
| Custom fields | Yes (library, six types) |
| My Tasks | Yes, with personal Sections |
| Inbox | Replaced by the bell |
| Rules | Yes, as Automations (When / If / Do) |
| Templates, recurring tasks | Yes |
| Comments, @mentions, followers | Yes |
| Attachments, Google Drive and Gmail integration | Yes, one-way read (see ADR-0006) |
| Approvals, forms, portfolios, goals, workload, reporting, time tracking | No |
| Guests, teams/orgs, admin console | No (Captain's Tools handles people) |
| Task likes, tags | No |

## 7. Non-functional requirements (summary)

Full budgets and tests are in [`12-pwa-and-performance.md`](12-pwa-and-performance.md) and [`15-testing.md`](15-testing.md).

| Area | Requirement |
|---|---|
| Open a view from a warm cache | under 300 ms |
| Switch Layout or page | under 100 ms |
| Drag, scroll, animation | 60 fps |
| Palette results | under 50 ms at 15,000 Tasks |
| First-ever load | progress bar with stage labels, usable within a few seconds on the LAN |
| Server memory | comfortably under 128 MB at design scale |
| Image size | `scratch`, binary plus CA certificates, small tens of MB at most |
| Availability | A restart loses no data and no queued notification |
