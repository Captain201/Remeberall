// Store: IndexedDB cache + bootstrap (NDJSON) + SSE stream + optimistic commands (docs/04).
import { toast } from './core.js';

export const S = { rev: 0, ents: {}, ready: false, online: navigator.onLine, me: null, stage: '', progress: 0, streamUp: false, serverUp: true, stale: false, schema: 2, stamp: 0 };
const ENTS = ['me', 'users', 'statuses', 'fields', 'settings', 'projects', 'sections', 'tasks', 'placements', 'project_notes', 'comments', 'attachments', 'linked_files', 'linked_threads', 'automations', 'snippets', 'library', 'templates', 'my_sections', 'my_slots', 'stars', 'saved_filters', 'prefs', 'dashboard', 'notifications', 'google', 'gcal', 'activity'];
for (const e of ENTS) S.ents[e] = new Map();
export const all = e => [...S.ents[e].values()];
export const get = (e, k) => S.ents[e].get(String(k));
export const me = () => S.me;
export const editor = () => S.me && !S.me.readonly;

// ---------- subscriptions (batched per frame) ----------
const subs = new Set(); let queued = false; const dirty = new Set();
export function subscribe(fn) { subs.add(fn); return () => subs.delete(fn); }
function notify(ents) { S.stamp++; ents && ents.forEach(e => dirty.add(e)); if (queued) return; queued = true; requestAnimationFrame(() => { queued = false; const d = new Set(dirty); dirty.clear(); subs.forEach(f => { try { f(d); } catch (e) { console.error(e); } }); }); }
export const touchStore = () => notify(['*']);

// ---------- IndexedDB ----------
let db = null;
const idb = (name) => new Promise((res, rej) => { const r = indexedDB.open(name, 1); r.onupgradeneeded = () => { r.result.createObjectStore('rows'); r.result.createObjectStore('meta'); }; r.onsuccess = () => res(r.result); r.onerror = () => rej(r.error); });
const kk = (e, k) => e + '\u0000' + k;
async function dbLoad() {
  if (!db) return false;
  return new Promise(res => {
    try {
      const tx = db.transaction(['rows', 'meta'], 'readonly'); const m = tx.objectStore('meta').get('meta');
      const rows = []; tx.objectStore('rows').openCursor().onsuccess = ev => { const c = ev.target.result; if (c) { rows.push([c.key, c.value]); c.continue(); } };
      tx.oncomplete = () => {
        const meta = m.result; if (!meta || meta.schema !== S.schema || !meta.rev || meta.cfg !== S.cfg) return res(false); // a changed server setting (Google switched on, a new version) means re-fetch, not trust the cache
        for (const [key, v] of rows) { const e = key.slice(0, key.indexOf('\u0000')); if (S.ents[e]) S.ents[e].set(String(v.id ?? key.slice(e.length + 1)), v); }
        S.rev = meta.rev; res(true);
      };
      tx.onerror = () => res(false);
    } catch { res(false); }
  });
}
function dbWrite(puts, dels, rev, wipe) {
  if (!db) return;
  try {
    const tx = db.transaction(['rows', 'meta'], 'readwrite'), rs = tx.objectStore('rows');
    if (wipe) rs.clear();
    for (const [e, rows] of Object.entries(puts || {})) for (const r of rows) rs.put(r, kk(e, r.id));
    for (const [e, keys] of Object.entries(dels || {})) for (const k of keys) rs.delete(kk(e, k));
    if (rev != null) tx.objectStore('meta').put({ rev, schema: S.schema, cfg: S.cfg, savedAt: Date.now() }, 'meta');
  } catch (e) { console.warn('cache write failed', e); }
}
export async function clearLocal() { if (db) { db.close(); db = null; } try { if (S.me) indexedDB.deleteDatabase('basana-' + S.me.uid); } catch { } }

// ---------- applying data ----------
const skipActivity = new Set(['activity']);
function applyDelta(d, persist = true) {
  const touched = new Set();
  for (const [e, rows] of Object.entries(d.put || {})) { if (!S.ents[e]) continue; for (const r of rows) { S.ents[e].set(String(r.id), r); } touched.add(e); if (e === 'me' && rows[0]) S.me = rows[0]; }
  for (const [e, keys] of Object.entries(d.del || {})) { if (!S.ents[e]) continue; for (const k of keys) S.ents[e].delete(String(k)); touched.add(e); }
  if (d.rev) S.rev = Math.max(S.rev, d.rev);
  if (persist) dbWrite(d.put, d.del, S.rev);
  dropOverlays(S.rev);
  notify(touched);
}

