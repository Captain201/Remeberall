# 09. Automations

> Home-Assistant style: **When** (triggers) → **If** (conditions) → **Do** (actions). Built-in, expandable, safe against loops. An Automation belongs to a Project. See ADR-0008 for the decisions. Terms are in `CONTEXT.md`.

## 1. Shape of an Automation

```json
{
  "name": "Notify owner when blocked task becomes unblocked",
  "enabled": true,
  "triggers":   [ {"type":"task.status_changed","params":{"to_type":"done"}} ],
  "conditions": {"op":"and","items":[
                   {"type":"task.has_assignee","params":{}},
                   {"op":"not","items":[{"type":"task.in_section","params":{"section_id":12}}]} ]},
  "actions":    [ {"type":"task.set_status","params":{"status_id":3}},
                  {"type":"notify.user","params":{"who":"task.assignee","message":"{task.title} is ready"}} ]
}
```

- `triggers`: list, **OR'd** (any one starts a run). At least one.
- `conditions`: `null` (always true) or a group `{op: and|or|not, items:[…]}` containing conditions or nested groups. Max nesting depth 3, max 30 conditions. `not` holds exactly one item.
- `actions`: ordered list, run in order. Max 20. If an action fails, the run stops there, is marked `failed`, and later actions do not run (earlier ones are **not** rolled back, but the run is one database transaction: see 5).

## 2. How it works at run time

1. A command commits and emits **domain events** (`task.created`, `task.status_changed`, …) after the transaction. (`events.go`.)
2. `autoengine.go` finds Automations in the affected Project(s) that are enabled and have a matching trigger, plus Automations triggered by the scheduler (date triggers).
3. For each match it evaluates conditions against the current state, then runs actions as a **single transaction** acting as actor `automation:<id>` (shown as "Automation: <name>" in the Timeline).
4. Action effects commit like any command, writing `changes` and producing their own domain events, which may trigger further Automations (chain, see 4).
5. A run record is written to `automation_runs` (result `ok`, `skipped` with reason such as "conditions not met", `failed` with reason, or `paused`).

Automations run **on the server** (ADR-0008), because they must act when nobody is online and across Users. The browser only edits definitions and shows history.

## 3. Registry (extensible)

The registry is one Go file (`autoreg.go`) listing every Trigger, Condition and Action as a struct:

```go
type Def struct {
    Type     string      // "task.status_changed"
    Label    string      // "Status changes"
    Category string      // "Task", "Date", "People", "Comments", "Files", "Project", "Notify"
    Params   []Param     // typed parameter schema used to build the form and validate
    Provides []string    // what a trigger puts in context: "task", "comment", "user", "section", "status"
    Needs    []string    // what a condition/action needs from context
    Run      func(...)   // for conditions and actions
}
type Param struct { Name, Label, Kind string; Required bool; Options []Option; Default any }
```

The registry is sent to the browser as JSON (`settings` entity `automation_registry`). The Automation editor is **generic**: it builds forms from `Params` (kinds: `status`, `section`, `user`, `user_or_ref`, `field`, `field_value`, `date_offset`, `text`, `text_template`, `number`, `bool`, `enum`, `project`, `automation`). Adding a new Trigger/Condition/Action later means adding one `Def` and its `Run`; no UI change is needed.

**Context model:** each run has a context holding the entities in play (`task`, `project`, `section`, `user` (the actor), `comment`, `from`/`to` for changes, `now`). Triggers **provide** context keys; conditions and actions **need** them. The validator rejects an Automation where an action or condition needs a key that **any** of its triggers does not provide (example: `comment.add` needs `task`, which every Task trigger provides; "when a Section is created" provides no Task, so it cannot feed "set status"). The UI greys out or flags impossible blocks with the reason.

**Text templates** use `{task.title}`, `{task.due}`, `{task.assignee}`, `{task.link}`, `{project.name}`, `{user.name}`, `{comment.text}`, `{status.name}`. Unknown tokens are a validation error.

