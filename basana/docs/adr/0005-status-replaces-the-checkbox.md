# Status replaces the done checkbox, with one global list

A Task has no checkbox. It has a Status chosen from a single global list that admins configure. Each Status has a name, a colour and a type (open, waiting or done), and a Task is complete exactly when its Status is of type done. The list is global, not per Project, because a Task can sit in several Projects. The Board groups by Section by default, with an option to group by Status. Moving a Task into a Section named "Done" does not change its Status; an Automation does that.

## Considered Options

- A checkbox plus a Section as status (Asana's model): familiar, but cannot express Waiting or Complicated and ties meaning to Section names.
- A status list per Project: rejected because a Task in two Projects would have two statuses.

## Consequences

Every "complete" rule, Gantt colour, Automation Trigger and report keys off the Status type, never the Status name, so statuses can be renamed freely.