// ---------- bootstrap ----------
export async function bootstrap(onProgress) {
  const res = await fetch('/api/bootstrap', { headers: { 'X-Requested-With': 'basana' } });
  if (res.status === 401) { location.reload(); return; }
  if (!res.ok) throw new Error('Could not load your data (' + res.status + ')');
  const fresh = {}; for (const e of ENTS) fresh[e] = new Map();
  let meta = null, total = 0, got = 0;
  const reader = res.body.getReader(), dec = new TextDecoder(); let buf = '';
  const line = l => {
    if (!l.trim()) return; const o = JSON.parse(l);
    if (o.meta) { meta = o.meta; total = Object.values(o.meta.counts || {}).reduce((a, b) => a + b, 0) || 1; }
    else if (o.e) { const m = fresh[o.e]; if (m) for (const r of o.rows) m.set(String(r.id), r); got += o.rows.length; onProgress && onProgress(o.e, got / total); }
  };
  for (; ;) { const { value, done } = await reader.read(); if (done) break; buf += dec.decode(value, { stream: true }); let i; while ((i = buf.indexOf('\n')) >= 0) { line(buf.slice(0, i)); buf = buf.slice(i + 1); } }
  line(buf);
  if (!meta) throw new Error('Incomplete data from the server');
  S.ents = fresh; S.rev = meta.rev; S.me = [...fresh.me.values()][0] || meta.user;
  const puts = {}; for (const e of ENTS) puts[e] = [...fresh[e].values()];
  dbWrite(puts, null, S.rev, true);
  notify(['*']);
}

// ---------- server health, stale build, automation toasts ----------
// BUILD is the id of the web files this tab loaded (put in the page by the server). The server reports its own on
// every ping; when they differ an update was deployed, and this tab is stale.
export const BUILD = (document.querySelector('meta[name="basana-build"]') || {}).content || '';
let beat = Date.now(), probing = false, inflight = 0, srvStarted = 0;
export function beatNow() { beat = Date.now(); }
export function checkBuild(serverBuild, started) {
  if (started && srvStarted && started !== srvStarted) fetchDelta().catch(() => { }); // server restarted: catch up at once
  if (started) srvStarted = started;
  if (BUILD && serverBuild && serverBuild !== BUILD && !S.stale) { S.stale = true; notify(['*']); try { navigator.serviceWorker && navigator.serviceWorker.getRegistration().then(r => r && r.update()); } catch { } autoReload(); }
}
// Reload to the new build as soon as nothing would be lost: no dialog open, nothing half-typed, no command in flight.
export function autoReload() {
  const idle = () => !document.querySelector('.backdrop') && !inflight && !document.body.classList.contains('dragging') &&
    !(document.activeElement && /^(INPUT|TEXTAREA)$/.test(document.activeElement.tagName) && document.activeElement.value);
  const t = setInterval(() => { if (idle()) { clearInterval(t); location.reload(); } }, 4000);
}
export function startProbe() {
  if (probing) return; probing = true; let wait = 1500;
  const tick = async () => {
    try {
      const ctl = new AbortController(), to = setTimeout(() => ctl.abort(), 4000);
      const r = await fetch('/api/ping', { cache: 'no-store', signal: ctl.signal }); clearTimeout(to);
      if (r.ok) {
        const j = await r.json(); probing = false;
        if (j.auth === false) return location.reload(); // signed out while we were away
        beat = Date.now(); checkBuild(j.build, j.started);
        const was = !S.serverUp; S.serverUp = true;
        if (!es || es.readyState !== 1) openStream();
        fetchDelta().catch(() => { });
        if (was) { notify(['*']); toast('Back online', { kind: 'ok' }); }
        return;
      }
    } catch { }
    if (S.serverUp) { S.serverUp = false; S.streamUp = false; notify(['*']); }
    wait = Math.min(wait * 1.5, 10000); setTimeout(tick, wait);
  };
  setTimeout(tick, 0);
}
setInterval(() => { if (S.ready && !document.hidden && Date.now() - beat > 40000) startProbe(); }, 5000);
document.addEventListener('visibilitychange', () => { if (!document.hidden && S.ready) startProbe(); });

