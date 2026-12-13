# Changelog

## 0.19.0

- **New name and look.** The app is now called Remeberall, with a new anchor icon and wide logo. Ids, paths, the binary and the Docker image are still `basana`.
- **Accounts with their own passwords.** An admin creates them on the server with `basana user add NAME`. The first account keeps everything the Local user had. Passwords are stored as slow, salted hashes, and wrong guesses are slowed down and locked out after a few tries. Sign out is in the Account menu and also removes BAsana's copy of your data from that browser.
- **Install it on your phone.** BAsana now works offline as an installed app: if the server can't be reached it opens from its cached files, or shows a short "You're offline" page. It has new app icons, larger touch targets, and room for the phone's notch and home bar.
- **For whoever runs the server:** BAsana can serve HTTPS itself (`TLS_CERT`, `TLS_KEY`), listen on a chosen address (`LISTEN_ADDR`), keep the database elsewhere (`DB_PATH`), and back up from the command line (`basana backup PATH`). It has a `/healthz` check and logs one structured line per event. Everyone signs in again once after this update.

## 0.18.0

- **Password sign-in for standalone use.** Without Captain's Tools, set `BASANA_PASSWORD` (at least 8 characters) and BAsana asks for that password before opening. Everyone who signs in is the one built-in Local user. Sign out is in the Account menu. Sessions last `SSO_SESSION_HOURS`. Leave it empty to keep the old open mode.

## 0.17.0

- **Drive links and emails on Notes.** Each project note can now link Google Drive files and Gmail threads as well as upload files, the same way tasks do. Linking needs Google connected in Settings. Anyone who can see the project sees the links; the people who can edit notes add and remove them. (Note files also no longer appear in the task-only "Attached files" list.)

## 0.16.0

- **Sort by on My Tasks.** The section menu on My Tasks (Board and List, including Recently assigned) now has the same **Sort by** as projects: Created, Due date, Priority or Last activity, ascending or descending, per section. It also orders the My Tasks Timeline rows. **Manual** or the "Sorted" tag restores your own order.

## 0.15.0

- **Project Notes.** A new **Notes** tab on every project, between Overview and Settings. Add titled notes to keep track of variations, reminders and what the builder or client asked for. Each note has a category (General, Variation, Client request, Builder request, Reminder, Decision), can be pinned to the top, can carry attached files, and shows who wrote it and who last edited it. Filter by category or search the text. Anyone who can see the project can read its notes; the owner, collaborators and Admins (on Team projects) add, edit and delete them, and note changes appear in Activity.
- **Block in both directions.** In a task's Dependencies you can now choose **Add blocked by** (the other task must finish first) or **Add blocking** (this task must finish before the other one), and remove either kind from the same list.
- **Vibe Timeline.** The company Timeline gets a new group at the top: one line per project, carrying all of that project's milestones, so you can see where projects line up and where the busy and quiet periods fall. Projects with no dated milestones are left out.
- **Milestones with a start and due date** now show a diamond on each date joined by a line, on every Timeline.
- **Sort by, per section.** The section menu (Board and List) has a new **Sort by** with Created, Due date, Priority and Last activity, each ascending or descending. It only changes how that section looks for you, is remembered, and **Manual** (or clicking the "Sorted" tag) puts the hand-made order back. Dragging to reorder inside a sorted section is switched off.
- **Drag sections into the order you want.** On a project Board or List, and on My Tasks, click and hold a section header and drag it between the other sections. The order is saved and shared (project sections for everyone, My Tasks sections for you).

## 0.14.0

