#!/usr/bin/env node
// Minimal REFERENCE RECEIVER for INTER-APP-NOTIFICATIONS.md (contract v1).
//
// Purpose: lets an app developer test a sender, and lets the conformance script
// run, without a Captain's Tools instance. It is NOT production code: it is in
// memory only, does no delivery, no rate limiting and no database. Captain's
// Tools' real receiver must follow the contract, not this file.
//
//   SSO_SECRET=<secret> MOCK_APPS="quoteregister=low,otherapp=high,pausedapp=off" node reference-receiver.js
//   (PORT defaults to 3999; SSO_SECRET defaults to the published test secret)
//
// The app list is id=cap, where cap is low, medium, high or off (notifications disabled).

const http = require('http');
const crypto = require('crypto');

const SECRET = process.env.SSO_SECRET || 'test-secret-0123456789abcdef-test-secret';
const PORT = Number(process.env.PORT || 3999);
const AUD = 'captainstools';
const LEVELS = ['low', 'medium', 'high'];
const APPS = Object.fromEntries((process.env.MOCK_APPS || 'quoteregister=low').split(',').map((s) => s.split('=')));
const MAX_BODY = 32 * 1024;
const SKEW = 5;

const seenJti = new Map(); // jti -> exp (seconds)
const seenEvents = new Map(); // "iss:eventId" -> response body
const events = new Map(); // "iss:eventId" -> { ref, inbox, recipients:Set, reads:Map(userId -> iso time) }  (read status sync, section 14)

const b64uDecode = (s) => Buffer.from(String(s).replace(/=+$/, '').replace(/-/g, '+').replace(/_/g, '/'), 'base64');

function verifyToken(t) {
  const i = t.lastIndexOf('.');
  if (i < 1) return null;
  const p = t.slice(0, i);
  const mac = crypto.createHmac('sha256', Buffer.from(SECRET)).update(p).digest();
  const got = b64uDecode(t.slice(i + 1));
  if (got.length !== mac.length || !crypto.timingSafeEqual(got, mac)) return null; // before parsing anything
  let payload;
  try { payload = JSON.parse(b64uDecode(p).toString('utf8')); } catch { return null; }
  if (!payload || typeof payload !== 'object' || Array.isArray(payload)) return null;
  return { payload, sig: t.slice(i + 1) };
}

const isObj = (v) => v && typeof v === 'object' && !Array.isArray(v);
const str = (v, min, max) => typeof v === 'string' && v.length >= min && v.length <= max;
// eslint-disable-next-line no-control-regex
const noControl = (v) => !/[\u0000-\u001f\u007f]/.test(v);

function validateEvent(ev) {
  if (!isObj(ev)) return 'event must be an object';
  if (typeof ev.id !== 'string' || !/^[A-Za-z0-9._-]{8,64}$/.test(ev.id)) return 'id';
  if (typeof ev.type !== 'string' || ev.type.length > 60 || !/^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)+$/.test(ev.type)) return 'type';
  if (!LEVELS.includes(ev.level)) return 'level';
  if (!str(ev.title, 1, 100) || !noControl(ev.title)) return 'title';
  if (ev.message !== undefined && (!str(ev.message, 0, 500))) return 'message';
  if (ev.link !== undefined) {
    if (!str(ev.link, 1, 500) || !ev.link.startsWith('/') || ev.link.startsWith('//') || ev.link.includes('\\') || !noControl(ev.link)) return 'link';
  }
  if (ev.at !== undefined) {
    const t = Date.parse(ev.at);
    if (typeof ev.at !== 'string' || Number.isNaN(t) || t > Date.now() + 5 * 60 * 1000) return 'at';
  }
  if (ev.to !== undefined) {
    if (!isObj(ev.to)) return 'to';
    if (ev.to.roles !== undefined && (!Array.isArray(ev.to.roles) || ev.to.roles.length > 20 || !ev.to.roles.every((r) => str(r, 1, 64)))) return 'to.roles';
    if (ev.to.users !== undefined && (!Array.isArray(ev.to.users) || ev.to.users.length > 50 || !ev.to.users.every((u) => str(u, 1, 64)))) return 'to.users';
  }
  if (ev.actor !== undefined && (!isObj(ev.actor) || !str(ev.actor.id, 1, 64) || (ev.actor.name !== undefined && !str(ev.actor.name, 0, 100)))) return 'actor';
  if (ev.ref !== undefined) {
    if (!isObj(ev.ref) || typeof ev.ref.kind !== 'string' || !/^[a-z][a-z0-9_]{0,29}$/.test(ev.ref.kind) || !str(ev.ref.id, 1, 64)) return 'ref';
    if (ev.ref.label !== undefined && !str(ev.ref.label, 0, 100)) return 'ref.label';
  }
  if (ev.meta !== undefined) {
    if (!isObj(ev.meta) || Object.keys(ev.meta).length > 10) return 'meta';
    for (const [k, v] of Object.entries(ev.meta)) {
      if (!/^[a-z][a-z0-9_]{0,29}$/.test(k)) return 'meta key';
      if (!(typeof v === 'boolean' || typeof v === 'number' || (typeof v === 'string' && v.length <= 100))) return 'meta value';
    }
  }
  return null;
}

