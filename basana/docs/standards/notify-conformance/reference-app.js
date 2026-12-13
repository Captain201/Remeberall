#!/usr/bin/env node
// Minimal REFERENCE APP for the receipt side of INTER-APP-NOTIFICATIONS.md section 14.
//
// Purpose: shows how an app's POST /ct/receipt must behave, and lets the conformance script's
// -receipt-url checks be tried without a real app. In memory only: NOT production code.
//
//   SSO_SECRET=<secret> APP_ID=quoteregister KNOWN_EVENTS=3f2b8c1e-6a4d-4b7e-9c10-2d5e7a9b1c33 node reference-app.js
//   (PORT defaults to 3998; SSO_SECRET defaults to the published test secret)

const http = require('http');
const crypto = require('crypto');

const SECRET = process.env.SSO_SECRET || 'test-secret-0123456789abcdef-test-secret';
const APP_ID = process.env.APP_ID || 'quoteregister';
const PORT = Number(process.env.PORT || 3998);
const KNOWN = new Set((process.env.KNOWN_EVENTS || '').split(',').filter(Boolean));
const SKEW = 5;
const seenJti = new Map();
const reads = new Map(); // "eventId:userId" -> earliest ISO time

const b64uDecode = (s) => Buffer.from(String(s).replace(/=+$/, '').replace(/-/g, '+').replace(/_/g, '/'), 'base64');
const isObj = (v) => v && typeof v === 'object' && !Array.isArray(v);
const str = (v, min, max) => typeof v === 'string' && v.length >= min && v.length <= max;

function verify(t) {
  const i = t.lastIndexOf('.');
  if (i < 1) return null;
  const p = t.slice(0, i);
  const mac = crypto.createHmac('sha256', Buffer.from(SECRET)).update(p).digest();
  const got = b64uDecode(t.slice(i + 1));
  if (got.length !== mac.length || !crypto.timingSafeEqual(got, mac)) return null; // signature BEFORE parsing
  try { const o = JSON.parse(b64uDecode(p).toString('utf8')); return isObj(o) ? { payload: o, sig: t.slice(i + 1) } : null; } catch { return null; }
}

function reply(res, status, body) {
  const out = JSON.stringify(body);
  res.writeHead(status, { 'Content-Type': 'application/json', 'Content-Length': Buffer.byteLength(out) });
  res.end(out);
}

function handle(token, res) {
  const no = (why) => { console.log('401', why); reply(res, 401, { ok: false, error: 'unauthorised' }); };
  const v = verify(token);
  if (!v) return no('bad signature');
  const p = v.payload;
  if (p.typ !== 'receipt') return no('typ');
  const auds = Array.isArray(p.aud) ? p.aud : [p.aud];
  if (!auds.includes(APP_ID)) return no('aud');
  if (p.iss !== 'captainstools') return no('iss');
  const now = Math.floor(Date.now() / 1000);
  if (!Number.isInteger(p.exp) || now > p.exp + SKEW || p.exp > now + 600) return no('exp');
  for (const [k, e] of seenJti) if (e + SKEW < now) seenJti.delete(k);
  const jti = typeof p.jti === 'string' && p.jti ? p.jti : v.sig;
  if (seenJti.has(jti)) return no('replay');
  seenJti.set(jti, p.exp);

  const r = p.receipt;
  if (!isObj(r) || !str(r.event_id, 8, 64) || !isObj(r.by) || !str(r.by.id, 1, 64) || Number.isNaN(Date.parse(r.at))) {
    console.log('400 malformed'); return reply(res, 400, { ok: false, error: 'invalid_receipt' });
  }
  if (r.state !== 'read') { console.log('200 ignored state', r.state); return reply(res, 200, { ok: true, status: 'recorded' }); } // unknown states are ignored
  if (!KNOWN.has(r.event_id)) { console.log('200 unknown_event'); return reply(res, 200, { ok: true, status: 'unknown_event' }); }
  const key = `${r.event_id}:${r.by.id}`;
  if (reads.has(key)) { if (r.at < reads.get(key)) reads.set(key, r.at); console.log('200 duplicate'); return reply(res, 200, { ok: true, status: 'duplicate' }); }
  reads.set(key, r.at);
  console.log('200 recorded', r.event_id, 'read by', r.by.id);
  reply(res, 200, { ok: true, status: 'recorded' });
}

http.createServer((req, res) => {
  if (req.method !== 'POST' || req.url.split('?')[0] !== '/ct/receipt') return reply(res, 404, { ok: false, error: 'not_found' });
  const chunks = []; let size = 0; let tooBig = false;
  req.on('data', (c) => { size += c.length; if (size > 32768) tooBig = true; else chunks.push(c); });
  req.on('end', () => {
    if (tooBig) return reply(res, 413, { ok: false, error: 'too_large' });
    const raw = Buffer.concat(chunks).toString('utf8').trim();
    let token = raw;
    if (raw.startsWith('{')) { try { token = JSON.parse(raw).t; } catch { token = ''; } }
    else if (raw.startsWith('t=') || raw.includes('&t=')) token = new URLSearchParams(raw).get('t') || '';
    handle(String(token || ''), res);
  });
}).listen(PORT, () => console.log(`reference app for "${APP_ID}" on :${PORT}, known events: ${[...KNOWN].join(',') || '(none)'}`));
