# Standards for Captain internal apps

> **Standards set version:** see `VERSION` · **Master copy:** `docs/standards/` in the **Captain's Tools** repository (`Captain201/captains-tools`)

Captain's Tools is the hub of the office's internal apps. People sign in there once, it records what the other apps tell it, and it decides who is told and how. This folder is the rulebook that keeps every app, and every change to Captain's Tools itself, consistent and safe.

## If you are building or changing an app, start here

1. Read this file, then the documents in the table that apply to you.
2. Put a copy of this whole folder into your repository at `docs/standards/` (section 3).
3. Build to the contracts. Run the test scripts. Do not invent your own way of signing in, sending notifications, or being run.

**If you are Claude Code working in an app repository:** read `docs/standards/README.md` and the documents it points to before you build anything that talks to Captain's Tools. Follow them. If a request from the owner conflicts with a rule here, say so and ask before proceeding. Do not edit the copy of these documents inside an app: changes go to the master (section 4).

## 1. What is in this folder

| File | Read it if you… | What it covers |
|---|---|---|
| `CAPTAINS-TOOLS-DEVELOPMENT-RULES.md` | change Captain's Tools itself | The non-negotiables, workflow, migrations, testing, releasing, rollback, working with Claude Code. |
| `APP-BASELINE.md` | build **any** app that works with Captain's Tools | Repository, settings and secrets, packaging, data and backups, health and version, logging, security, the new-app checklist. |
| `INTER-APP-NOTIFICATIONS.md` | build an app that should tell people something | The three levels (Low, Medium, High), the signed message, retries, what Captain's Tools does with it, the inter-app log, and (section 14) **read status sync**: read receipts back to the app and acks from it. **The universal readme for notifications.** |
| `INTER-APP-SSO.md` | build an app people sign into | Overview of the sign-in protocol, how it relates to notifications, notes, and the proposed deep-link extension. |
| `sso/` | build or run an SSO app | The client spec (the authority), the operations guide, and the original server brief. |
| `examples/go/`, `examples/node/` | write the sending side | Copy-and-paste senders with tests: signing, one attempt, outcome, backoff schedule, and for read status sync: verifying receipts, sending acks, status queries. |
| `notify-conformance/` | check an app, or a receiver | A Go script that checks signing, the sending behaviours, the ack and status endpoints, and an app's receipt endpoint, plus a reference receiver and a reference app to test against. |
| `prompts/` | use Claude Code to build either side | `captains-tools-notifications-receiver.md` (Prompts A to D, for Captain's Tools) and `app-notifications-sender.md` (two prompts, run in each app's repo: sending, then read status sync). Keep `prompts/` out of the apps' `docs/standards/` copies. |
| `VERSION` | check your copy is current | The version of this set. |

## 2. The shape of it (one page)

* **Sign-in:** people sign in to Captain's Tools only. Apps accept a short-lived signed token from it (`typ: login`) and keep no accounts. Signing out signs them out of every app (`typ: logout`).
* **Notifications:** an app sends a signed event (`typ: notify`) to Captain's Tools with a **level**. The app chooses the level; **Captain's Tools** chooses what each level does (default: Low = log; Medium = log + in-app list + desktop alert; High = also an email through n8n) and applies a per-app cap and rate limit. People cannot mute an app.
* **Read status sync:** when a notification is read, Captain's Tools tells the app (a signed `receipt`), and when someone opens the item in the app, the app tells Captain's Tools (a signed `ack`). Read never reverts. Optional per app.
* **Log:** every interaction between an app and Captain's Tools is recorded in one inter-app log.
* **One shared secret** (`SSO_SECRET`) signs every token type (`login`, `logout`, `notify`, `ack`, `status`, `receipt`). `typ` keeps them apart.
* **Rules for running apps** (containers, data, backups, versions, health) are in the baseline, so every app is looked after the same way.

## 3. Using these documents in an app

* Copy this **whole folder** into your app's repository as `docs/standards/`, including `VERSION`.
* Do not edit the copy. If you find a mistake or need something added, change the **master** in Captain's Tools (section 4), then copy again.
* If `docs/standards/VERSION` in your repository differs from the master's, your copy is out of date.
* Mention the standards version in your README, for example "Built to standards set 1.2".

## 4. Changing the standards

1. Make the change in the **master** (`docs/standards/` in the Captain's Tools repository), never in an app's copy.
2. Keep contracts **additive**: add optional fields; never rename, remove, retype or reinterpret one; new kinds get a new `typ`. A breaking change needs a new version number and a plan for moving every app, which the owner approves.
3. In the same change: update the document's changelog, the test vectors, `notify-conformance/` and the examples, and re-run them (`go run . -offline`, `go test`, and the live run against the reference receiver).
4. Bump `VERSION`, and tell the people who maintain the other apps to copy the new folder.

## 5. Precedence

When documents disagree: the **code that is running** and the **test vectors** are the truth; then `sso/SSO-CLIENT-SPEC.md` for sign-in; then `INTER-APP-NOTIFICATIONS.md` for notifications; then this set's other documents; then older notes. Fix the document that is wrong in the same change.

## 6. Glossary

| Term | Meaning |
|---|---|
| **App** or **tool** | An internal web app that works with Captain's Tools (Quote Register, Rack Builder, …). |
| **App id** | A short lowercase id such as `quoteregister`. Equals the app's `SSO_AUDIENCE`, and is sent as `iss` in notifications. |
| **Issuer** | Captain's Tools, as it makes sign-in tokens. |
| **Receiver** | Whatever checks a token: an app (for sign-in) or Captain's Tools (for notifications). |
| **Level** | `low`, `medium` or `high`: how important an event is, chosen by the sending app. |
| **Cap** | The highest level Captain's Tools allows an app to send. Set by an Admin. |
| **Event** | One thing that happened, sent as a notification. |

## 7. Status

As of **2026-11-11**:

* Sign-in (SSO): **live** in Captain's Tools. Protocol version 1.
* Notifications contract version 1: **defined and tested** (test vector, examples, conformance script, reference receiver). The prompts in `prompts/` build the receiving side in Captain's Tools. **Check what your running version contains** before assuming a feature exists.
* Read status sync (contract section 14, standards set 1.1 and 1.2): **defined and tested** (vectors, examples, conformance checks, reference receiver and reference app). Build it with Prompt D in Captain's Tools, then the read status prompt in each app.
* Deep links (`next`): **proposed**; build with Prompt C.
* Desktop alerts use Web Push, which needs HTTPS with a certificate the browser trusts, one Allow click per browser, and outbound internet access from the server to the browsers' push services.
* The conformance script and examples are written in **Go** and **Node** (standard library only). Add another language by porting `examples/` and checking it against the vector.

## 8. Changelog

| Standards set | Date | Change |
|---|---|---|
| 1.2 | 2026-11-11 | Clarified read status sync for apps with their own bell or inbox (`INTER-APP-NOTIFICATIONS.md` section 14.10), added conformance checks for ack by `event_id`, and a bell step in the app prompt. No token, field or endpoint changed. |
| 1.1 | 2026-11-11 | Added read status sync (`INTER-APP-NOTIFICATIONS.md` section 14): `receipt`, `ack` and `status` token types, test vectors, Go and Node examples, conformance checks, reference app, and prompts. Additive. Contract version stays 1. |
| 1.0 | 2026-11-09 | First issue: development rules, app baseline, notifications contract v1, SSO documents brought in unchanged with notes, examples, conformance script, reference receiver, receiver prompts. |