**Reference params** (`user_or_ref`) accept a fixed User or a dynamic reference: `task.assignee`, `task.creator`, `project.owner`, `actor`, `comment.author`, `mentioned users`.

## 4. Safety: recursion and runaway prevention

1. **Chain id:** every run triggered by a user action starts a new chain; runs triggered by an Automation's own effects inherit the chain id and `depth + 1`.
2. **Depth limit:** `AUTOMATION_MAX_DEPTH` (default 5). A deeper trigger is skipped and logged `skipped: chain too deep`.
3. **No repeat in a chain:** an Automation never runs twice in the same chain (even if retriggered). Logged `skipped: already ran in this chain`.
4. **Self-trigger guard:** changes made by an Automation do not retrigger **that same** Automation (covered by 3, stated for clarity).
5. **Rate limit:** more than `AUTOMATION_RATE_PER_MIN` (default 30) runs of one Automation in a minute **auto-pauses** it: `enabled=false`, `paused_reason="Ran 31 times in a minute"`, run logged `paused`, and a notification `automation.paused` goes to the Automation's creator and the Project Owner. Re-enabling is manual (clears the reason).
6. **Failure pause:** an Automation that fails 5 runs in a row is paused with the last failure reason.
7. **Bulk guard:** a single trigger event that would run one Automation on more than 200 Tasks at once (for example a daily "overdue" check) runs them in batches of 50 over successive ticks.
8. **Validator at save:** rejects loops it can prove statically (an Automation whose action changes exactly what its own trigger watches **without** a condition that can become false, for example "when status changes to anything, set status"). It warns, does not block, for softer cases; the runtime guards are the real defence.
9. **Dry run:** `automation.test` evaluates conditions and lists the actions' effects without committing.

## 5. Transaction and ordering

One run is one SQLite transaction. Actions apply in order. Domain events caused by the actions are **collected** and dispatched after commit, preserving the chain id. If the transaction fails, nothing from that run is applied and the run is `failed` with the reason. Runs are processed from an in-memory queue by a single worker goroutine (FIFO), so order is deterministic. Runs are not lost on restart for user-triggered events within the same process; scheduler-based triggers are idempotent through `trigger_marks` and catch up on restart (6).

## 6. Scheduler

- Tick every minute. Jobs: date-based triggers, recurring Tasks next occurrence, Trash purge (daily), backups (nightly 02:00), changes pruning (daily), outbox retry (own loop), Google polling (own loop).
- **Date triggers** (due soon, overdue, due today, X days before/after due or start) evaluate once per day at `DUE_CHECK_TIME` (06:00 Brisbane) and also on start-up catch-up if the last evaluation day is behind. `trigger_marks(automation_id, task_id, kind, day)` ensures each (Automation, Task, kind, day) fires at most once.
- Time zone: all date logic uses `Australia/Brisbane` (`TZ`), dates compared as `YYYY-MM-DD` strings.
- "At a time of day" triggers (daily/weekly schedule) are in the catalogue as **Schedule** triggers and use the same mark mechanism.

## 7. Catalogue for v0.1.0

### 7.1 Triggers (When)