// ---------- stream ----------
let es = null, retryT = 0;
export function openStream() {
  if (es) es.close();
  es = new EventSource('/api/stream?since=' + S.rev);
  es.addEventListener('open', () => { S.streamUp = true; beat = Date.now(); notify(['*']); });
  es.addEventListener('ping', ev => { beat = Date.now(); try { const j = JSON.parse(ev.data); checkBuild(j.build, j.started); } catch { } });
  es.addEventListener('automation', ev => { try { window.dispatchEvent(new CustomEvent('basana:automation', { detail: JSON.parse(ev.data) })); } catch { } });
  es.addEventListener('delta', ev => { beat = Date.now(); try { applyDelta(JSON.parse(ev.data)); } catch (e) { console.error(e); } });
  es.addEventListener('resync', async ev => { try { await fetchDelta(); } catch { } });
  es.addEventListener('reset', async () => { es.close(); await wipeAndBoot(); });
  es.onerror = () => { S.streamUp = false; notify(['*']); startProbe(); };
}
export async function fetchDelta() {
  for (let i = 0; i < 20; i++) {
    let r; try { r = await fetch('/api/delta?since=' + S.rev); } catch (e) { startProbe(); throw e; } if (r.status === 401) return location.reload();
    if (r.status >= 502 && r.status <= 504) { startProbe(); throw new Error('server unavailable'); }
    const d = await r.json(); if (d.reset) return wipeAndBoot();
    applyDelta(d); if (!d.more) return;
  }
}
export async function wipeAndBoot() { dbWrite(null, null, null, true); await bootstrap(); openStream(); }
window.addEventListener('online', () => { S.online = true; notify(['*']); fetchDelta().catch(() => { }); });
window.addEventListener('offline', () => { S.online = false; notify(['*']); });
document.addEventListener('visibilitychange', () => { if (!document.hidden && S.ready) fetchDelta().catch(() => { }); });

// ---------- optimistic overlay ----------
const overlays = new Map(); // cid -> [{e,k,prev,cur}]
function optimistic(cid, ent, key, patch) {
  const m = S.ents[ent], prev = m.get(String(key)); if (!prev) return;
  const cur = typeof patch === 'function' ? patch(prev) : { ...prev, ...patch };
  m.set(String(key), cur);
  if (!overlays.has(cid)) overlays.set(cid, []); overlays.get(cid).push({ e: ent, k: String(key), prev, cur, rev: Infinity });
}
function rollback(cid) { for (const o of overlays.get(cid) || []) { if (S.ents[o.e].get(o.k) === o.cur) S.ents[o.e].set(o.k, o.prev); } overlays.delete(cid); notify(['*']); }
function dropOverlays(rev) { for (const [cid, list] of overlays) { if (list.every(o => o.rev <= rev)) overlays.delete(cid); } }

