# 07. UI and UX

> One look, one set of components, one set of rules for every screen (the "unified" requirement). Match quote-register. When in doubt, open quote-register and copy its CSS classes and helpers (`h`, `fill`, `icon`, `toast`, `openDialog`, `confirmBox`, `debounce`), then rename.

## 1. Hard rules

1. **No native dialogs or windows.** Never `alert`, `confirm`, `prompt`, `window.open`, `target="_blank"` to BAsana pages, `beforeunload` prompts, native `<select>` popups for important controls (use the BAsana dropdown), or native date pickers (use the BAsana date picker). A guard test greps the source for these (15).
2. **Everything stays in one tab.** Exceptions only: links that leave for Google (open Drive file, open Gmail thread, Google sign-in consent) and for Captain's Tools. Those use `target="_blank" rel="noopener noreferrer"`. OAuth consent is a same-tab redirect, returning to `/?google=connected`.
3. **No full reload to see new data.** Data arrives on the stream. Navigation is client-side routing with `history.pushState`; every view is deep-linkable.
4. **Never block on the network for something already known.** Show cached data immediately; show progress for bootstrap only.
5. **Dark theme only**, matching quote-register.
6. **Every layer closes with Esc**, top layer first. Focus moves into a new layer and returns to the opener on close.
7. **Animations never delay input.** Motion is cosmetic and cancellable; the state changes instantly and the animation catches up.

## 2. Design tokens (from quote-register)

```css
:root{
  --bg:#161514; --bg-2:#1b1a18; --card:#211f1d; --card-2:#2a2825; --line:#34312d;
  --text:#f2efe9; --muted:#a39e95; --faint:#6f6b64;
  --green:#6fbf73; --green-ink:#10200f; --green-dim:rgba(111,191,115,.14);
  --amber:#e0a84a; --red:#e0605a; --blue:#6aa7e0; --violet:#a78be0;
  --radius:12px; --radius-sm:8px; --shadow:0 12px 40px rgba(0,0,0,.45);
  --font:'Inter',system-ui,sans-serif; --font-head:'Oswald','Inter',sans-serif;
  --ease:cubic-bezier(.2,.8,.2,1); --t-fast:120ms; --t:200ms; --t-slow:320ms;
}
```

The build session must copy the real values from quote-register's `style.css` and treat the above as the shape, not a substitute. Fonts (Inter, Oswald) are embedded as woff2 in `web/fonts` (no CDN; the image has no outbound font fetch and CSP forbids it).

Colour use: green is the one accent (primary buttons, focus, "Done"). Status colours come from the Status record. Amber and red are for due soon and overdue. Never invent new greys.

Typography: Inter 14 px body; Oswald uppercase tracked for page and column titles; 12 px for metadata; tabular numerals for dates and counts.

Spacing scale 4, 8, 12, 16, 24, 32. Radii as tokens. One elevation level for overlays.

## 3. Layout

### Desktop (≥ 1024 px)

```
┌───────────┬────────────────────────────────────────────────┐
│ Sidebar   │ Top bar: breadcrumb · layout tabs · search ⌘K · bell · avatar
│ 240 px    ├────────────────────────────────────────────────┤
│ Logo      │                                                │
│ Home      │  View (Board / List / Gantt / My Tasks / …)    │
│ My Tasks  │                                                │
│ Starred   │                                    ┌──────────┤
│ Projects  │                                    │ Task     │
│  Team     │                                    │ panel    │
│  Private  │                                    │ 560 px   │
│ Calendar  │                                    └──────────┤
│ Admin     │                                                │
└───────────┴────────────────────────────────────────────────┘
```

- Sidebar collapses to icons (preference, remembered). Projects are listed Starred first, then Team, then Private, each collapsible with animated height.
- The Task panel is a slide-over from the right over the view; the view stays interactive and scrolled. URL `?task=ID`.

### Tablet (640 to 1023)

Sidebar becomes an overlay drawer; Task panel 70 % width.

### Mobile (< 640)

- Bottom tab bar: Home, My Tasks, Projects, Search, More. 56 px, safe-area aware.
- Task opens as a **full-screen sheet** sliding up, with a drag handle to dismiss.
- Board shows one column at a time with scroll-snap and a column strip; long-press (300 ms) starts a drag.
- Gantt is read-only-first on mobile (pan and zoom; tap opens Task); editing dates is in the Task sheet.
- Tap targets 44 px minimum. No hover-only affordances.

## 4. Component library

Each component is one function in `web/js/ui/` that returns DOM via `h()`; styles live in `web/css/` under a matching section. Components are used everywhere; screens never hand-roll their own.