| Type | Label | Params | Provides |
|---|---|---|---|
| `task.created` | Task is created in this Project | `in_section?` | task |
| `task.added_to_project` | Task is added to this Project (placed) | `section?` | task |
| `task.moved_to_section` | Task moves to a Section | `section` | task, section |
| `task.status_changed` | Status changes | `from?`, `to?`, `to_type?` (open/waiting/done) | task, status |
| `task.completed` | Task is completed (Status becomes done type) | | task |
| `task.reopened` | Task is reopened | | task |
| `task.assigned` | Assignee changes | `to?` (user or "anyone"), `unassigned?` | task, user |
| `task.due_changed` | Due date changes | | task |
| `task.field_changed` | Custom field changes | `field`, `to?` | task |
| `task.unblocked` | All blockers of a Task become done | | task |
| `task.milestone_reached` | A milestone Task is completed | | task |
| `comment.added` | Comment is added | `by?`, `mentions?` | task, comment |
| `comment.mention` | Someone is @-mentioned | `user?` | task, comment, user |
| `file.linked` | A Drive file is linked | | task |
| `email.reply` | A reply arrives on a linked email thread | | task |
| `date.due_in` | Due date is N days away | `days` (0 = today) | task |
| `date.overdue` | Task becomes overdue | | task |
| `date.start_in` | Start date is N days away | `days` | task |
| `schedule.daily` / `schedule.weekly` | At a time | `time`, `weekdays?` | (no Task; runs "for each matching Task" via the For-each action) |

### 7.2 Conditions (If)

| Type | Label | Params |
|---|---|---|
| `task.status_is` | Status is / is of type | `status` or `type` |
| `task.in_section` | Task is in a Section | `section` |
| `task.assignee_is` | Assignee is | `user_or_ref` or "unassigned" |
| `task.has_assignee` | Has an Assignee | |
| `task.due_is` | Due date is | `before/after/on/none`, `date` or relative (`today`, `+N days`) |
| `task.overdue` | Is overdue | |
| `task.field_is` | Custom field is | `field`, `value` |
| `task.is_milestone` | Is a milestone | |
| `task.has_subtasks` | Has Subtasks (open/any) | |
| `task.is_subtask` | Is a Subtask | |
| `task.blocked` | Has open blockers | |
| `task.in_other_project` | Is also in another Project | |
| `task.has_files` / `has_thread` | Has files / linked emails | |
| `actor.is` | Triggered by | `user_or_ref` or "an Automation" / "a person" |
| `time.is` | Time window | weekdays and hours (Brisbane) |

### 7.3 Actions (Do)

| Type | Label | Params |
|---|---|---|
| `task.set_status` | Set Status | `status` |
| `task.assign` | Assign to | `user_or_ref` or "nobody" |
| `task.set_due` | Set Due date | `date` or relative (`today`, `+N days` from now/due/start) |
| `task.set_start` | Set Start date | same |
| `task.set_field` | Set custom field | `field`, `value` |
| `task.move_to_section` | Move to Section | `section` |
| `task.add_to_project` | Also place in Project | `project`, `section?` (creator must have rights in the target) |
| `task.remove_from_project` | Remove from Project | `project` |
| `task.create_subtask` | Create Subtask | `title` (template), `assignee?`, `due?`, `status?` |
| `task.create` | Create Task | `title` (template), `section`, `assignee?`, `due?` (Project only) |
| `task.complete_subtasks` | Complete all Subtasks | |
| `task.add_follower` | Add Follower | `user_or_ref` |
| `comment.add` | Add comment | `text` (template; may @-mention fixed Users) |
| `notify.user` | Notify | `who` (`user_or_ref` list), `message` (template), `level?` |
| `task.delete` | Move to Trash | (needs confirmation tick in the editor: "I understand") |
| `foreach.task` | For each Task matching… | `filter` (a Condition group), then nested actions (used with Schedule triggers). Max 200 Tasks per run, batched |
| `automation.enable` | Enable/disable an Automation | `automation`, `enabled` |
| `wait` | Wait N days/hours | **Deferred to v0.2** (registry entry present, hidden) |

Actions that touch another Project (add/remove placement, create in other Project) are checked **at save time** against the creator's rights in that Project and again at run time against the Automation **creator's** current rights (if the creator lost rights, the run is `failed: creator no longer permitted`, and the Automation is paused).

## 8. Snippets (templates of triggers, conditions, actions)

