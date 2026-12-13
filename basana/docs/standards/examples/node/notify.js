'use strict';
// Sends notifications to Captain's Tools. Contract: INTER-APP-NOTIFICATIONS.md (v1).
// Node 18+, no dependencies. Copy this file into your app.
//
//   const { send, backoffSeconds } = require('./notify');
//   const cfg = { url: process.env.CT_NOTIFY_URL, secret: process.env.SSO_SECRET, app: process.env.SSO_AUDIENCE };
//   const r = await send(cfg, { id: eventId, type: 'quote.sent', level: 'high', title: 'Quote sent: Smith Street' });
//   // r.outcome is 'delivered', 'retry' or 'drop'
//
// send() makes ONE attempt. Keep events in a persistent queue (a table or a file, not memory) and call
// send() again, using backoffSeconds(), until the outcome is 'delivered' or 'drop'. Keep the same
// event.id on every retry. A fresh token is made for each attempt.

const crypto = require('crypto');

const b64u = (b) => Buffer.from(b).toString('base64url');

// base64url(payload) + "." + base64url(HMAC-SHA256(secret, base64url(payload))). The secret is literal text.
function sign(secret, payload) {
  const p = b64u(payload);
  return p + '.' + crypto.createHmac('sha256', Buffer.from(secret)).update(p).digest('base64url');
}

function mint({ secret, app }, event, nowSeconds = Math.floor(Date.now() / 1000)) {
  const payload = JSON.stringify({
    v: 1, typ: 'notify', aud: 'captainstools', iss: app,
    iat: nowSeconds, exp: nowSeconds + 60, jti: crypto.randomBytes(8).toString('hex'), event,
  });
  return sign(secret, payload);
}

async function send(cfg, event) {
  let res;
  try {
    res = await fetch(cfg.url, {
      method: 'POST',
      headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
      body: new URLSearchParams({ t: mint(cfg, event) }),
      signal: AbortSignal.timeout(5000),
    });
  } catch (err) {
    return { outcome: 'retry', status: 0, error: String(err) }; // Captain's Tools is down or unreachable
  }
  const status = res.status;
  await res.arrayBuffer().catch(() => {});
  if (status >= 200 && status < 300) return { outcome: 'delivered', status };
  // 400 and 413 mean the event itself is invalid: retrying cannot help. Log it loudly.
  if (status === 400 || status === 413) return { outcome: 'drop', status };
  // Network errors, 5xx, 429, 401 and 403: try again later. 401 and 403 are usually a
  // configuration problem (secret, app id, app not enabled) that someone will fix.
  return { outcome: 'retry', status };
}

const SCHEDULE = [5, 15, 60, 300, 900, 3600, 10800, 21600]; // seconds

// Seconds to wait before the next attempt (attempt counts from 1 for the first retry),
// or null once the event is more than 24 hours old and should be given up.
function backoffSeconds(attempt, ageSeconds) {
  if (ageSeconds > 24 * 3600) return null;
  return SCHEDULE[Math.min(Math.max(attempt, 1), SCHEDULE.length) - 1];
}

// ---- Read status sync: INTER-APP-NOTIFICATIONS.md section 14 -----------------------------------------
//
//   Receiving receipts (your app's POST /ct/receipt handler):
//     const jti = new JtiStore();
//     const r = verifyReceipt(secret, 'quoteregister', token, Date.now() / 1000, jti);
//     // r.error: reply 401 (refused) or 400 (malformed) with no detail. Otherwise record
//     // (r.receipt.event_id, r.receipt.by.id, r.receipt.at) idempotently and reply 200
//     // {"ok":true,"status":"recorded"|"duplicate"|"unknown_event"}.
//
//   Sending an ack (a signed-in person opened an item you sent a notification about):
//     const guard = new AckGuard(3600);
//     if (guard.allow(userId, 'quote', 'Q-1042', Date.now() / 1000)) {
//       // put it in your persistent queue, then in the background:
//       const a = await ack(cfg, { ref: { kind: 'quote', id: 'Q-1042' }, byId: userId });
//       // a.outcome as for send(); a.result.events lists the event ids now read
//     }
//
//   An app with its own bell acks by event id when someone reads a bell entry (section 14.10):
//     await ack(cfg, { eventId: bellEntry.eventId, byId: userId });
//   Send it once per person per event: keep your own record of which acks were answered.