// ---------- undo ----------
// For a change a person has just made, work out the command(s) that put things back, from the state held *before* the change.
// Returns { msg, ops: [[op, args], ...] } or null when the change can't be reversed. Hard deletes (sections, comments,
// automations) are deliberately absent: the server removes them for good, so there is nothing to put back.
const placementOf = (id, pid) => all('placements').find(p => +p.task_id === +id && +p.project_id === +pid);
const UNDO = {
  'task.update': a => { const t = get('tasks', a.id); if (!t || !a.patch) return null; const back = {}; for (const k of Object.keys(a.patch)) back[k] = t[k] === undefined ? null : t[k]; return { msg: 'Task updated', ops: [['task.update', { id: a.id, patch: back }]] }; },
  'task.set_status': a => { const t = get('tasks', a.id); if (!t) return null; const s = get('statuses', a.status_id); return { msg: s && s.type === 'done' ? 'Task completed' : 'Status changed', ops: [['task.set_status', { id: a.id, status_id: t.status_id }]] }; },
  'task.assign': a => { const t = get('tasks', a.id); return t ? { msg: 'Assignee changed', ops: [['task.assign', { id: a.id, user_id: t.assignee_id || '' }]] } : null; },
  'task.set_field': a => { const t = get('tasks', a.id); if (!t) return null; const v = t.fields && t.fields[a.field_id]; return { msg: 'Field changed', ops: [['task.set_field', { id: a.id, field_id: a.field_id, value: v === undefined ? null : v }]] }; },
  'task.move': a => { const pl = placementOf(a.id, a.project_id); return pl && pl.section_id && +pl.section_id !== +a.section_id ? { msg: 'Task moved', ops: [['task.move', { id: a.id, project_id: a.project_id, section_id: pl.section_id }]] } : null; }, // a plain reorder in the same section has no toast
  'task.reparent': a => { const t = get('tasks', a.id); return t ? { msg: 'Task moved', ops: [['task.reparent', { id: a.id, parent_id: t.parent_id || 0 }]] } : null; },
  'task.place': a => placementOf(a.id, a.project_id) ? null : { msg: 'Task added to project', ops: [['task.unplace', { id: a.id, project_id: a.project_id }]] },
  'task.unplace': a => { const pl = placementOf(a.id, a.project_id); return pl ? { msg: 'Task removed from project', ops: [['task.place', { id: a.id, project_id: a.project_id, section_id: pl.section_id || undefined }]] } : null; },
  'task.add_dep': a => ({ msg: 'Dependency added', ops: [['task.remove_dep', { blocker_id: a.blocker_id, dependent_id: a.dependent_id }]] }),
  'task.remove_dep': a => ({ msg: 'Dependency removed', ops: [['task.add_dep', { blocker_id: a.blocker_id, dependent_id: a.dependent_id }]] }),
  'project.update': a => { const p = get('projects', a.id); if (!p || !a.patch) return null; const back = {}; for (const k of Object.keys(a.patch)) back[k] = p[k] === undefined ? null : p[k]; return { msg: 'Project updated', ops: [['project.update', { id: a.id, patch: back }]] }; },
  'project.archive': a => ({ msg: 'Project archived', ops: [['project.unarchive', { id: a.id }]] }),
  'project.unarchive': a => ({ msg: 'Project unarchived', ops: [['project.archive', { id: a.id }]] }),
  'project.delete': a => ({ msg: 'Project moved to Trash', ops: [['project.restore', { id: a.id }]] }),
  'automation.set_enabled': a => { const x = get('automations', a.id); return x ? { msg: a.enabled ? 'Automation switched on' : 'Automation switched off', ops: [['automation.set_enabled', { id: a.id, enabled: !!x.enabled }]] } : null; },
  'note.delete': a => ({ msg: 'Note deleted', ops: [['note.restore', { id: a.id }]] }),
  'note.update': a => { const n = get('project_notes', a.id); if (!n || !a.patch) return null; const back = {}; for (const k of Object.keys(a.patch)) back[k] = n[k]; return { msg: 'Note updated', ops: [['note.update', { id: a.id, patch: back }]] }; },
  'section.rename': a => { const s = get('sections', a.id); return s ? { msg: 'Section renamed', ops: [['section.rename', { id: a.id, name: s.name }]] } : null; },
  'task.bulk': a => {
    const ids = a.ids || [], ops = [];
    for (const id of ids) {
      if (a.op === 'task.delete') { ops.push(['task.restore', { id }]); continue; }
      const f = UNDO[a.op], r = f && f({ ...(a.args || {}), id }); if (!r) return null; ops.push(...r.ops);
    }
    return ops.length ? { msg: a.op === 'task.delete' ? ids.length + ' tasks moved to Trash' : ids.length + ' tasks updated', ops } : null;
  },
};
const UNDO_MS = 5000; // how long the Undo button stays on screen
async function runUndo(ops) { for (const [op, args] of ops) { const r = await cmd(op, args, { undo: false }); if (!r.ok) return; } }