function send(res, status, body, headers = {}) {
  const out = JSON.stringify(body);
  res.writeHead(status, { 'Content-Type': 'application/json', 'Content-Length': Buffer.byteLength(out), ...headers });
  res.end(out);
}

// Envelope checks shared by notify, ack and status (sections 5.1 and 14.2). Returns the payload or null (and has sent the 401).
function checkEnvelope(token, typ, res) {
  const unauthorised = (why) => { console.log('401', typ, why); send(res, 401, { ok: false, error: 'unauthorised' }); return null; };
  const v = verifyToken(token);
  if (!v) return unauthorised('bad signature');
  const p = v.payload;
  if (p.typ !== typ) return unauthorised('typ');
  const auds = Array.isArray(p.aud) ? p.aud : [p.aud];
  if (!auds.includes(AUD)) return unauthorised('aud');
  const now = Math.floor(Date.now() / 1000);
  if (!Number.isInteger(p.exp) || now > p.exp + SKEW || p.exp > now + 600) return unauthorised('exp');
  if (typeof p.iss !== 'string' || !(p.iss in APPS)) return unauthorised('iss');
  for (const [k, e] of seenJti) if (e + SKEW < now) seenJti.delete(k);
  const jti = typeof p.jti === 'string' && p.jti ? p.jti : v.sig;
  if (seenJti.has(jti)) return unauthorised('replay');
  seenJti.set(jti, p.exp);
  if (APPS[p.iss] === 'off') { console.log('403', p.iss, 'disabled'); send(res, 403, { ok: false, error: 'app_disabled' }); return null; }
  return p;
}

function handle(token, res) {
  const p = checkEnvelope(token, 'notify', res);
  if (!p) return;
  const cap = APPS[p.iss];
  const err = validateEvent(p.event);
  if (err) { console.log('400', p.iss, err); return send(res, 400, { ok: false, error: 'invalid_event', detail: err }); }
  const key = `${p.iss}:${p.event.id}`;
  if (seenEvents.has(key)) return send(res, 200, { ...seenEvents.get(key), status: 'duplicate' });
  const effective = LEVELS[Math.min(LEVELS.indexOf(p.event.level), LEVELS.indexOf(cap))];
  const body = { ok: true, status: 'accepted', id: p.event.id, effective_level: effective, downgraded: effective !== p.event.level };
  seenEvents.set(key, body);
  // Read status sync: Medium and High (after the cap) get an in-app entry for each named user. The real
  // Captain's Tools also resolves roles; this stand-in only knows user ids. No users named means "admin".
  const users = p.event.to && Array.isArray(p.event.to.users) && p.event.to.users.length ? p.event.to.users : ['admin'];
  events.set(key, { ref: p.event.ref || null, inbox: effective !== 'low', recipients: new Set(users), reads: new Map() });
  console.log('200', p.iss, p.event.type, p.event.level, '->', effective);
  send(res, 200, body);
}