class JtiStore {
  constructor() { this.seen = new Map(); }
  use(jti, exp, nowSeconds) { // false if already used
    for (const [k, e] of this.seen) if (e + 5 < nowSeconds) this.seen.delete(k);
    if (this.seen.has(jti)) return false;
    this.seen.set(jti, exp);
    return true;
  }
}

// Checks a receipt token like a sign-in token: signature first (constant time), then typ, aud (this app),
// iss (captainstools), exp (5 second skew, at most 600 seconds ahead) and single use.
function verifyReceipt(secret, app, token, nowSeconds, jti) {
  const refused = { error: 'refused' };
  const i = String(token).lastIndexOf('.');
  if (i < 1) return refused;
  const p = token.slice(0, i);
  const mac = crypto.createHmac('sha256', Buffer.from(secret)).update(p).digest();
  const got = Buffer.from(token.slice(i + 1), 'base64url');
  if (got.length !== mac.length || !crypto.timingSafeEqual(got, mac)) return refused;
  let e;
  try { e = JSON.parse(Buffer.from(p, 'base64url').toString('utf8')); } catch { return refused; }
  if (!e || e.typ !== 'receipt' || e.aud !== app || e.iss !== 'captainstools') return refused;
  if (!Number.isInteger(e.exp) || e.exp + 5 < nowSeconds || e.exp > nowSeconds + 600 || !e.jti) return refused;
  if (jti && !jti.use(e.jti, e.exp, nowSeconds)) return refused;
  const r = e.receipt;
  if (!r || typeof r.event_id !== 'string' || !r.event_id || !r.by || typeof r.by.id !== 'string' || !r.by.id) return { error: 'malformed' };
  return { receipt: r };
}

function mintBody({ secret, app }, typ, key, body, nowSeconds = Math.floor(Date.now() / 1000)) {
  return sign(secret, JSON.stringify({
    v: 1, typ, aud: 'captainstools', iss: app, iat: nowSeconds, exp: nowSeconds + 60,
    jti: crypto.randomBytes(8).toString('hex'), [key]: body,
  }));
}

async function postToken(url, token) {
  let res;
  try {
    res = await fetch(url, {
      method: 'POST',
      headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
      body: new URLSearchParams({ t: token }),
      signal: AbortSignal.timeout(5000),
    });
  } catch (err) {
    return { outcome: 'retry', status: 0, error: String(err) };
  }
  const status = res.status;
  let json = null;
  try { json = await res.json(); } catch { /* not JSON */ }
  if (status >= 200 && status < 300) return { outcome: 'delivered', status, result: json };
  if (status === 400 || status === 413) return { outcome: 'drop', status };
  return { outcome: 'retry', status };
}

// Tells Captain's Tools a person opened an item. byId is the sign-in token's "sub" from the VERIFIED session.
async function ack(cfg, { ref, eventId, byId, at }) {
  const body = { by: { id: byId } };
  if (ref) body.ref = { kind: ref.kind, id: ref.id };
  if (eventId) body.event_id = eventId;
  if (at) body.at = at;
  return postToken(cfg.url.replace(/\/+$/, '') + '/ack', mintBody(cfg, 'ack', 'ack', body));
}

// Asks what happened to up to 100 of your events. result.events[].state is read, unread, no_inbox or unknown.
async function status(cfg, ids) {
  return postToken(cfg.url.replace(/\/+$/, '') + '/status', mintBody(cfg, 'status', 'status', { events: ids }));
}

// At most one ack per person per item per window (the contract asks for one an hour).
class AckGuard {
  constructor(windowSeconds = 3600) { this.window = windowSeconds; this.last = new Map(); }
  allow(userId, kind, id, nowSeconds) {
    const k = `${userId}|${kind}|${id}`;
    const t = this.last.get(k);
    if (t !== undefined && nowSeconds - t < this.window) return false;
    this.last.set(k, nowSeconds);
    return true;
  }
}

module.exports = { sign, mint, send, backoffSeconds, JtiStore, verifyReceipt, ack, status, AckGuard };
