'use strict';
// Run with: node --test   (Node 18+)
const test = require('node:test');
const assert = require('node:assert');
const { sign, JtiStore, verifyReceipt, AckGuard, ack } = require('./notify');
const http = require('http');

const SECRET = 'test-secret-0123456789abcdef-test-secret';
// The published test vectors (INTER-APP-NOTIFICATIONS.md section 14.8).
const R_PAYLOAD = `{"v":1,"typ":"receipt","aud":"quoteregister","iss":"captainstools","iat":1893455940,"exp":1893456000,"jti":"a1b2c3d4e5f60718","receipt":{"event_id":"3f2b8c1e-6a4d-4b7e-9c10-2d5e7a9b1c33","state":"read","by":{"id":"7","name":"Noah"},"at":"2029-12-31T23:59:10Z","via":"captainstools","read":1,"recipients":2}}`;
const R_TOKEN = `eyJ2IjoxLCJ0eXAiOiJyZWNlaXB0IiwiYXVkIjoicXVvdGVyZWdpc3RlciIsImlzcyI6ImNhcHRhaW5zdG9vbHMiLCJpYXQiOjE4OTM0NTU5NDAsImV4cCI6MTg5MzQ1NjAwMCwianRpIjoiYTFiMmMzZDRlNWY2MDcxOCIsInJlY2VpcHQiOnsiZXZlbnRfaWQiOiIzZjJiOGMxZS02YTRkLTRiN2UtOWMxMC0yZDVlN2E5YjFjMzMiLCJzdGF0ZSI6InJlYWQiLCJieSI6eyJpZCI6IjciLCJuYW1lIjoiTm9haCJ9LCJhdCI6IjIwMjktMTItMzFUMjM6NTk6MTBaIiwidmlhIjoiY2FwdGFpbnN0b29scyIsInJlYWQiOjEsInJlY2lwaWVudHMiOjJ9fQ.fcMLp29275mQzqDzy3wtcKMzFWq1QNXMy8UqSiMY898`;
const A_PAYLOAD = `{"v":1,"typ":"ack","aud":"captainstools","iss":"quoteregister","iat":1893455940,"exp":1893456000,"jti":"7e6d5c4b3a291807","ack":{"ref":{"kind":"quote","id":"Q-1042"},"by":{"id":"7"},"at":"2029-12-31T23:59:20Z"}}`;
const A_TOKEN = `eyJ2IjoxLCJ0eXAiOiJhY2siLCJhdWQiOiJjYXB0YWluc3Rvb2xzIiwiaXNzIjoicXVvdGVyZWdpc3RlciIsImlhdCI6MTg5MzQ1NTk0MCwiZXhwIjoxODkzNDU2MDAwLCJqdGkiOiI3ZTZkNWM0YjNhMjkxODA3IiwiYWNrIjp7InJlZiI6eyJraW5kIjoicXVvdGUiLCJpZCI6IlEtMTA0MiJ9LCJieSI6eyJpZCI6IjcifSwiYXQiOiIyMDI5LTEyLTMxVDIzOjU5OjIwWiJ9fQ.8LoaL4EM5sLpyJBxhwAKGrEtlsuvZplnouwn0uwVLSk`;

test('signatures match the published receipt and ack vectors', () => {
  assert.strictEqual(sign(SECRET, R_PAYLOAD), R_TOKEN);
  assert.strictEqual(sign(SECRET, A_PAYLOAD), A_TOKEN);
});

test('verifyReceipt accepts the vector and refuses every fault', () => {
  const now = 1893455950;
  const ok = verifyReceipt(SECRET, 'quoteregister', R_TOKEN, now, new JtiStore());
  assert.strictEqual(ok.receipt.event_id, '3f2b8c1e-6a4d-4b7e-9c10-2d5e7a9b1c33');
  assert.strictEqual(ok.receipt.by.id, '7');
  assert.ok(verifyReceipt('nope', 'quoteregister', R_TOKEN, now).error, 'wrong secret');
  assert.ok(verifyReceipt(SECRET, 'rackbuilder', R_TOKEN, now).error, 'wrong app');
  assert.ok(verifyReceipt(SECRET, 'quoteregister', R_TOKEN, 1893456100).error, 'expired');
  assert.ok(verifyReceipt(SECRET, 'quoteregister', R_TOKEN, 1893455000).error, 'too far ahead');
  assert.ok(verifyReceipt(SECRET, 'quoteregister', A_TOKEN, now).error, 'wrong typ');
  const jti = new JtiStore();
  assert.ok(verifyReceipt(SECRET, 'quoteregister', R_TOKEN, now, jti).receipt);
  assert.ok(verifyReceipt(SECRET, 'quoteregister', R_TOKEN, now, jti).error, 'replay');
});

test('AckGuard allows one ack per person per item per window', () => {
  const g = new AckGuard(3600);
  assert.ok(g.allow('7', 'quote', 'Q-1', 1000));
  assert.ok(!g.allow('7', 'quote', 'Q-1', 1060));
  assert.ok(g.allow('8', 'quote', 'Q-1', 1060) && g.allow('7', 'quote', 'Q-2', 1060) && g.allow('7', 'quote', 'Q-1', 5000));
});

test('ack posts a signed ack token to <url>/ack', async () => {
  let seen;
  const srv = http.createServer((req, res) => {
    let b = ''; req.on('data', (c) => (b += c)); req.on('end', () => {
      const tok = new URLSearchParams(b).get('t');
      const i = tok.lastIndexOf('.');
      const raw = Buffer.from(tok.slice(0, i), 'base64url').toString();
      seen = { path: req.url, ok: sign(SECRET, raw) === tok, p: JSON.parse(raw) };
      res.setHeader('Content-Type', 'application/json');
      res.end('{"ok":true,"status":"marked","marked":1,"events":["evt-12345678"]}');
    });
  }).listen(0);
  await new Promise((r) => srv.once('listening', r));
  const cfg = { url: `http://127.0.0.1:${srv.address().port}/api/v1/notify`, secret: SECRET, app: 'quoteregister' };
  const r = await ack(cfg, { ref: { kind: 'quote', id: 'Q-1042' }, byId: '7' });
  srv.close();
  assert.strictEqual(r.outcome, 'delivered');
  assert.deepStrictEqual(r.result.events, ['evt-12345678']);
  assert.strictEqual(seen.path, '/api/v1/notify/ack');
  assert.ok(seen.ok);
  assert.strictEqual(seen.p.typ, 'ack');
  assert.strictEqual(seen.p.aud, 'captainstools');
  assert.deepStrictEqual(seen.p.ack.ref, { kind: 'quote', id: 'Q-1042' });
});