// POST /api/v1/notify/ack (section 14.4)
function handleAck(token, res) {
  const p = checkEnvelope(token, 'ack', res);
  if (!p) return;
  const a = p.ack;
  const bad = (d) => { console.log('400 ack', d); send(res, 400, { ok: false, error: 'invalid_ack', detail: d }); };
  if (!isObj(a)) return bad('ack');
  if (!isObj(a.by) || !str(a.by.id, 1, 64)) return bad('by');
  const hasRef = a.ref !== undefined, hasEvent = a.event_id !== undefined;
  if (!hasRef && !hasEvent) return bad('ref or event_id');
  if (hasRef && (!isObj(a.ref) || !str(a.ref.kind, 1, 30) || !str(a.ref.id, 1, 64))) return bad('ref');
  if (hasEvent && !str(a.event_id, 8, 64)) return bad('event_id');
  const at = a.at !== undefined && !Number.isNaN(Date.parse(a.at)) ? a.at : new Date().toISOString();
  const marked = [];
  let anyRead = false;
  for (const [key, e] of events) {
    if (!key.startsWith(p.iss + ':') || !e.inbox || !e.recipients.has(a.by.id)) continue;
    const id = key.slice(p.iss.length + 1);
    const match = (hasEvent && a.event_id === id) || (hasRef && e.ref && e.ref.kind === a.ref.kind && e.ref.id === a.ref.id);
    if (!match) continue;
    if (e.reads.has(a.by.id)) { anyRead = true; continue; }
    e.reads.set(a.by.id, at); // one way: never back to unread
    marked.push(id);
  }
  const status = marked.length ? 'marked' : anyRead ? 'already_read' : 'not_found';
  console.log('200 ack', p.iss, status, marked.length);
  send(res, 200, { ok: true, status, marked: marked.length, events: marked });
}

// POST /api/v1/notify/status (section 14.5)
function handleStatus(token, res) {
  const p = checkEnvelope(token, 'status', res);
  if (!p) return;
  const ids = p.status && p.status.events;
  if (!Array.isArray(ids) || ids.length < 1 || ids.length > 100 || !ids.every((i) => str(i, 1, 64))) {
    console.log('400 status'); return send(res, 400, { ok: false, error: 'invalid_status', detail: 'events' });
  }
  const out = ids.map((id) => {
    const e = events.get(`${p.iss}:${id}`);
    if (!e) return { id, state: 'unknown' };
    if (!e.inbox) return { id, state: 'no_inbox' };
    const readers = [...e.reads].map(([uid, at]) => ({ id: uid, at }));
    return { id, state: readers.length ? 'read' : 'unread', recipients: e.recipients.size, read: readers.length, readers };
  });
  console.log('200 status', p.iss, ids.length);
  send(res, 200, { ok: true, events: out });
}

const ROUTES = { '/api/v1/notify': handle, '/api/v1/notify/ack': handleAck, '/api/v1/notify/status': handleStatus };

http.createServer((req, res) => {
  const route = ROUTES[req.url.split('?')[0]];
  if (req.method !== 'POST' || !route) return send(res, 404, { ok: false, error: 'not_found' });
  const chunks = [];
  let size = 0;
  let tooBig = false;
  req.on('data', (c) => { size += c.length; if (size > MAX_BODY) tooBig = true; else chunks.push(c); });
  req.on('end', () => {
    if (tooBig) return send(res, 413, { ok: false, error: 'too_large' });
    const raw = Buffer.concat(chunks).toString('utf8').trim();
    let token = raw;
    if (raw.startsWith('{')) { try { token = JSON.parse(raw).t; } catch { token = ''; } }
    else if (raw.startsWith('t=') || raw.includes('&t=')) token = new URLSearchParams(raw).get('t') || '';
    route(String(token || ''), res);
  });
}).listen(PORT, () => console.log(`reference receiver on :${PORT}, apps: ${JSON.stringify(APPS)}`));
