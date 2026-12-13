# Project access is BAsana's own, layered under the Captain's Tools access level

Captain's Tools only tells BAsana whether a person is an `editor` or a `viewer` (INTER-APP-SSO). Everything finer is BAsana's: each Project is either a Team project (visible to every User) or a Private project (visible only to its Owner and Collaborators), and each Project has exactly one Owner, who alone can change Collaborators or transfer ownership. A User's Captain's Tools access level is always the ceiling: a `viewer` stays read-only in every Project, and nothing in a Project can grant more than the access level allows. All of this is enforced on the server, never only in the screens.

## Considered Options

- Everything visible to everyone with access to the app: simplest, but admin work includes sensitive items (staff, finance) that must not be seen by everyone.
- Asking Captain's Tools to model every Project's membership: would couple the two apps' internals and make Captain's Tools carry per-project data it does not own.
- Several Owners per Project, or editable roles per Collaborator: more flexible, but the owner chose one Owner and a single Collaborator kind to keep the rules easy to state and to test.

## Consequences

Users appear in BAsana only after their first sign-in (or via a staff list if Captain's Tools provides one). A Project whose Owner leaves needs a recovery rule, which is still to be decided.
