# A Task is one record with a Placement in each Project, not synced copies

A Task can appear in several Projects. It is a single Task with one Placement per Project, each with its own Section and position. Fields, comments, Subtasks, Status and everything else are shared, so a change shows everywhere at once. A Task is visible to anyone who can see any Project it is in. Adding a Task from a Private project to a Team project warns that everyone will see its comments and details first. Subtasks follow their parent into every Project and can also be placed on their own.

## Considered Options

- Copies kept in sync: matches the "two-way sync" wording but needs conflict rules and doubles every comment and attachment.
- One Project per Task: simplest, but the owner wants the same work to appear on several Boards.

## Consequences

Visibility, notifications and permissions all go through the set of Placements, so every access check must consider all of a Task's Projects. Removing the last Placement of a Task turns it into a personal Task rather than deleting it.