- **Admins can manage any Team project.** An Admin can now change settings, sections, fields and automations on every Team project, and archive, transfer or delete it, even when they are not its owner or a collaborator. Before, only the owner (or a collaborator, for structure and automations) could. Private projects stay hidden from Admins.
- **Undo on every change.** After you change something a toast appears for 5 seconds with an **Undo** button: task edits (dates, assignee, status, fields, moving between sections, timeline drags, dependencies), bulk changes, moving tasks to Trash, and project and automation changes (rename, archive, delete, switch on or off). Deleting a section, a comment or an automation can't be undone, because they are removed for good.
- **Fixed:** the company Timeline left out tasks in Team projects you are not a member of. It now shows every Team project you can see.

## 0.13.0

- **Scroll wheel zooms the Timeline.** Roll the wheel over the chart to step between Day, Week, Month, Quarter and the new Year view. The date under your pointer stays where it is as you zoom. Over the task names on the left the wheel still scrolls up and down, and Shift+wheel or sideways tilt scroll as before. Ctrl+wheel and pinch still zoom too.
- **The Timeline now extends at least 4 years either side of today (or of your earliest and latest dates)**, instead of stopping about a month past the last date.
- **Company Timeline.** A new Timeline page in the left menu, between Calendar and Activity (or press G then T). It shows every task with a date across all your projects, with all milestones in a group at the top and the tasks below, sorted by start date. Each row shows its project. Completed tasks are hidden unless you turn on Show completed. You can drag, resize and link bars here just like in a project.
- **Timeline tidy-ups.** Milestones now show their title beside the diamond at every zoom level. The tick-to-complete circle is gone from every Timeline (it stays on Board and List), so a task can no longer be completed by accident there. The dependency dot no longer shows through the task names when you scroll sideways.
- **Closer zoom on every level.** Year, Quarter, Month, Week and Day are all zoomed in about 4.4 times from before.
- **Closer Day and Week zoom.** Day now shows about 5 days across (was about 21) and Week is zoomed in by the same factor (about two weeks across instead of nearly two months).
- **New Year view** on the Timeline: 4.4 pixels per day, with the year and month initials across the top.
- **Dependency dots show at every zoom level.** The little dot beside each bar (drag it onto another bar to create a dependency) used to vanish on Month and Quarter. It's now there on all five, and the drop target is a little more forgiving on narrow bars.

## 0.12.0

- **What's new in About.** Click the version chip (or Account → About BAsana) and open the new **What's new** tab: every release as a card, newest first, with the one you're running marked "You are here". Each change has a headline, its details underneath and a New / Fixed / Improved label where it's clear. The latest three open by default, older ones fold away, and there's a search box. The text comes from this file, which is now built into the server, so it always matches the version that's running.
- **Builds are no longer stamped "-dirty" when you commit.** With step 4 ticked, `_build-docker.ps1` now commits locally *before* building, so the build carries the real commit hash; the push still waits until the container is healthy. Whatever the build leaves behind (the saved image) goes in a second "(docker image)" commit. The dirty check also ignores `_docker-build` and `_changes`.

## 0.11.1

