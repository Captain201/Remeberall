# BAsana

Captain's internal tool for running admin work as Projects and Tasks. It replaces Asana for the features the office actually uses, and sits beside Captain's Tools and the other internal apps as one consistent UI.

## Language

### People and access

**User**:
A person who has signed in to BAsana through Captain's Tools. Only Users can be assigned Tasks, mentioned, or made Owners and Collaborators.
_Avoid_: Member, account, staff, guest

**Captain's Tools**:
Captain's central staff tool. It owns sign-in and decides each person's overall access to BAsana (editor or viewer) and delivers BAsana's notifications. BAsana keeps no passwords.

**Access level**:
The overall `editor` or `viewer` setting Captain's Tools gives a User for BAsana. A viewer can read what they are allowed to see and change nothing, anywhere. It is the ceiling on everything a User can do; Projects can only narrow it, never widen it.
_Avoid_: Role, permission level

### Projects and Tasks

**Project**:
A named body of work with its own Sections, Tasks, an Owner and Collaborators. Shown in the Board, List or Gantt Layout.
_Avoid_: Board (that is a Layout), workspace, folder, job

**Team project**:
A Project every User can see.
_Avoid_: Public project, shared project

**Private project**:
A Project only its Owner and Collaborators can see.
_Avoid_: Hidden project, restricted project

**Owner**:
The one User who controls a Project's Collaborators and who its Owner is. Only the current Owner can add or remove Collaborators or hand ownership to another User.
_Avoid_: Admin, manager, creator

**Collaborator**:
A User, other than the Owner, whom the Owner has added to a Project.
_Avoid_: Member, participant, follower

**Layout**:
The way a Project's Tasks are shown: Board (Kanban), List or Gantt. The data is the same in every Layout.
_Avoid_: View, mode

**Section**:
A named group inside a Project, shown as a column on the Board and a heading in the List. Each Project has its own Sections, which can be renamed, added and reordered.
_Avoid_: Column, stage, bucket, lane

**Note**:
A titled piece of text kept with one Project, filed under a category (General, Variation, Client request, Builder request, Reminder, Decision), optionally pinned and with files attached. Used to track variations and what the builder or client asked for. Not a Task: it has no status or dates.
_Avoid_: Memo, log entry

**Task**:
One unit of work. A Task can belong to several Projects at once, or to none, and can contain other Tasks.
_Avoid_: Card, item, ticket, to-do

**Subtask**:
A Task nested under another Task. Nesting has no fixed limit.
_Avoid_: Child task, sub-item

**Status**:
The configurable state of a Task (for example Not started, Waiting, Complicated, Done). There is no separate checkbox: a Task is complete when its Status is Done.
_Avoid_: Checkbox, stage, state

**Dependency**:
A link saying one Task (the blocker) blocks another (the dependent). The dependent cannot be marked Done until every blocker is Done.
_Avoid_: Link, relation

**My Tasks**:
Each User's own special Board, with Sections only they see. It holds every Task assigned to them, from any Project, plus their personal Tasks that belong to no Project, and marks which is which (personal, team or assigned to me). A User can move any of their Tasks between their My Tasks Sections without changing the Task's Project Section.
_Avoid_: Inbox, personal project

**Placement**:
A Task's appearance in one Project, with its own Section and position there. A Task has one Placement for each Project it is in, and its Status, fields, Subtasks and comments are shared by all of them.
_Avoid_: Copy, link, membership

**Milestone**:
A Task flagged as a milestone: a point in time with no duration, shown as a diamond on the Gantt Layout.
_Avoid_: Deadline, checkpoint

**Task Collaborator**:
A User added to a single Task to help with it, without being its Assignee and without becoming a member of its Project. For a personal Task it is how someone other than the owner can work on it.
_Avoid_: Helper, Collaborator (that word is for Projects)

**Assignee**:
The one User responsible for a Task. A Task has at most one.
_Avoid_: Responsible, owner of a Task

**Personal task**:
A Task that belongs to no Project. Its owner is its Assignee, so handing it to someone else makes them the owner. It lives in My Tasks.
_Avoid_: Private task (that word is for Private projects)

**Follower**:
A User who is told about a Task's changes. The Assignee, anyone who comments and anyone mentioned follow automatically and can unfollow.
_Avoid_: Watcher, subscriber

**Status type**:
Whether a Status is open, waiting or done. Only done means the Task is complete. Rules and colours depend on the type, never the Status name.

### Automations

**Automation**:
A saved piece of behaviour of the form *when* Triggers happen, *if* Conditions hold, *do* Actions. One Automation can have several Triggers and several Conditions, combined with and / or.
_Avoid_: Rule, workflow, flow, macro

**Trigger**:
The "when" of an Automation: an event that starts it. Chosen from a built-in list that grows over time.
_Avoid_: Event (an event is what happened, a Trigger is what listens for it)

**Condition**:
The "if" of an Automation: a check that must hold for the Actions to run, combinable with and / or.
_Avoid_: Filter, rule

**Action**:
The "do" of an Automation: something BAsana carries out.
_Avoid_: Step, effect

**Snippet**:
A saved Trigger, Condition or Action kept in a shared library for reuse, showing who created it. Importing a Snippet copies it into the importing Automation, which then fully owns the copy; later edits to the Snippet never change it.
_Avoid_: Template (that word is for Projects), block, preset

**Template**:
A saved Project shape (Sections, Tasks with dates relative to the Project's start, fields and Automations) used to start new Projects.
_Avoid_: Snippet (that is for Automation parts), blueprint

**Library**:
The shared collection of whole Automations that Collaborators and Owners have published for others to copy into their own Projects.
_Avoid_: Marketplace, store

**Trash**:
Where deleted Tasks and Projects wait for 30 days before being removed for good. Anyone who could delete the item can restore it from Trash.
_Avoid_: Recycle bin, archive (archiving is separate and reversible without a time limit)

### Conversation and linked items

**Comment**:
Text written on a Task. It can @mention Users who can see the Task.
_Avoid_: Note, message, reply

**Mention**:
An @name in a Comment. It notifies that User and makes them a Follower.
_Avoid_: Tag, ping

**Timeline**:
A Task's single stream of Comments and changes ("X moved it to Waiting"), newest last.
_Avoid_: Activity, history

**Attachment**:
A file uploaded into BAsana and stored with a Task.
_Avoid_: Linked file

**Linked file**:
A Google Drive file picked onto a Task. BAsana keeps only its name, link and type; BAsana never changes who can open it in Drive.
_Avoid_: Attachment, Drive attachment

**Linked folder**:
The one existing Google Drive folder a Project can link for quick access. BAsana never creates folders.
_Avoid_: Project folder

**Linked email thread**:
A Gmail thread attached to a Task. BAsana keeps its subject, participants, message count, last-reply time and a short snippet per message up to date, and links to Gmail; it never copies full message bodies.
_Avoid_: Email attachment, forwarded email

### Home and admin

**Dashboard**:
Each User's home page, made of widgets (Tasks due, assigned to me, Projects they own, recent Mentions, a read-only Google Calendar) that they can show, hide and drag into order.
_Avoid_: Home, overview

**Admin**:
A User on BAsana's configured admin list. Admins manage Statuses, the field library and limits, look after storage and backups, and can reassign a Project whose Owner has left. An Admin gets no extra view of Private projects.
_Avoid_: Owner, manager

**Storage page**:
The Admin screen that shows how much space BAsana uses and lets Admins find and remove large or old Attachments.
_Avoid_: File manager