// ---------- commands (serial queue) ----------
let q = Promise.resolve();
const uuid = () => (crypto.randomUUID ? crypto.randomUUID() : 'c' + Math.random().toString(16).slice(2) + Date.now().toString(16));
export function cmd(op, args = {}, o = {}) {
  const cid = uuid();
  if (!S.online) { toast("You're offline: changes can't be saved", { kind: 'error' }); return Promise.resolve({ ok: false, code: 'offline' }); }
  if (!S.serverUp) { toast("The server isn't reachable yet, so that wasn't saved. It will reconnect on its own.", { kind: 'error' }); return Promise.resolve({ ok: false, code: 'offline' }); }
  const undo = o.undo === false || o.quiet || !UNDO[op] ? null : (() => { try { return UNDO[op](args); } catch (e) { return null; } })(); // read the state before the optimistic overlay changes it
  if (o.opt) { try { o.opt(optimistic.bind(null, cid)); notify(['*']); } catch (e) { console.warn(e); } }
  const run = async () => {
    inflight++;
    try {
      const r = await fetch('/api/cmd', { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-Requested-With': 'basana' }, body: JSON.stringify({ cid, op, args }) });
      if (r.status === 401) { location.reload(); return { ok: false }; }
      if (r.status >= 502 && r.status <= 504) throw new Error('server unavailable');
      const j = await r.json().catch(() => ({ ok: false, code: 'internal', error: 'Something went wrong' }));
      if (j.ok) { for (const ov of overlays.get(cid) || []) ov.rev = j.rev || 0; dropOverlays(S.rev); if (j.rev && j.rev > S.rev) await fetchDelta().catch(() => { }); if (undo) toast(undo.msg, { undo: () => runUndo(undo.ops), ms: UNDO_MS }); return j; }
      rollback(cid);
      if (!o.quiet) { if (j.code === 'blocked' && o.onBlocked) o.onBlocked(j); else toast(j.error || 'Something went wrong', { kind: 'error' }); }
      return j;
    } catch (e) { rollback(cid); startProbe(); toast("Couldn't reach the server. Your change wasn't saved. Remeberall will reconnect on its own.", { kind: 'error' }); return { ok: false, code: 'network' }; }
    finally { inflight--; }
  };
  const p = q.then(run, run); q = p.catch(() => { }); return p;
}
export function cmds(ops, o = {}) {
  const body = { ops: ops.map(([op, args]) => ({ cid: uuid(), op, args })) };
  const run = async () => {
    const r = await fetch('/api/cmds', { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-Requested-With': 'basana' }, body: JSON.stringify(body) });
    const j = await r.json().catch(() => ({ ok: false, error: 'Something went wrong' }));
    if (!j.ok && !o.quiet) toast(j.error || 'Something went wrong', { kind: 'error' });
    return j;
  };
  const p = q.then(run, run); q = p.catch(() => { }); return p;
}
export async function getJSON(url) { const r = await fetch(url, { headers: { 'X-Requested-With': 'basana' } }); if (r.status === 401) { location.reload(); return null; } return r.ok ? r.json() : null; }

// ---------- init ----------
export async function init(onStage) {
  const r = await fetch('/api/me', { headers: { 'X-Requested-With': 'basana' } });
  if (r.status === 401) { location.reload(); return false; }
  const m = await r.json(); S.me = { ...m, id: 'me' }; S.cfg = m.cfg;
  fetch('/api/ping', { cache: 'no-store' }).then(r => r.json()).then(j => { S.version = j.version; checkBuild(j.build, j.started); notify(['*']); }).catch(() => { });
  const freshMe = () => { const mm = { ...(get('me', 'me') || {}), ...m, id: 'me' }; if (S.ents && S.ents.me) S.ents.me.set('me', mm); return mm; }; // /api/me is authoritative: a cached copy must not hide a new Admin grant
  try { db = await idb('basana-' + m.uid); } catch { db = null; }
  const cached = await dbLoad();
  if (cached) { S.me = freshMe(); S.ready = true; notify(['*']); }
  try {
    if (!cached) await bootstrap(onStage); else { fetchDelta().catch(() => { }); }
  } catch (e) { if (!cached) throw e; }
  S.ready = true; S.me = freshMe(); notify(['*']);
  openStream();
  return true;
}

// ---------- derived helpers ----------
export const user = id => id ? get('users', id) : null;
export const uname = id => (user(id) || {}).name || (id === 'system' ? 'Remeberall' : 'Someone');
export const status = id => get('statuses', id);
export const project = id => get('projects', id);
export const task = id => get('tasks', id);
export const settings = () => get('settings', 'settings') || {};
export const pref = (k, d) => { const r = get('prefs', k); return r && r.value != null ? r.value : d; };
export const isDone = t => { const s = status(t.status_id); return !!s && s.type === 'done'; };
export const defaultStatus = () => all('statuses').find(s => s.is_default) || all('statuses')[0];
export const doneStatus = () => all('statuses').filter(s => s.type === 'done' && !s.retired).sort((a, b) => a.pos - b.pos)[0];
export const activeStatuses = () => all('statuses').filter(s => !s.retired).sort((a, b) => a.pos - b.pos);
export const editors = () => all('users').filter(u => u.active && u.access !== 'viewer');
export const placementsOf = tid => all('placements').filter(p => +p.task_id === +tid);
export const projectTasks = pid => all('placements').filter(p => +p.project_id === +pid).map(p => ({ p, t: task(p.task_id) })).filter(x => x.t);
export const subtasksOf = id => all('tasks').filter(t => +t.parent_id === +id).sort((a, b) => a.pos - b.pos);
export const unreadCount = () => all('notifications').filter(n => !n.read_at).length;
export const canEditProject = p => !!p && editor() && (p.visibility === 'team' || p.role !== 'none');
export const isMember = p => !!p && editor() && (p.role === 'owner' || p.role === 'collab' || (S.me && S.me.admin));
export function personalTask(t) { return placementsOf(t.id).length === 0 && !t.parent_id; }