- A **Snippet** is a saved Trigger, Condition (single or group) or Action list, with a name and owner. Created by "Save as snippet" on any block in the editor.
- **Edit/delete** by the Snippet's owner or an Admin. The Snippets list shows owner.
- **Import** = **copy**, not link. After import the Automation owns an independent copy; editing a Snippet never changes Automations made from it, and vice versa. The owner of the imported copy is the importer.
- **References** (Sections, Statuses, Fields, Users) inside a Snippet or an imported Automation are **remapped by name** to the target Project; anything that does not map is left empty and flagged "Needs attention" in the editor, and the Automation **cannot be enabled** until resolved.
- **Library Automations** (whole Automations published for reuse) work the same: copy, remap, flag. Published by a Collaborator or Owner; shown with publisher; deleted by publisher or Admin.
- **Import from another Project:** list Automations of Projects the User can see and is a member of; copy with remap.
- Snippets and the Library are visible to all editors. They contain no Task data, only structure.

## 9. Editor behaviour

- When/If/Do cards with "Add" menus grouped by Category, search within the menu.
- Each block is a row with an inline parameter form, a drag handle (reorder actions and conditions), duplicate, remove, "Save as snippet".
- Conditions group builder: "All of / Any of / None of" with nested groups (up to 3 deep), animated expand.
- Live validation: red outline plus reason under the block; the Save button lists what is wrong.
- Preview sentence at the top in plain English: "When Status changes to Done, if Task has an Assignee, then add comment 'Nice' and notify the Owner."
- **Test on a Task** panel: choose a Task, see "would run / would skip because…" and the effects list.
- **Run history** (last 50): time, Task, trigger, result badge, reason, chain depth; click to open the Task.
- Paused Automations show a banner with the reason and a "Re-enable" button.
- Names unique per Project.
- Permissions: Collaborators and Owner of the Project may create/edit (06).

## 10. Notifications from Automations

`notify.user` creates a bell notification (type `automation.message`, level per the action, default medium) and a Captain's Tools event under the same settings as other notifications (11). Pausing sends `automation.paused` to creator and Owner. Automations never email directly.

## 11. Example Automations (ship as library seeds)

1. **When completed, notify the creator**: When Task completed → If actor is not the creator → Notify creator.
2. **Waiting too long**: Schedule daily → For each Task with Status "Waiting" and updated more than 7 days ago → Comment "Still waiting?" and Notify Assignee.
3. **Overdue escalation**: Task overdue → If has Assignee → Notify Assignee and Project Owner (high).
4. **New task triage**: Task created in Section "Inbox" → Assign to Project Owner and set Due +3 days.
5. **Unblocked ping**: Task unblocked → Notify Assignee, set Status "Not started".
6. **Move on start**: Status changes to "In progress" → Move to Section "Doing".

Seeds are inserted on first run into `library_automations` (with `created_by = system`), and always copied (never linked) per section 8.

## 11a. My automations (personal scope)

Automations with `project_id = 0` belong to one person (`created_by`) and cover tasks assigned to them plus personal tasks they own. They offer the same triggers, conditions and actions as project automations; the registry only varies wording (`personal_label`, `personal_sentence`) and a few params (`Param.Scope` = `project` or `personal`). Differences in meaning:

- **Section** means one of the owner's My Tasks sections (`my_sections`). A task with no `my_slots` row is in the owner's inbox section. Moving a task between My Tasks sections (drag or the "Move to one of my sections" action, both via `putMySlot`) emits `task.moved_to_section` with `ProjectID 0` and `slot_user`; only that person's My automations hear it.
- `task.add_to_project` takes an optional project to limit the trigger, and its section must belong to the chosen project.
- `foreach.task` covers tasks assigned to the owner and their personal tasks. `automation.enable` can only target the owner's own My automations.

## 12. Testing

Unit tests per Def; table tests for the validator; engine tests for chain depth, no-repeat, rate pause, failure pause, transaction atomicity, scheduler catch-up and idempotent marks; remap tests for imports. See [`15-testing.md`](15-testing.md).
