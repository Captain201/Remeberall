# No native dialogs or new windows; only Google and Captain's Tools links open a new tab

BAsana is meant to feel like one continuous app, including as an installed phone app where a new window or a browser dialog breaks the flow. Every confirmation, prompt, picker, preview and form is an in-page modal, sheet, popover or panel built from the shared components; `alert`, `confirm`, `prompt`, `window.open` and native date and select popups are not used. Navigation is client-side routing in a single tab.

The one exception, chosen by the owner: links that leave for Google (opening a Drive file, a Gmail thread, Google Calendar) or Captain's Tools open in a new tab, because pulling someone out of BAsana into another site inside the same tab loses their place. Google's OAuth consent is a same-tab redirect that returns to BAsana, so the installed app does not strand the person on a Google page.

## Considered Options

- Strictly one tab with no exceptions: breaks the flow when opening a Drive file.
- Allowing new tabs for any link: lets the habit creep back in; the exception is limited to two named destinations.

## Consequences

A guard test scans the source for the forbidden calls and for `target="_blank"` outside the single link helper. Every state a native dialog would have covered (confirm delete, name prompt, errors) needs a shared component, so those components are built first (WP3).
