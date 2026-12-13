# Google changes arrive by polling first, built so a webhook can nudge the same sync later

BAsana runs on the LAN and the app baseline says nothing is published to the internet, so it polls Google (Calendar sync tokens, Gmail history, Drive metadata) roughly every one to two minutes per connected User. Google's push channels were considered: Calendar and Drive only prove their origin with a secret channel token, Gmail needs a Cloud Pub/Sub subscription, channels expire (Gmail watches within 7 days) so polling would still be needed as a backstop, and no stable list of Google source addresses was found for the proxy to allow. The sync is written as jobs that a future webhook endpoint can trigger, so adding one later changes nothing else.

## Considered Options

- Webhooks in the first build: faster updates, but needs a public endpoint, which deviates from the baseline and needs the owner's explicit approval, plus Pub/Sub setup for Gmail.
- Polling only, with no path to webhooks: simpler, but rewrites the sync layer if instant updates are ever wanted.

## Consequences

Linked-thread replies and calendar changes can lag by a minute or two. Outbound internet access from the container to Google is required (inbound is not).