| Component | Notes |
|---|---|
| Button | primary (green), secondary, ghost, danger; loading state; icon-only variants with tooltip and aria-label |
| Input, Textarea | autosize; inline edit variant for titles (Enter saves, Esc cancels) |
| Dropdown / Select | popover menu, type-ahead, keyboard (arrows, Enter, Esc), used for Status, Assignee, fields |
| Person chip / picker | avatar (initials, colour from id hash), name, search by name; editors only for Assignee |
| Date picker | popover calendar, today, clear, keyboard entry; Brisbane week starting Monday; start and due range mode |
| Status pill | colour dot plus name; click opens the Status dropdown |
| Tag/field chip | Priority and custom fields |
| Modal / Dialog | centred, 520 px max; scale and fade in; focus trap; click outside closes unless dirty |
| Confirm box | `confirmBox({title, body, confirmLabel, danger})` returns a Promise; replaces `confirm()` |
| Prompt box | `promptBox({title, label, value})` returns a Promise; replaces `prompt()` |
| Slide-over | Task panel |
| Sheet | mobile full-screen layer |
| Popover / menu | anchored, flips to stay on screen; context menus (right-click or long-press) |
| Toast | bottom-centre; success, error; with Undo action (5 s) for deletes and moves |
| Banner | top; offline, read-only (viewer), Google broken, reconnecting |
| Progress bar | determinate (bootstrap), indeterminate (rare) |
| Empty state | icon, one line, one action |
| Skeleton | for lazy parts only (activity, Gantt first paint); never for cached data |
| Tabs, segmented control | Layout switcher |
| Avatar stack | Collaborators, Followers |
| Command palette | see 8 |
| Rich text | comments and description: small markdown subset (bold, italic, code, links, lists, @mentions); see 6 |
| Tooltip | 400 ms delay; never the only carrier of meaning |

Every list of rows uses **keyed rendering** (`fill(parent, items, keyFn, renderFn)`): existing nodes are reused and patched, new ones are inserted with an enter animation, removed ones play an exit animation then detach. Re-rendering a whole view on each change is forbidden (it kills animation and scroll position).

## 5. Motion

| Moment | Motion | Duration |
|---|---|---|
| Route change | content cross-fade 8 px rise | 200 ms |
| Modal open / close | scale .96 to 1 and fade; backdrop fade | 200 / 150 ms |
| Slide-over / sheet | translate from edge | 320 ms `--ease` |
| Card moved between columns/sections | FLIP (animate from old position) | 200 ms |
| Drag pickup | lift (scale 1.02, shadow), placeholder gap opens | 120 ms |
| Row inserted | height grow plus fade | 200 ms |
| Row removed | fade, height collapse | 160 ms |
| Status change to Done | check pop, row mutes | 240 ms |
| Collapse sections, sidebar groups | height auto animation (measure then animate) | 200 ms |
| Toast | rise and fade | 200 ms |
| Live remote change | soft green highlight pulse on the changed field or card | 800 ms |

`prefers-reduced-motion: reduce`: all of the above become instant or opacity-only (no transforms), highlight pulses become a static outline for 1 s. Animate only `transform` and `opacity` (plus `height` via the measured technique); never layout-thrashing properties in loops. Target 60 fps with 500 cards on screen.

## 6. Task panel

Opens over any view; URL `?task=ID`; deep link works from a Captain's Tools notification.

Top to bottom:
1. Title (inline edit), Status pill (click), Mark done button (green check) with blocked explanation.
2. Fields grid: Assignee, Due date (and Start), Projects (chips with Section; add to another Project), Collaborators, Followers, Priority and custom fields, Recurrence, Milestone toggle.
3. Description (rich text, autosaves on blur or 1 s idle).
4. Subtasks (tree, indent, add inline, drag to reorder, progress count), with "Mark all subtasks complete" offered when marking the parent done.
5. Dependencies: "Blocked by" and "Blocking" lists, add by search; blocked banner when open blockers exist.
6. Linked: Drive files (cards with icon and thumbnail, "Open" new tab, preview modal), Gmail threads (subject, participants, last reply, "Open in Gmail" new tab, sync state), Attachments (drag and drop, progress).
7. Timeline: Comments and activity interleaved by time, filter All / Comments. New comment box at the bottom (sticky) with @-mention popover, Enter to send (Shift+Enter newline; Ctrl/Cmd+Enter alt), draft kept per Task in memory.