- **Creators can always manage their own tasks.** If you create a task for someone else you can now add or remove its collaborators (before, being only a collaborator on it wasn't enough and you got "no permission"). You also keep access to a personal task you created even if you are later removed as a collaborator.
- Removing yourself from a task's collaborators no longer warns when you are the creator, since you can't lose access that way. For everyone else the "You will lose access" warning still appears.
- This applies to tasks that aren't in a project. For tasks in a project, project membership still decides access, so removing someone from a private project still removes their access.

## 0.11.0

- **My automations now have every trigger, condition and action that project automations have.** Previously "Task moves to a section", "Task is in section", "Move to section" and a few others were hidden or refused in My automations. In My automations, "section" means one of your own My Tasks sections (Recently assigned, Today, Next, Later and any you added), and the blocks are worded to match ("Move to one of my sections", "Task moves to one of my sections").
- Dragging a task between My Tasks sections now fires "moves to section" for your My automations (and only yours).
- "One of my tasks is added to a project" can be limited to a particular project; "Also place in project" lists the sections of the project you chose, in both project and My automations.
- "For each task" in My automations covers your assigned tasks and your personal tasks. "Enable or disable an automation" in My automations can only reach your own.
- Added tests for all of the above.

## 0.10.1

- The selected tab in My Tasks (Assigned to me, Following, Collaborating, Everything) now has a green border and tint so it's obvious which one you're on.
- Added tests proving that a private task you create for someone else reaches you (on load and live) with you listed as a collaborator.

## 0.10.0

- **Task cards never wrap.** Rows are fixed: project (or Private) with any Blocked/repeat/milestone flags on the right, then status and due date, then priority, subtask/comment/attachment counts and the assignee. Long names are shortened with an ellipsis instead of pushing things onto a new line, chips share one height and width so edges line up, and empty values stay as greyed placeholders.
- **More room for the board.** Columns now run the full height of the screen with much smaller bottom margins.
- **One header for Projects and My Tasks.** Both have the same three rows: people/scope, tabs, filters. My Tasks gains **Timeline** and **Overview** tabs; its Assigned to me / Following / Collaborating / Everything switch sits where the project title is, and All / Personal / Team / Private sit where Share and the star are. **Automations** in a project is now a button on the tabs row (as in My Tasks) instead of a tab, and the underline is gone from both.
- **Show completed** replaces Hide completed. Completed tasks are hidden by default in Projects (Board, List, Timeline) and My Tasks, and the setting is remembered per project and for My Tasks.
- **Saved filters on My Tasks**, same as projects.
- Fixed the filter box losing focus (and the cursor position) while you typed.

## 0.9.2

- **Uniform task cards.** Every card has the same slots in the same order: project (or the **Private** badge in the same spot), status and due date, priority, then subtasks, comments and attachments, then the assignee. Anything not set (no date, no priority, no assignee) shows as a greyed placeholder so cards line up.
- **A private task made for someone else keeps you on it.** If you create a task with no project and assign it to another person, you are added as a Collaborator automatically so you can still open it. The New task window tells you this before you save, and a message confirms it afterwards.
- **Delete warnings.** Deleting several tasks at once now asks first. If you can only see a task as a Collaborator (so you couldn't restore it from Trash yourself), deleting it warns you that only Undo will bring it back.

## 0.9.1

- Merged the 0.7.2 and 0.7.3 changes (project pill on My Tasks board tiles, Automations button on My Tasks) with 0.8.0 to 0.9.0 (Activity log, tidier task properties). No behaviour changes beyond the merge.

## 0.9.0

- **Task properties tidied.** Labels and values now line up on one grid with the same row height. Values that are set (an assignee, a date, a project) are bright; anything unset ("Unassigned", "No date", "None", "Never") and every Add button is greyed with a dashed outline, so what's actually filled in stands out at a glance.
- **Created when, and by whom** is shown on every task, whoever owns it. Tasks made by an automation say so.
- **Subtasks, comments and attachments always show** on cards and list rows: green, blue and amber when there is something, grey when there is nothing. Hover for the count.
- **Warning before you remove your own access.** Taking yourself off as a collaborator, or removing a task from the only project that lets you see it, now asks first and explains you won't be able to open the task afterwards. Removing yourself from a private project asks too.

## 0.8.1

- Activity now refreshes every time you open it, and whenever anything changes while you're on it. Before, it only loaded once per browser refresh.

## 0.8.0

- **Activity** in the left menu (shortcut G then A, also in the Ctrl/Cmd+K list): a log of every change anyone makes, newest first, grouped by day, each with the person, the time (hover for the exact second) and what changed. It covers tasks, comments, files and email links, projects and sections, automations, settings and admin changes, restores and emptying the Trash. Changes made by Automations are included.
- Filter by **type of change**, the **specific action**, **person** (or all Automations), **date** (today, yesterday, last 7 or 30 days, or pick dates) and a search box. Older entries load with *Show older*, and it refreshes itself every 30 seconds.
- **Private things show the event, not the detail.** Anything you couldn't open yourself (a personal task, a private project and the tasks, comments and automations in it) appears as "Sam created a private task". The title, the details and the link are never sent to your browser, and search can't match them. The person it belongs to, and members of a private project, see it in full. Admins get no extra view.
- Your own screen settings (preferences, saved filters, Home layout, stars, My Tasks sections, following) are not logged. The log keeps 400 days, and a restore rolls it back with everything else.

## 0.7.3

- **My Tasks** has an **Automations** button in its header that opens My automations (previously only reachable from the Account menu). Only shown to editors on their own My Tasks.

## 0.7.2

- **My Tasks** board tiles now show which project each task is in: a small pill with the project colour and name under the title (a lock for private projects, "+N" when a task is in more than one project). Personal tasks show no pill. Project boards are unchanged.

## 0.7.1

- Home customise: fixed sections overlapping each other. Each section's title bar was counted outside its card, so cards ran into the next section; sections now lay out as one block with proper spacing.

## 0.7.0

- **Restore from a backup** in Admin → Backups. Pick a backup, confirm, and BAsana swaps the data in without a restart; everyone's browser reloads. A safety backup of the current data is made first, so a restore can itself be undone. Sign-ins, admins and Google connections are kept. Uploaded files are not touched.
- **Admin → Storage**: "By project" rows open the project, "Largest files" rows open the file preview and name the task (and project) the file is on, with a link to the task. Private tasks and projects you can't see show a lock instead of a link. Personal-task files are totalled on their own line. New **Browse all files** button.
- **My Tasks** now has the same filter bar as projects (search, Assignee, Status, Due, Blocked, Has files).
- **Home**: new **Attached files** and **Linked files** widgets (off by default; turn on in Customise) alongside **Linked email replies**. Each opens a window listing everything of that kind with search, type, project, person, date and sort filters, and a *Show more* button, so they keep working as they grow.
- **Home customise**: drag the grip to move a section, drag the bottom-right corner to resize (width in 12 columns, and height), double-click the corner to reset the height. Arrow keys work on both for keyboard users. The Up/Down/Small/Wide buttons are gone; the show/hide switch stays.
- Filter "Due today / overdue" now uses the server's calendar day instead of UTC.

## 0.6.4

- My Tasks: the **Private** filter now includes personal tasks (the ones with the green lock) as well as tasks that are only in private projects. **Personal** still means tasks in no project.
- A personal task you own now always shows in My Tasks, even if nobody is assigned, it has no followers and no collaborators. Before, un-assigning a personal task made it vanish from My Tasks (it still existed, but could only be found by search).

## 0.6.3

- Personal tasks (not in any project) now show a green **Private** lock on cards and list rows, and the task panel's Projects row says who can see it.
- Followers can now be removed. Every follower in the task panel has an X (anyone who can edit the task can use it); before, only you could unfollow yourself.
- When a task stops being visible to someone (taken out of a Team project so it became personal, a collaborator removed, or reassigned), they are automatically removed as a follower, so they stop getting notifications about it. Followers left behind by earlier versions are cleaned up when the server starts.

## 0.6.2

- Fixed "The API developer key is invalid" in the Drive picker when the API key is restricted to this site. BAsana was telling the browser to send no referrer, so Google couldn't see which website the key was used from. It now sends the site address only (never a task URL). You can keep the key's Website restriction on.
- Fixed linked emails opening Gmail's "Temporary Error (404)". Links now use `?authuser=<your email>`, which picks the right Google account whichever position it has in the browser. Emails linked before this also open correctly.
- Drive picker now opens with tabs for My Drive (folders first), Shared drives, Shared with me and Recent, so shared drives can be browsed without searching.

## 0.6.1

- Fixed Settings, Calendar and Home still saying "Google isn't set up on this server" after Google was configured (Admin > About showed it enabled). The browser kept an old copy of the server's settings, and a restart didn't refresh it. The browser now refreshes its cache whenever the server's settings or version change.

## 0.6.0

- Built-in file viewer for task attachments. Click a file name to preview images, PDFs, video, audio, and text files (plain text, code, JSON pretty-printed, CSV as a table, Markdown) without downloading. Left/Right arrows move between a task's files. Large text files preview their first 1 MB.
- Files the viewer can't show (Word, Excel, zip and so on) open in a new browser tab instead, so the browser shows them if it can and only downloads them if it can't.
- Every file has a Download button in the list, and the viewer has both Download and Open in browser.
- Files are always served with a server-chosen type: web pages, XML and scripts show as plain text and never run, and every file response carries a sandboxing security policy. The app now allows same-site frames so PDFs can be previewed.

## 0.5.2

- "Back to Captain's Tools" now goes to SSO_LOGIN_URL exactly as set (for example https://tools.lan.example.com.au/tools) instead of the site's home page. CT_URL still overrides it.
- Multi-select fixed:
  - Ctrl/Cmd+click adds or removes one task; Shift+click selects the whole range from the last task you clicked, so deselecting no longer flips the wrong rows.
  - A plain click selects just that task and clears any multi-selection; Esc clears it too. Moving with J/K or the arrow keys also drops the multi-selection.
  - The selection no longer carries over when you change page or switch between Board, List and Timeline, and tasks that are deleted or hidden drop out of it, so the "N selected" bar always matches what you can see.
  - Task cards and rows can't be text-selected by Shift+click any more.
  - Selected cards on the board are tinted green like selected list rows.

## 0.5.1

- Tasks: clicking a task's background (card or list row) now selects it, so the A, D, Space and Enter shortcuts work after a mouse click, not just after the arrow keys. Clicking the title opens it (pointer cursor on the title only). The selected task is outlined in green. Opening a task also selects it.
- List view: a single click on a title now opens the task (it no longer starts inline renaming).

## 0.5.0

- Higher-contrast theme: brighter text, muted text and section counts; stronger borders.
- Project tabs: the Overview and Automations tabs are now remembered per person, like Board, List and Timeline.
- Task Timeline now shows Comments only by default; your All/Comments choice is remembered.
- Comments: Enter adds a new line; Shift+Enter or Ctrl/Cmd+Enter posts. @ mentions show a list you can drive with Up/Down, Enter or Tab (Esc closes), and appear as @Name while typing and when editing (stored as before).
- Fix: a new comment didn't appear in the task panel until you clicked away (an empty focused box was blocking the repaint).
- My Tasks: new Assigned to me / Following / Collaborating / Everything switch with counts.
- Tooltips: field labels in the task panel and common form fields now explain what they are for (including Start date).
- Keyboard shortcuts help rewritten to match exactly what works (each key was tested).

## 0.4.1

- Account menu: "Back to Captain's Tools" (address from CT_URL, or the site SSO_LOGIN_URL points at; hidden when neither is set).

## 0.4.0

- One toast per action when automations run ("⚡ 2 automations ran on 'Task'") with a Details button; failures show in red. Only the person who made the change sees it; at most 3 toasts show at once.
- Version chip in the top bar (and Account menu > About BAsana) for every user: version, build, built date, server start time and live uptime, Go runtime, schema, sign-in mode, connection state, copy-details, check for updates.
- Server-offline detection: a banner appears when the server can't be reached (not just when the browser is offline), and BAsana reconnects, catches up on missed changes and shows "Back online" by itself. The stream now sends a heartbeat every 15 s; a silent stream is probed automatically.
- Stale front-end detection: the server stamps each build into the page. After an update an open tab notices, shows a banner and reloads itself once nothing is open or half-typed. A restarted server also triggers an immediate catch-up.
- New unauthenticated GET /api/ping (build id, version, start time); /api/version returns the extra build details.

## 0.3.1

- Automations no longer fail silently: the creator is notified on the first failure of a run of failures ("Automation couldn't run", with the reason). Personal automations that pause now notify their creator too. New notification type "An automation couldn't run" (adjustable in Settings).

## 0.3.0

- Fix: date picker and dropdowns now open above dialogs (z-order).
- Viewers: no projects by default; they see only projects they are added to as a Collaborator, read-only. Viewers can now be added as Collaborators. Edit controls and the Settings tab are hidden for them. Fixed stray "null"/"false" text in the UI.
- Fix: editors can now move, place and unplace tasks in Team projects (previously only members could, contrary to docs/06).
- Documented how Automations behave in Team projects (docs/06 section 7).
- Admin > People: admins set in BASANA_ADMINS are locked on.
- Admin > People: "Remove this account" for the built-in Local user once Captain's Tools sign-in is on; its content is handed to the Admin who removes it.

## 0.2.2

- Fix: a newly granted Admin (or other access change) was hidden by the browser's cached profile until the cache was cleared; /api/me now always wins.

## 0.2.1

- BASANA_ADMINS now ignores stray quotes and spaces around ids; boot log shows how many admin ids were loaded.

## 0.2.0

- Fix: automations now fire when a specific status, section or user is chosen (numeric event values were ignored).
- Automations: "any" option for from/to status, section and field triggers; personal automations for My tasks (Account menu > My automations).
- Items you add now appear immediately (post-command delta fetch, safer repaint deferral, focus restore).
- Dragging cards no longer selects text.
- Free-hand date field with smart suggestions (e.g. "tomorow") plus a date-picker button, in New task and the date popover.
- New "Project" button beside "Task".
- Admins can edit automation library entries and project templates (full editors).
- Admin > Backups shows the next automatic backup and when each backup is auto-removed.
- Trash shows when each item is auto-removed; Trash is now its own view (Account menu > Trash).
- Project Settings and Overview can link a Google Drive folder.
- Sidebar matches Captain's Tools (logo, collapse button); Admin moved to the Account menu; All projects under Calendar; Team projects last.
- Tooltips on all controls; layout fixes (Unassigned avatar, popover width, Gantt left pane).

## 0.1.1
- Fix: start-up failed with `open /data/backups: permission denied` when ./data was already owned by 10001 (root without DAC_OVERRIDE could not create subfolders). Subfolders are now created after dropping to UID 10001, and the recursive chown is skipped when the folder already belongs to it.

## 0.1.0
- First complete build: Go backend (SQLite revision log, per-user visibility, NDJSON bootstrap, SSE deltas, idempotent commands, Automations engine, notification outbox to Captain's Tools, scheduler, recurrence, trash, nightly backups), optional read-only Google Calendar and Gmail links, and the PWA frontend (Home, My Tasks, Projects with Board/List/Gantt/Overview, Automations, Calendar, Inbox, Settings, Admin, Ctrl/Cmd+K palette).
- Tests: SSO standards vector and claim failures, replay, CSRF, viewer read-only, private-project leakage, task guards, recurrence maths, source guards (no native dialogs, no external assets, no third-party modules), plus `web/test.html` for frontend logic.
- Deviations from the docs: docs/17 section E.

## 0.1.0 pre-release notes
- Specification: product spec, architecture, data model, sync protocol, API, permissions, UI/UX, layouts, automations, Google, Captain's Tools, PWA/performance, security, operations, testing, build plan, assumptions (docs/01 to 17), ADRs 0001 to 0009, glossary.
- Build files: Dockerfile (scratch, non-root via privilege drop), docker-compose.yml, .env.example, icons, adapted `_build-docker.ps1`.
- WP0 done: Go skeleton (config with fail-fast checks, privilege drop, healthcheck subcommand, embedded gzip static server with app-shell fallback, security headers, SQLite wrapper), placeholder shell page.
- Remaining: WP1 to WP11 per docs/16-build-plan.md.
