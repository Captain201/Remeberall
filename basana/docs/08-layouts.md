# 08. Views and layouts

> Specifications for every screen. Components and motion are in [`07-ui-ux.md`](07-ui-ux.md); data in [`03-data-model.md`](03-data-model.md). Each view is a module in `web/js/views/` exporting `mount(root, params)`, `update(delta)` and `unmount()`.

## 1. Routes

| URL | View |
|---|---|
| `/` or `/home` | Dashboard |
| `/my-tasks` | My Tasks (`?view=list|board`) |
| `/projects` | Projects list (all visible, with filters) |
| `/p/{id}` | Project, last used Layout (`/p/{id}/board`, `/list`, `/timeline`, `/overview`, `/automations`, `/settings`) |
| `/calendar` | Calendar (read-only, per User) |
| `/inbox` | Notifications page (the bell panel's full view) |
| `/settings` | User settings |
| `/admin/*` | Admin: `/admin/statuses`, `/fields`, `/people`, `/projects`, `/storage`, `/backups`, `/library`, `/templates`, `/trash`, `/about` |
| `?task=ID` | Task panel over whatever view is showing |
| `?google=connected|error` | One-shot status toast after OAuth return |

Unknown ids or inaccessible Projects show the "no longer available" state, then Home.

## 2. Project header (all Layouts)

Project name (inline editable by Collaborators), colour dot, visibility badge (Team/Private), Owner avatar, Collaborator avatar stack with an "Add" button for the Owner, star toggle, Layout tabs (Board, List, Timeline, Overview), Notes, Automations (bolt icon with count), filter bar (right), "Add task" button. A "…" menu holds Settings, Export, Archive, Save as template, Delete (Owner).

### Filter bar

Chips: Assignee, Status, Due (overdue, today, this week, custom), Field values, Has files, Blocked, Text search (local, in this Project). Filters combine with AND within a chip type and between types. **Saved filters** per User per Project (named, listed in a menu). Sort (List only): manual, due, status, assignee, created. Group (List only): Section, Status, Assignee, Due week, none. Active filters show as removable chips; state is in the URL (`?f=…`) and remembered per Project per User.

## 3. Board layout

- Columns are the Project's **Sections** (not Statuses): same as Asana. A Status pill on each card shows state. (Optional later: group by Status.)
- Column: header (name, count, collapse, menu with rename, delete, "Add task"), card list, "+ Add task" at the bottom (inline title input, Enter to add and keep adding).
- **Card**: title (two lines max), Status pill (always shown; Done Tasks show a tick instead of the pill), Assignee avatar, due date chip (amber due soon, red overdue), Priority chip, counters (Subtasks done/total, comments, files), blocked icon (when open blockers), milestone diamond, Project chip when shown in My Tasks.
- **Drag and drop**: pointer events with a 4 px threshold (mouse), 300 ms long press (touch); a ghost follows the pointer; a gap opens at the drop target; auto-scroll near edges; drop sends `task.move` with neighbours; keyboard drag per 07 section 11. Dragging a section header (Board: sideways, List: up and down, in projects and My Tasks) reorders Sections (`section.move`, `mysection.move`); a green bar shows where it will land. Dropping in another Project's board is not supported.
- Add Section: a ghost column "+ Add section" at the end.
- Completed Tasks: stay in place, muted, with a "Hide completed" toggle (remembered) that collapses them with animation.
- Empty column shows a faint dashed drop zone.
- Subtasks do not appear on Board cards (counters only); they open in the panel.
- Performance: columns render only visible cards beyond 100 per column (simple windowing by measured height); all counts always accurate.
- Select mode: Ctrl/Cmd+click adds or removes a card, Shift+click selects the range from the last clicked card; a plain click or Esc clears it. The selection resets when the page or layout changes, and only tasks still on screen stay selected. A bulk bar slides up (Assign, Status, Move to Section, Due, Delete).

## 4. List layout

Spreadsheet-style, grouped by Section (collapsible, animated). Columns (configurable per Project, reorder by drag, resize, remembered per User): Name, Status, Assignee, Due date, Start date, Priority and chosen custom fields, Projects (if in several), Comments count, Created.

- Row: drag handle, checkbox-style **Done toggle** (a circular tick that sets the Project's first done Status; the Task has no checkbox concept, only Status, ADR-0005), title (inline edit on click), cells (click to edit with the matching component: dropdown, date picker, person picker).
- **Subtasks** shown as nested rows with indent, expand/collapse caret, unlimited depth, drag to reorder or reparent (drop on a row's middle to nest, edges to place between). A parent shows `3/5` progress.
- Add row at the end of each Section ("Add task", Tab from a row adds a sibling; Tab+Shift outdent, Tab indent).
- Keyboard: arrow keys move cell focus, Enter edits, Esc cancels, `Ctrl/Cmd+Enter` opens panel, Space toggles Done.
- Sticky header and first column; horizontal scroll on narrow screens.
- Virtualised rows beyond 300 visible rows.
- Multi-select with bulk bar (as Board).
- Group by Status/Assignee/Due changes the grouping but dragging between groups then edits the underlying field (Status, Assignee, Due week start) and is explained in a hint chip.

## 5. Gantt (Timeline) layout

A Gantt chart of the Project's Tasks, built with SVG/DOM, no library.

### Structure

- Left pane (resizable, 320 px default): Task tree grouped by Section, with indent for Subtasks, collapse carets, Assignee avatar. Right pane: time grid.
- Header: two rows, a major unit and a minor unit that follow zoom (see below), a "Today" line (green), weekend shading, Brisbane calendar (week starts Monday).
- Rows 36 px (compact option 28 px). Bars 20 px high, rounded.

### Zoom levels

| Level | Pixels per day | Major / minor header |
|---|---|---|
| Year | 4.4 | Year, month initial |
| Quarter | 13 | Year, month |
| Month | 35 | Month, week |
| Week (default) | 105 | Month, day-of-week initial |
| Day | 283 | Week, day |

Task rows on a Timeline have no tick-to-complete circle (completing stays on Board, List and the Task panel), and a Milestone shows its title beside its diamond at every zoom level.

Zoom via a segmented control, the scroll wheel over the chart (one level per flick, keeping the date under the pointer in place), Ctrl/Cmd+scroll, or pinch. Over the Task column the wheel still scrolls vertically; Shift+wheel and sideways tilt scroll as normal. The dependency dot beside each bar shows at every level. The scrollable range runs from 4 years before the earliest Task date (or today) to 4 years after the latest. **Today** button recentres with a smooth scroll.

### Bars

- A Task with both Start and Due draws a bar between them (inclusive of the due day). Only a Due date: a one-day bar on the due date (short handle). Only a Start date: a one-day bar at start. No dates: the row appears under "Unscheduled" at the bottom with a dashed placeholder; dragging onto the grid sets dates.
- **Milestone** flag draws a diamond at the due date.
- Bar fill: the Status colour at 85 % opacity; progress shading from Subtask completion; Done Tasks are muted with a tick; overdue open Tasks have a red outline.
- A parent with Subtasks draws a summary bracket spanning its children (read-only; edits go to the Subtasks), unless the parent has its own dates, then its own bar plus a thin range line.
- Bar label inside if it fits, else to the right. Hover shows a tooltip card (title, dates, Assignee, Status).

### Interactions

- Drag the bar body to **move** (both dates shift by whole days, snap to day); drag the left or right edge to **resize** (sets Start or Due). Sends `task.update` once on release with a live ghost during drag. Holding Alt disables snapping to dependants (see below).
- **Dependencies:** arrows (elbow connectors) from the blocker's end to the dependent's start. Drag from the small connector dot on a bar's right edge to another bar to create `task.add_dep`. Click an arrow to select and delete. Invalid (cycle) targets show a red cross and refuse.
- **Dependency scheduling aid:** if a dependent starts before its blocker ends, the arrow is red and the dependent bar gets a warning tick. When a blocker moves later, a toast offers "Shift 3 dependent tasks by 2 days" (one click applies as one compound `/api/cmds`). It never moves Tasks silently. (Full automatic scheduling is out of scope for v0.1.0.)
- Click a bar or row title opens the Task panel. Double-click a bar row empty area creates a Task at that date (inline title).
- Click-drag on empty row area creates a new Task spanning the dragged range.
- Left pane drag reorders Tasks and sections as in List.
- The left pane and grid scroll vertically together; the header sticks.
- Mobile: read-only pan/zoom; tap opens the Task panel.

### Performance

Only rows and bars in the viewport (plus overscan) are in the DOM; arrows only for visible pairs. Target: 2,000 bars, 60 fps pan.

## 6. My Tasks

Per-User page showing every Task the User is the **Assignee** of, including those in Projects they are not a member of and personal Tasks, **plus personal Tasks they are Task Collaborator on** (marked "Collaborating").

- Layouts: List (default) and Board; same components as Projects but the columns are the User's **My Tasks Sections** (defaults: Recently assigned, Today, Next, Later; User-creatable, renamable, reorderable, deletable except Recently assigned).
- Newly assigned Tasks land in the `is_inbox` Section ("Recently assigned") at the top until the User moves them (a `my_slots` row is created when moved).
- A Task's My Tasks slot is independent of its Project Sections. Moving a card here changes only the User's arrangement (`myslot.set`).
- Visual cues: **Personal** (no Project) shows a small person icon; **Team** Project Tasks show the Project dot; **Private** Project Tasks show a lock; a filter chip row "All / Personal / Team / Private / Collaborating".
- Completed Tasks hide by default (toggle "Show completed", last 7 days default).
- "Add task" creates a **personal** Task assigned to the User; the quick-add accepts `@name` and a due date phrase ("fri", "next mon").

## 7. Home Dashboard

Customisable drag-and-drop widgets, per User, each toggleable (Settings or the "Customise" button). Layout is a 12-column grid, saved in `dashboard_layouts`; widgets resize in presets (small, medium, wide, tall). Unlisted defaults for a new User come from the shared default layout (Admin), or "Copy setup from a User" (07).

| Widget | Content |
|---|---|
| **My tasks due** | Overdue, today, this week; click to open |
| **Recently assigned** | Latest assignments to me |
| **Starred projects** | Cards with progress and next due |
| **Project health** | Per-Project progress bars (done/total), overdue count |
| **Mentions** | Latest @-mentions of me |
| **Calendar (my day / week)** | One-way, read-only Google Calendar; agenda list; "Open in Google Calendar" new tab; needs Google connected |
| **Linked email replies** | Threads linked to my Tasks that have new replies since I last opened them |
| **Recent activity** | In Projects I own or collaborate on |
| **Quick add** | Single input for a personal Task |
| **Milestones** | Upcoming milestones across visible Projects |
| **Workload** | Open Tasks per editor (Team + my Projects), a simple bar list |

A widget that needs a missing connection shows a small "Connect Google" prompt in place. A drag handle appears in customise mode; widgets snap to the grid; an animated reflow follows. Mobile stacks widgets in one column in their order.

## 8. Projects list

Cards or table (toggle). Columns: Name, Owner, Visibility, Collaborators, Open tasks, Overdue, Next due, Updated. Filter by mine (Owner/Collaborator), Team, Private, Starred, Archived. "New project" opens a modal: name, description, visibility (default Private), start from blank or a Template, optionally invite Collaborators.

## 9. Project Overview and Settings

**Overview** tab: description (editable), progress ring, counts by Status, upcoming milestones, recent activity, linked folder card (Open in Drive new tab; Owner/Collaborators can link or change it with the Picker in a modal), members list.

**Settings** (Collaborators and Owner): name, description, colour, start date, Custom fields to show, Linked folder, Automations shortcut; Owner-only block: visibility, Collaborators (add/remove with search), transfer ownership (modal with explanation), archive, save as template, delete.

## 10. Calendar

One-way, read-only, per User. Month, week and agenda views of the User's selected Google calendars, plus (toggle) their Tasks with due dates (read-only chips that open the Task panel). Calendar choice per User in Settings. Events open a small popover with "Open in Google Calendar" (new tab). A "last synced" note and a refresh button. No Google connection: an empty state explains how to connect.

## 11. Automations editor (Project > Automations)

Details in [`09-automations.md`](09-automations.md). Layout: list of Automations on the left (enabled toggle, name, last run result, paused badge with reason), editor on the right with three stacked cards **When**, **If**, **Do**, each with "Add" menus grouped by category, nested And/Or/Not groups for conditions, per-block "Save as snippet" and "Insert snippet", a "Test on a Task" panel, and a Run history tab (last 50 with reasons). "Import" menu: from another Project, from the shared library, or from a Snippet.

## 12. Admin screens

- **Statuses**: ordered list with colour, type (open/waiting/done), default marker, retire; drag to reorder.
- **Fields**: library of custom fields; add/edit/retire; options for dropdowns.
- **People**: Users with access level (read-only, from Captain's Tools), Admin toggle, inactive toggle, last seen, Google connected; orphaned Projects and Tasks assigned to inactive Users with one-click reassign.
- **Projects**: all Projects by name and Owner (Private shown name/Owner only), orphan flags, reassign owner.
- **Storage**: total size by area (database, backups, uploads); Attachment table sortable by size, age, Project, uploader, with filters "over 5 MB", "older than 6 months", "on completed Tasks", bulk select, remove (leaves tombstone), download. Shows disk free.
- **Backups**: list, "Back up now", download, last result, retention.
- **Library** and **Templates**: manage shared Automations and Project templates.
- **Trash**: all trashed Projects and Tasks with purge-now and restore.
- **About**: version, commit, build time, uptime, DB size, revision, connected clients count, Google and Captain's Tools config checks (green/red with plain explanations).

## 13. Settings (per User)

Profile (read-only from Captain's Tools), notification levels per event type (None/Low/Medium/High; defaults in 11), Google connection (connect, disconnect, status, calendars to show), Dashboard (reset layout), Keyboard shortcuts list, "Clear local data" (wipes this browser's cache and reloads, with explanation), Installed app info (install button when PWA prompt available).

## 13a. Activity
Left menu, between Timeline and All projects (`/activity`, shortcut G then A). One list of every change, grouped by day, with filters for type, action, person, date and a search box. Rows the server marks `redacted` are drawn as "<person> created a private task" with a lock and no link.

## 13b. Company Timeline
Left menu, between Calendar and Activity (`/timeline`, shortcut G then T), headed "Company wide timeline". One Gantt (same zoom, wheel, bars and dependency dots as a Project Timeline) of every Task that has a start or due date and sits in at least one live (not archived) Project the person can see. Personal tasks and undated Tasks are left out. Milestones are listed first in their own "Milestones" group; all other Tasks follow in a "Tasks" group, flat (no Subtask nesting, a dated Subtask is its own row) and sorted by start date. Each row shows its Project. Completed Tasks are hidden until "Show completed" is on (remembered). Bars drag, resize and link exactly as in the Project, under the same per-Task permissions; double-clicking an empty row does nothing because there is no single Project to add to.

## 14. Trash

Per User: their trashed Tasks and Projects (Owner), 30 days, Restore, Delete now. Restoring a Task restores it to its former Section if it still exists, else to the first Section.

## 15. Sign-in and error pages

Signed-out page (no data, no API calls): logo, "Sign in with Captain's Tools" button (same-tab redirect to `SSO_LOGIN_URL`). It is a small self-contained HTML page with inline CSS, served by Go for any page request without a valid session (HTTP 401, no app files, per the SSO spec; see [`11-captains-tools-integration.md`](11-captains-tools-integration.md)). Other pages: 403 "You don't have access to BAsana", 5xx friendly page with retry. The installed PWA, when the session has expired, shows the same page after the service worker's navigation request returns 401.

## 18. Undo toast
After a change a person makes (task edits, dates and timeline drags, status, assignee, moves between Sections, dependencies, bulk changes, moving a Task or Project to Trash, project rename/archive, switching an Automation on or off) a toast appears for **5 seconds** with an **Undo** button. Undo sends the reversing command, so it follows the usual permissions and appears in Activity. Reordering inside one Section, and deleting a Section, Comment or Automation (removed for good), have no Undo. The reversing commands are worked out in the browser (`UNDO` in `web/js/store.js`) from the data held before the change.

## 19. Notes tab, Vibe Timeline, ranged milestones, section sort (v0.15.0)

**Notes tab** (`/p/:id/notes`, between Overview and Settings). Titled notes kept with the Project (variations, reminders, builder and client requests). Toolbar: category chips with counts (All, General, Variation, Client request, Builder request, Reminder, Decision), a search box, and **New note** for members. Pinned notes come first, then newest first. A card shows the title, category chip, author and date, "edited by X, ago" once changed, the body (the same small Markdown subset as comments), and its files (preview, download, remove) with **Attach file**. Members (Owner, Collaborators, Admins on Team Projects) also get Pin, Edit and Delete (5 s Undo). Everyone who can see the Project reads the notes. Changes show in Activity under Projects.

**Dependencies** in the Task panel: **Add blocked by** (the picked Task must finish first) and **Add blocking** (this Task must finish before the picked one); each list row has a remove button. Both call `task.add_dep`; a person can only add "blocking" when they may edit the other Task.

**Vibe Timeline** (company Timeline, top group). One row per live Project that has dated Milestones, ordered by its earliest Milestone: the Project name (click opens it) on the left and all of its Milestones on one line. A Milestone's title shows beside its diamond unless the next diamond is too close. Respects the show-completed toggle and the filter bar. No bars, dots or dependency arrows on these rows.

**Milestones with two dates.** A Milestone with a start and a different due date shows a diamond on each date joined by a line (every Timeline, and the Vibe rows). The title sits beside the due-date diamond.

**Sort by** (section menu on Board and List): Manual (default), Created, Due date, Priority (Low to High option order), Last activity (latest of the Task's change time and newest comment), each ascending or descending; blank values go last either way. It is view-only and per person, saved as the preference `sort_<projectId>` = `{sectionId: {by, dir}}`. A "Sorted: …" tag in the section header returns it to Manual. Dragging to reorder inside a sorted section is blocked with a toast; dropping a Task in from another section still works and puts it at the end. The Timeline follows the same order.
My Tasks (v0.16.0) has the same section **Sort by**, including on Recently assigned, saved as the preference `sort_my`.

Note cards (v0.17.0) offer Upload file, Link Drive file and Link email, as the task panel does.
