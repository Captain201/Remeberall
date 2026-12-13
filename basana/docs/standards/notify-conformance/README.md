# notify-conformance

Checks that an app signs and sends notifications the way `../INTER-APP-NOTIFICATIONS.md` (contract v1) says, and that a Captain's Tools receiver behaves to the same contract. Go 1.21 or newer, standard library only.

## 1. Signing self-test (no network, run this first)

```
go run . -offline
```

Expected: eight `PASS` lines (login, notify, receipt and ack vectors) and `OK: signing matches the test vectors.` If this fails, your HMAC or base64url is wrong. Fix it before testing anything else. The functions `signString` and `verify` in `main.go` are short and safe to copy.

## 2. Live checks

Against a Captain's Tools instance you can test against, with your app registered (Admin › Tools) and its **highest level left at `low`**:

```
export SSO_SECRET=<the shared secret>      # environment, not the command line
go run . -url http://<host>:3000/api/v1/notify -app <your app id> -cap low
```

(PowerShell: `$env:SSO_SECRET = "<secret>"`.)

* `-app` is your app id, the same as your `SSO_AUDIENCE`.
* `-cap` is the highest level an Admin has allowed your app (`low`, `medium` or `high`). The over-cap check only runs at `low`, so a test can never trigger a real desktop alert or email.
* Every test event has type `conformance.test`, level `low` and `meta.conformance = true`, so it only creates inter-app log entries. Tell an Admin before you run it, so they know the entries are tests.

It runs 21 sending checks: a valid event, a duplicate, unknown fields ignored, a replayed token, the wrong secret, an altered payload, the wrong `typ`, the wrong `aud`, an unregistered `iss`, an expired token, a token that lives too long, nine invalid events, and the level cap. It then runs 12 **read status sync** checks on the `/ack` and `/status` endpoints (section 14 of the contract): a log-only event has no read state, an unknown ref is not an error, missing fields are refused, wrong `typ`, `aud`, secret and replayed tokens are refused, and status reports `no_inbox` and `unknown` correctly. Exit code `0` means all passed, `1` means at least one failed, `2` means it could not run (missing settings or the server was unreachable).

### 2.1 Checking that an ack really marks a notification read

At cap `low` nothing is marked, because Low events have no in-app entry. To check the real behaviour, use a **test account** and an app whose cap is `medium` or `high`:

```
go run . -url http://<host>:3000/api/v1/notify -app <your app id> -cap medium -ack-user <test user's id>
```

This sends **two Medium events to that user** (a real in-app entry and desktop alert for them), acks it, acks again, acks as a person who was not notified, checks the status, and then repeats the marking by **event id** (the path an app's own bell uses). Seven more checks. Tell the test user, and an Admin, first.

## 2A. Checking an app's receipt endpoint (acting as Captain's Tools)

```
SSO_SECRET=<secret> go run . -receipt-url http://<app address>/ct/receipt -app <your app id> -receipt-event <an event id the app has sent>
```

It signs receipts the way Captain's Tools does and checks that your app: records a receipt for a known event, answers a repeat with `duplicate`, answers an unknown event with `200 unknown_event`, ignores an unknown `state`, refuses a malformed receipt with `400`, and refuses with `401` a wrong secret, wrong `typ`, wrong `aud`, wrong `iss`, an expired token, a token that lives too long, and a replayed token. Leave out `-receipt-event` to skip the two checks that need an event the app knows. Use a test event: the app will record a "read" by a made-up conformance user.

## 3. Without Captain's Tools: the reference receiver and the reference app

```
SSO_SECRET=<any secret> MOCK_APPS="quoteregister=low" node reference-receiver.js
```

It listens on port 3999 and implements the contract in memory. Use it to develop your sender, and to run the conformance script before a real instance exists. It is **testing code**, not production code: it delivers nothing, keeps nothing and does no rate limiting. `MOCK_APPS` is a comma-separated list of `app=cap`, where cap is `low`, `medium`, `high` or `off` (notifications disabled, which answers 403).

```
SSO_SECRET=<same secret> go run . -url http://localhost:3999/api/v1/notify -app quoteregister -cap low
```

The reference receiver also implements `/api/v1/notify/ack` and `/api/v1/notify/status` (in memory; it treats the users named in `to.users` as the recipients, with `admin` when none are named). To try the full ack check, run it with `MOCK_APPS="quoteregister=high"` and add `-cap high -ack-user 7`.

`reference-app.js` is the other side: a tiny app that implements `POST /ct/receipt` exactly as section 14.3 says. Read it to see what an app's handler must do, or run it to try `-receipt-url`:

```
SSO_SECRET=<same secret> APP_ID=quoteregister KNOWN_EVENTS=<event id> node reference-app.js        # port 3998
SSO_SECRET=<same secret> go run . -receipt-url http://localhost:3998/ct/receipt -app quoteregister -receipt-event <event id>
```

## 4. Keeping the contract honest

When the contract changes, update the vectors and checks here in the same change. A receiver or sender that passes this script is conforming. One that fails it is not, whatever its own tests say.