Behaviours:
- All edits are optimistic via commands (04 section 9). A saved indicator ("Saved", subtle) appears; failures revert with a toast.
- Live updates patch in place; if the User is editing the same field, show the "changed by X: Keep mine / Use theirs" chip.
- @-mention popover lists Users who can see the Task, editors first. Mentioning someone who cannot see it offers "Add as Task Collaborator" if the author may.
- Viewers see everything with controls disabled and a muted "View only" chip in the top bar.

## 7. Views

Detailed specs are in [`08-layouts.md`](08-layouts.md): Board, List, Gantt, My Tasks, Home Dashboard, Calendar, Project overview and settings, Admin screens, Automations editor, Trash, Settings, Notifications.

## 8. Command palette and global search

- Opens with **Ctrl/Cmd+K** or `/` (when not typing). Overlay, 640 px, centred, 50 ms to first paint.
- Searches locally across: Projects, Tasks (title, description, field text), People, Statuses (to filter), Pages and Actions, Automations, Snippets. Fuzzy and prefix matching with recency and "mine" boosts, built on a prebuilt in-memory index updated on each delta. Budget: results under 50 ms at 15,000 Tasks.
- Scopes by prefix: `>` actions (New task, New project, Go to Dashboard, Toggle sidebar, Connect Google, Sign out), `@` People (opens a filtered list of their Tasks), `#` Projects, `!` overdue/mine filters (`!mine`, `!overdue`, `!today`).
- Enter opens; Ctrl/Cmd+Enter opens the Task panel without leaving the current view; arrows navigate; Esc closes. Results show an icon, title, Project and Status.
- Empty query shows recents and suggested actions.
- Searching comment text is included (comments are loaded up front).

## 9. Keyboard shortcuts

| Key | Action |
|---|---|
| `Ctrl/Cmd+K` or `/` | Command palette |
| `?` | Shortcut help overlay |
| `C` | New task (in the current Project or My Tasks) |
| `G` then `D` / `M` / `P` / `C` | Go to Dashboard / My Tasks / Projects list / Calendar |
| `B` `L` `T` (in a Project) | Board / List / Timeline (Gantt) |
| `Esc` | Close top layer, clear selection |
| `J` `K` or arrows | Move selection in list/board |
| `Enter` | Open selected Task |
| `Space` | Toggle Done on selected |
| `A` | Assign (opens picker) |
| `D` | Due date |
| `Ctrl/Cmd+Enter` | Send comment |
| `Ctrl/Cmd+Z` | Undo last move or delete (within 5 s toast window) |

Shortcuts are disabled while typing in an input. All have visible hints in menus and the help overlay.

## 10. Notifications UI

Bell with unread badge in the top bar; panel slides under it (popover on desktop, sheet on mobile). Entries show icon, message, Project and Task, time ("2 min ago"), unread dot; click opens the Task panel and marks read; "Mark all read". Settings has per-type levels. A toast appears for events that arrive while the app is open and are High or Medium. Read status syncs back to Captain's Tools (11).

## 11. Accessibility

- Semantic roles: `role="dialog"` with `aria-modal`, `role="menu"`, `aria-live="polite"` region for toasts and live updates.
- Full keyboard operation for drag and drop: focus a card, `Space` to pick up, arrows to move, `Space` to drop, `Esc` to cancel; announced via live region.
- Contrast: text on `--card` at least 4.5:1. Colour is never the only carrier of status (pill shows name).
- Focus ring: 2 px green outline with offset; never removed.
- Respect `prefers-reduced-motion` and the browser's zoom to 200 %.

## 12. Icons and images

- Icon set: the inline SVG `icon(name)` helper from quote-register (extend as needed). No icon fonts, no CDN.
- Brand: `logo-dark.png` (Remeberall wide logo, transparent) in the sidebar, loading screen and sign-in page; the anchor badge `icon-*.png` for the favicon, collapsed sidebar and installed app. See [`02-architecture.md`](02-architecture.md) assets table.
- Name is written exactly **BAsana** in all visible text, the manifest and the page title (`BAsana`).

## 13. States every view must handle

Loading (bootstrap progress), empty (no Projects yet, no Tasks), offline (banner, read-only), viewer (disabled controls), error (inline with retry), access lost (the Project disappears from cache: show "This Project is no longer available" and go Home), reconnecting stream (small dot in the top bar, not a banner unless over 10 s).

## 14. Copy style

Plain Australian English (organise, colour, "Mark done"). Short verbs on buttons ("Add task", "Save"). Errors say what happened and what to do. No exclamation marks except celebratory empties are avoided entirely. Dates `Tue 17 Nov`, with the year only when not the current year. Times 12-hour (`3:30 pm`) in Brisbane.
