// Entry: boot, shell, router, palette, shortcuts. docs/07, 08.
import { h, $, $$, clear, icon, avatar, menu, popover, openModal, toast, ago, layerCount, closeTop, debounce, esc, pushLayer, popLayer } from './core.js';
import * as St from './store.js';
import { S, all, get, cmd, subscribe, pref, editor } from './store.js';
import * as T from './tasks.js';
import * as L from './layouts.js';
import * as Panel from './panel.js';
import { aboutModal } from './about.js';
import * as home from './views/home.js';
import * as mytasks from './views/mytasks.js';
import * as projects from './views/projects.js';
import { newProjectModal } from './views/projects.js';
import * as project from './views/project.js';
import * as calendar from './views/calendar.js';
import * as inbox from './views/inbox.js';
import * as settings from './views/settings.js';
import * as trashView from './views/trash.js';
import * as myauto from './views/myautomations.js';
import * as admin from './views/admin.js';
import * as activity from './views/activity.js';
import * as companyTimeline from './views/timeline.js';

document.documentElement.dataset.app = 'basana';
const app = document.getElementById('app');
const ROUTES = [[/^\/(?:home)?$/, home], [/^\/my-tasks$/, mytasks], [/^\/projects$/, projects], [/^\/p\/(\d+)(?:\/([a-z]+))?$/, project], [/^\/calendar$/, calendar], [/^\/timeline$/, companyTimeline],[/^\/inbox$/, inbox], [/^\/activity$/, activity], [/^\/settings$/, settings], [/^\/trash$/, trashView], [/^\/automations$/, myauto], [/^\/admin(?:\/([a-z]+))?$/, admin]];
let route = null, params = [], viewEl = null, shellEl = null, side = null, topEl = null, miniSide = localStorage.getItem('basana.mini') === '1', pendingPaint = false, lastKey = '';

export function go(url, replace) { history[replace ? 'replaceState' : 'pushState']({}, '', url); onRoute(); }
window.basanaGo = go;
window.addEventListener('basana:sel', () => paintView(true));
window.addEventListener('popstate', onRoute);
window.addEventListener('basana:route', () => { Panel.sync(); paintShell(); });
document.addEventListener('click', e => {
  const a = e.target.closest && e.target.closest('a[href^="/"]'); if (!a || a.target === '_blank' || e.ctrlKey || e.metaKey || e.shiftKey || e.button) return;
  if (/^\/(files|api|google|sso|ct)\b/.test(a.getAttribute('href'))) return; e.preventDefault(); go(a.getAttribute('href'));
});

// ---------- boot ----------
function bootScreen(msg, pct, err) {
  clear(app).append(h('div.boot', h('img.boot-logo', { src: '/img/logo-dark.png', alt: 'Remeberall' }), h('div.bar', h('i', { style: { width: Math.round((pct || 0) * 100) + '%' } })), h('p.boot-note', msg),
    err ? h('button.btn.primary', { on: { click: () => location.reload() } }, 'Try again') : null));
}
async function boot() {
  app.className = '';
  bootScreen('Loading Remeberall…', 0.05);
  try {
    await St.init((e, p) => bootScreen('Loading ' + e.replace(/_/g, ' ') + '…', p));
  } catch (e) { return bootScreen(e.message || 'Remeberall could not load.', 0, true); }
  mount();
  const g = new URLSearchParams(location.search).get('google');
  if (g) { const u = new URL(location.href); u.searchParams.delete('google'); history.replaceState({}, '', u); toast(g === 'connected' ? 'Google connected' : "Couldn't connect Google. Check the settings and try again.", { kind: g === 'connected' ? 'info' : 'error' }); }
  if ('serviceWorker' in navigator) navigator.serviceWorker.register('/sw.js').catch(() => { });
}

function mount() {
  clear(app);
  shellEl = h('div.shell', { class: miniSide ? 'mini' : '' }); side = h('aside.side'); const main = h('div.main'); topEl = h('header.top'); viewEl = h('main.view#view', { tabindex: -1 });
  main.append(h('div#banners'), topEl, viewEl); shellEl.append(side, main); app.append(shellEl, h('nav.tabbar#tabbar'));
  subscribe(dirty => { paintShell(); if (dirty.has('*') || true) paintView(); Panel.refresh(); });
  onRoute();
}
function matchRoute() { const p = location.pathname.replace(/\/+$/, '') || '/'; for (const [re, mod] of ROUTES) { const m = p.match(re); if (m) return [mod, m.slice(1)]; } return [home, []]; }
function onRoute() {
  const [mod, p] = matchRoute(); const key = location.pathname;
  const changed = key !== lastKey; lastKey = key; route = mod; params = p;
  shellEl.classList.remove('open');
  // Moving to another page or layout starts with nothing selected; opening or closing a task panel (?task=) does not.
  if (changed) { L.clearSel(); T.setCur(null); paintView(true, true); }
  paintShell(); Panel.sync(); document.title = (route.title ? route.title(params) + ' · ' : '') + 'Remeberall';
}
// Only hold a repaint back while the person has typed something unsent; an empty focused box (quick-add) must not block updates.
function editingInView() { const a = document.activeElement; return !!(a && viewEl && viewEl.contains(a) && /^(INPUT|TEXTAREA)$/.test(a.tagName) && a.type !== 'checkbox' && a.value); }
function paintView(force, fresh) {
  if (!viewEl || !route) return;
  if (!force && (editingInView() || document.body.classList.contains('dragging'))) { if (!pendingPaint) { pendingPaint = true; document.addEventListener('focusout', () => setTimeout(() => { pendingPaint = false; paintView(); }, 80), { once: true }); } return; }
  const keep = fresh ? {} : captureScroll();
  const fk = !fresh && document.activeElement && viewEl.contains(document.activeElement) ? document.activeElement.dataset.fk : null;
  const fsel = fk && document.activeElement.selectionStart != null ? [document.activeElement.selectionStart, document.activeElement.selectionEnd] : null;
  const node = route.render(params, { go });
  clear(viewEl).append(node); T.markCur(); L.syncSel(viewEl);
  if (fk) { const n = viewEl.querySelector('[data-fk="' + CSS.escape(fk) + '"]'); if (n) { n.focus({ preventScroll: true }); if (fsel && n.setSelectionRange) try { n.setSelectionRange(fsel[0], fsel[1]); } catch (e) { } } } if (fresh) { viewEl.classList.remove('fade'); void viewEl.offsetWidth; viewEl.classList.add('fade'); viewEl.scrollTop = 0; }
  restoreScroll(keep);
}
function captureScroll() { const o = { '': [viewEl.scrollTop, viewEl.scrollLeft] }; $$('[data-keep]', viewEl).forEach(e => o[e.dataset.keep] = [e.scrollTop, e.scrollLeft]); return o; }
function restoreScroll(o) { if (o['']) { viewEl.scrollTop = o[''][0]; viewEl.scrollLeft = o[''][1]; } $$('[data-keep]', viewEl).forEach(e => { const v = o[e.dataset.keep]; if (v) { e.scrollTop = v[0]; e.scrollLeft = v[1]; } }); }

// ---------- shell ----------
const hs = () => ({ path: location.pathname });
function paintShell() {
  if (!side) return; const path = location.pathname;
  const unread = St.unreadCount(), me = S.me;
  const nav = (href, ic, label, extra) => h('a.nav', { href, class: (href === '/' ? path === '/' || path === '/home' : path === href || path.startsWith(href + '/')) ? 'on' : '', title: label }, icon(ic, 17), h('span.t', label), extra || null);
  const ps = all('projects').filter(p => !p.archived).sort((a, b) => a.name.localeCompare(b.name));
  const stars = new Set(all('stars').map(s => String(s.project_id)));
  const group = (key, label, list) => { if (!list.length) return null; const closed = pref('side_' + key, false); return h('div', h('button.grp', { on: { click: () => cmd('pref.set', { key: 'side_' + key, value: !closed }) } }, icon(closed ? 'right' : 'down', 12), h('span', label)), closed ? null : list.map(p => h('a.nav', { href: '/p/' + p.id, class: path.startsWith('/p/' + p.id) ? 'on' : '', title: p.name }, h('span.pdot', { style: { background: p.colour || '#6fbf73' } }), h('span.t', p.name), p.visibility === 'private' ? icon('lock', 12) : null))); };
  clear(side).append(
    h('div.logo', miniSide ? h('img.mark', { src: '/img/icon-64.png', alt: 'Remeberall', title: 'Remeberall' }) : h('div.brand', h('img.wide', { src: '/img/logo-dark.png', alt: 'Remeberall' }), h('span.app', 'Remeberall'))),
    h('nav', nav('/', 'home', 'Home'), nav('/my-tasks', 'tasks', 'My Tasks'), nav('/inbox', 'bell', 'Inbox', unread ? h('span.badge', unread > 99 ? '99+' : unread) : null), nav('/calendar', 'calendar', 'Calendar'), nav('/timeline', 'gantt', 'Timeline'), nav('/activity', 'clock', 'Activity'),
      nav('/projects', 'folder', 'All projects'),
      group('star', 'Starred', ps.filter(p => stars.has(String(p.id)))), group('priv', 'Private projects', ps.filter(p => p.visibility === 'private' && !stars.has(String(p.id)))), group('team', 'Team projects', ps.filter(p => p.visibility === 'team' && !stars.has(String(p.id))))),
    h('div.foot', h('button.nav.collapse', { title: miniSide ? 'Expand the sidebar' : 'Collapse the sidebar', 'aria-label': miniSide ? 'Expand sidebar' : 'Collapse sidebar', on: { click: toggleMini } }, icon('sidebar', 17), h('span.t', 'Collapse'))));
  paintTop(); paintBanners(); paintTabbar();
}
function toggleMini() { if (innerWidth < 1024) { shellEl.classList.toggle('open'); return; } miniSide = !miniSide; localStorage.setItem('basana.mini', miniSide ? '1' : '0'); shellEl.classList.toggle('mini', miniSide); paintShell(); }
function crumb() {
  const path = location.pathname;
  if (path.startsWith('/p/')) { const p = St.project(path.split('/')[2]); return p ? p.name : 'Project'; }
  return route && route.title ? route.title(params) : 'Remeberall';
}
function paintTop() {
  const me = S.me, unread = St.unreadCount();
  clear(topEl).append(h('button.ib', { 'aria-label': 'Menu', class: 'burger', style: { display: innerWidth < 1024 ? '' : 'none' }, on: { click: toggleMini } }, icon('menu')), h('div.crumb', h('span', crumb())), h('span.sp'),
    h('span.live', { class: S.serverUp && S.streamUp ? '' : 'down', title: !S.serverUp ? 'Server unreachable. Reconnecting automatically…' : S.streamUp ? 'Live: changes appear as they happen' : 'Reconnecting…' }),
    S.version ? h('button.ver', { title: 'Remeberall version, build details and server uptime', 'aria-label': 'About Remeberall', on: { click: () => aboutModal() } }, 'v' + S.version, S.stale ? h('span.dot', { title: 'Update available' }) : null) : null,
    h('button.search-btn', { 'aria-label': 'Search', on: { click: () => openPalette() } }, icon('search', 15), h('span', 'Search'), h('kbd', navigator.platform.includes('Mac') ? '⌘K' : 'Ctrl K')),
    editor() ? h('button.btn.secondary.sm', { title: 'Create a new project', on: { click: () => newProjectModal() } }, icon('folderplus', 14), h('span', 'Project')) : null,
    editor() ? h('button.btn.primary.sm', { title: 'Create a new task (shortcut: C)', on: { click: () => T.newTaskModal({ projectId: location.pathname.startsWith('/p/') ? +location.pathname.split('/')[2] : undefined }) } }, icon('plus', 14), h('span', 'Task')) : null,
    h('button.ib', { 'aria-label': 'Notifications', style: { position: 'relative' }, on: { click: e => bellPanel(e.currentTarget) } }, icon('bell'), unread ? h('span.badge', { style: { position: 'absolute', top: '0', right: '0', background: 'var(--red)', color: '#fff', borderRadius: '9px', fontSize: '10px', padding: '0 5px', lineHeight: '15px' } }, unread > 9 ? '9+' : unread) : null),
    h('button.ib', { 'aria-label': 'Account', on: { click: e => menu(e.currentTarget, [{ heading: me.name }, { label: 'Settings', icon: 'settings', onClick: () => go('/settings') }, { label: 'My automations', icon: 'bolt', onClick: () => go('/automations') }, { label: 'Trash', icon: 'trash', onClick: () => go('/trash') }, { label: 'Keyboard shortcuts', icon: 'info', hint: '?', onClick: help }, { label: 'About Remeberall', icon: 'info', onClick: () => aboutModal() }, ...(me.ct_url ? [{ label: 'Back to Captain’s Tools', icon: 'globe', onClick: () => { location.href = me.ct_url; } }] : []), ...(me.password_login ? [{ label: 'Sign out', icon: 'user', onClick: signOut }] : []), me.admin && { sep: true }, me.admin && { label: 'Admin', icon: 'shield', onClick: () => go('/admin') }], { align: 'right' }) } }, avatar({ id: me.uid, name: me.name }, 28)));
}
function paintBanners() {
  const b = $('#banners'); if (!b) return; clear(b); const g = get('google', 'google');
  if (!S.online) b.append(h('div.banner.off', icon('alert', 15), "You're offline. Remeberall is read-only until you reconnect."));
  else if (!S.serverUp) b.append(h('div.banner.off', icon('alert', 15), "Can't reach the Remeberall server. It will reconnect on its own; changes can't be saved until it does. ", h('button.btn.ghost.sm', { title: 'Try to reach the server now', on: { click: () => St.startProbe() } }, 'Retry now')));
  if (S.stale) b.append(h('div.banner.warn', icon('alert', 15), 'A new version of Remeberall is ready. This page will refresh as soon as you are not in the middle of something. ', h('button.btn.ghost.sm', { title: 'Reload now and load the new version', on: { click: () => location.reload() } }, 'Update now')));
  if (S.me.readonly) b.append(h('div.banner.ro', icon('lock', 15), 'You have view-only access.'));
  if (g && g.connected && g.state === 'broken') b.append(h('div.banner.warn', icon('alert', 15), 'Google needs to be reconnected. ', h('a', { href: '/settings' }, 'Open settings')));
}
function paintTabbar() {
  const tb = $('#tabbar'); if (!tb) return; const p = location.pathname;
  const b = (href, ic, l) => h('button', { class: (href === '/' ? p === '/' : p.startsWith(href)) ? 'on' : '', on: { click: () => go(href) } }, icon(ic, 20), l);
  clear(tb).append(b('/', 'home', 'Home'), b('/my-tasks', 'tasks', 'My Tasks'), b('/projects', 'folder', 'Projects'), h('button', { on: { click: () => openPalette() } }, icon('search', 20), 'Search'), h('button', { on: { click: e => menu(e.currentTarget, [{ label: 'Inbox', icon: 'bell', onClick: () => go('/inbox') }, { label: 'Calendar', icon: 'calendar', onClick: () => go('/calendar') }, { label: 'Settings', icon: 'settings', onClick: () => go('/settings') }, S.me.admin && { label: 'Admin', icon: 'settings', onClick: () => go('/admin') }]) } }, icon('more', 20), 'More'));
}
export function openNotification(n) {
  if (!n.read_at) cmd('notification.read', { ids: [n.id] }, { quiet: true });
  cmd('notification.opened', { id: n.id, kind: n.kind }, { quiet: true });
  if (n.link) { try { const u = new URL(n.link, location.origin); go(u.pathname + u.search); } catch { go(n.link); } } else if (n.task_id) T.openTask(n.task_id);
}
export function notifRow(n, close) {
  return h('div.notif', { class: n.read_at ? '' : 'un', tabindex: 0, role: 'button', on: { click: () => { close && close(); openNotification(n); }, keydown: e => { if (e.key === 'Enter') { close && close(); openNotification(n); } } } },
    h('div.m', h('div', n.message), h('div.hint', (n.project_id && St.project(n.project_id) ? St.project(n.project_id).name + ' · ' : '') + ago(n.at))), n.read_at ? null : h('span.dot', { style: { background: 'var(--green)' } }));
}
function bellPanel(anchor) {
  const list = all('notifications').sort((a, b) => b.id - a.id).slice(0, 20); let p;
  const body = h('div', { style: { width: 'min(380px,92vw)' } }, h('div.row', { style: { padding: '10px 12px' } }, h('strong.grow', 'Notifications'), h('button.btn.ghost.sm', { on: { click: () => cmd('notification.read', { all: true }) } }, 'Mark all read')),
    h('div', { style: { maxHeight: '60vh', overflow: 'auto' } }, list.length ? list.map(n => notifRow(n, () => p.close())) : h('div.empty', 'Nothing yet')), h('div.row', { style: { padding: '8px 12px' } }, h('a', { href: '/inbox', on: { click: () => p.close() } }, 'See all')));
  p = popover(anchor, body, { align: 'right' });
}

// ---------- palette ----------
const recents = () => { try { return JSON.parse(localStorage.getItem('basana.recent.' + S.me.uid) || '[]'); } catch { return []; } };
const addRecent = r => { try { const l = [r, ...recents().filter(x => x.k !== r.k)].slice(0, 8); localStorage.setItem('basana.recent.' + S.me.uid, JSON.stringify(l)); } catch { } };
function actions() {
  const a = [{ k: 'a:task', t: 'New task', ic: 'plus', run: () => T.newTaskModal({}) }, { k: 'a:project', t: 'New project', ic: 'folder', run: () => projects.newProjectModal() }, { k: 'a:home', t: 'Go to Home', ic: 'home', run: () => go('/') }, { k: 'a:my', t: 'Go to My Tasks', ic: 'tasks', run: () => go('/my-tasks') },
  { k: 'a:cal', t: 'Go to Calendar', ic: 'calendar', run: () => go('/calendar') }, { k: 'a:inbox', t: 'Go to Inbox', ic: 'bell', run: () => go('/inbox') }, { k: 'a:tl', t: 'Go to Timeline', ic: 'gantt', run: () => go('/timeline') }, { k: 'a:act', t: 'Go to Activity', ic: 'clock', run: () => go('/activity') }, { k: 'a:set', t: 'Open Settings', ic: 'settings', run: () => go('/settings') }, { k: 'a:side', t: 'Toggle sidebar', ic: 'menu', run: toggleMini }, { k: 'a:help', t: 'Keyboard shortcuts', ic: 'info', run: help }];
  if (S.me.admin) a.push({ k: 'a:admin', t: 'Open Admin', ic: 'settings', run: () => go('/admin') });
  const g = get('google', 'google'); if (g && g.enabled && !g.connected) a.push({ k: 'a:google', t: 'Connect Google', ic: 'globe', run: () => { location.href = '/google/connect'; } });
  return a;
}
function search(q) {
  const raw = q.trim(); let scope = ''; if (/^[>@#!]/.test(raw)) scope = raw[0]; const s = (scope ? raw.slice(1) : raw).trim().toLowerCase();
  const m = str => { str = String(str || '').toLowerCase(); if (!s) return 1; if (str.startsWith(s)) return 3; if (str.includes(s)) return 2; let i = 0; for (const c of str) if (c === s[i]) i++; return i === s.length ? 0.5 : 0; };
  const out = [];
  if (!scope || scope === '>') actions().forEach(a => { const sc = m(a.t); if (sc && (scope === '>' || s)) out.push({ ...a, sc: sc + (scope === '>' ? 2 : 0) }); });
  if (!scope || scope === '#') all('projects').filter(p => !p.archived).forEach(p => { const sc = m(p.name); if (sc) out.push({ k: 'p:' + p.id, t: p.name, ic: 'folder', sub: p.visibility === 'private' ? 'Private project' : 'Project', sc: sc + 1, run: () => go('/p/' + p.id) }); });
  if (!scope || scope === '@') all('users').filter(u => u.active).forEach(u => { const sc = m(u.name); if (sc && (scope === '@' || s)) out.push({ k: 'u:' + u.id, t: u.name, ic: 'user', sub: 'Person', sc, run: () => go('/my-tasks?user=' + u.id) }); });
  if (!scope || scope === '!') {
    const t0 = T.parseQuick ? null : null; const today = new Date().toISOString().slice(0, 10);
    if (scope === '!' || /^(overdue|mine)/.test(s)) { [['!overdue', 'My overdue tasks', '/my-tasks?f=overdue'], ['!mine', 'My open tasks', '/my-tasks']].forEach(([k, t, u]) => { if (!s || k.slice(1).startsWith(s)) out.push({ k, t, ic: 'flag', sc: 3, run: () => go(u) }); }); }
  }
  if (!scope || scope === '') all('tasks').forEach(t => { if (!s) return; const sc = Math.max(m(t.title), (t.description || '').toLowerCase().includes(s) ? .6 : 0); if (sc) { const pr = St.project((T.plcOf(t.id)[0] || {}).project_id); out.push({ k: 't:' + t.id, t: t.title, ic: St.isDone(t) ? 'check' : 'tasks', sub: (pr ? pr.name + ' · ' : '') + ((St.status(t.status_id) || {}).name || ''), sc: sc + (t.assignee_id === S.me.uid ? .3 : 0), run: o => T.openTask(t.id) }); } });
  if (!scope && s.length > 2) all('comments').forEach(c => { if (c.body.toLowerCase().includes(s)) { const t = St.task(c.task_id); if (t) out.push({ k: 'c:' + c.id, t: c.body.slice(0, 80), ic: 'mail', sub: 'Comment on ' + t.title, sc: .4, run: () => T.openTask(t.id) }); } });
  all('automations').forEach(a => { if ((!scope || scope === '>') && s && m(a.name)) out.push({ k: 'au:' + a.id, t: a.name, ic: 'bolt', sub: 'Automation', sc: .5, run: () => go('/p/' + a.project_id + '/automations') }); });
  out.sort((x, y) => y.sc - x.sc); return out.slice(0, 40);
}
export function openPalette(prefill = '') {
  if ($('.pal')) return; let act = 0, shown = [];
  const inp = h('input', { placeholder: 'Search tasks, projects, people. > actions, @ people, # projects', 'aria-label': 'Search', value: prefill }), res = h('div.res');
  const draw = () => { const q = inp.value; shown = q.trim() ? search(q) : [...recents().map(r => ({ ...r, sub: 'Recent', run: () => { const a = actions().find(x => x.k === r.k); if (a) a.run(); else if (r.k.startsWith('t:')) T.openTask(+r.k.slice(2)); else if (r.k.startsWith('p:')) go('/p/' + r.k.slice(2)); } })), ...actions().slice(0, 6)];
    if (act >= shown.length) act = 0; clear(res); shown.forEach((r, i) => res.append(h('button.mi', { class: i === act ? 'act' : '', on: { click: () => choose(r), mousemove: () => { act = i; hi(); } } }, icon(r.ic || 'search', 15), h('span.ml', r.t), r.sub ? h('small', r.sub) : null))); if (!shown.length) res.append(h('div.mh', 'Nothing found')); };
  const hi = () => $$('.mi', res).forEach((b, i) => b.classList.toggle('act', i === act));
  const choose = (r, noClose) => { addRecent({ k: r.k, t: r.t, ic: r.ic }); if (!noClose) L.close(); setTimeout(() => r.run(), 0); };
  const back = h('div.backdrop.pal'); const dlg = h('div.modal', { role: 'dialog', 'aria-modal': 'true', 'aria-label': 'Search' }, inp, res); back.append(dlg); document.body.append(back);
  const L = pushLayer({ close() { back.classList.add('out'); setTimeout(() => back.remove(), 150); popLayer(L); } });
  back.addEventListener('pointerdown', e => { if (e.target === back) L.close(); });
  inp.addEventListener('input', () => { act = 0; draw(); });
  inp.addEventListener('keydown', e => {
    if (e.key === 'ArrowDown') { e.preventDefault(); act = Math.min(shown.length - 1, act + 1); hi(); res.children[act] && res.children[act].scrollIntoView({ block: 'nearest' }); } else if (e.key === 'ArrowUp') { e.preventDefault(); act = Math.max(0, act - 1); hi(); res.children[act] && res.children[act].scrollIntoView({ block: 'nearest' }); }
    else if (e.key === 'Enter' && shown[act]) { e.preventDefault(); const r = shown[act]; if ((e.ctrlKey || e.metaKey) && r.k.startsWith('t:')) { L.close(); T.openTask(+r.k.slice(2)); } else choose(r); }
  });
  requestAnimationFrame(() => { back.classList.add('in'); inp.focus(); }); draw();
}

// ---------- shortcuts ----------
const SHORTCUTS = [['Ctrl/Cmd+K  or  /', 'Search and commands'], ['?', 'This help'], ['C', 'New task (editors)'], ['G then D / M / P / C / T / A', 'Go to Home / My Tasks / Projects / Calendar / Timeline / Activity'], ['B / L / T', 'Board / List / Timeline (inside a project)'], ['J / K  or  ↓ / ↑', 'Move the selection through the tasks on screen'], ['Enter', 'Open the selected task'], ['Space', 'Mark the selected task done / not done (editors)'], ['A', 'Assign the selected task (editors)'], ['D', 'Set the due date of the selected task (editors)'], ['Esc', 'Close the top dialog, menu or task panel; otherwise clear the selection'], ['Ctrl/Cmd+click', 'Add or remove a task from a multi-selection (editors)'], ['Shift+click', 'Select every task from the last one you clicked to this one (editors)'], ['@ then ↑ ↓ Enter', 'In a comment: pick someone to mention (Tab also picks)'], ['Shift+Enter  or  Ctrl/Cmd+Enter', 'In a comment: post it (Enter alone adds a new line)']];
// Sign out ends the session on the server, then removes this browser's copy of the data (IndexedDB) and the
// cached app shell, so nothing readable is left on a shared or lost phone.
async function signOut() {
  try { await fetch('/logout', { method: 'POST', headers: { 'X-Requested-With': 'basana' } }); } catch { }
  try { await St.clearLocal(); } catch { }
  try { const ks = await caches.keys(); await Promise.all(ks.filter(k => k.startsWith('basana-')).map(k => caches.delete(k))); } catch { }
  location.href = '/';
}
function help() { openModal({ title: 'Keyboard shortcuts', body: h('table.t', SHORTCUTS.map(([k, d]) => h('tr', h('td', h('code', k)), h('td', d)))), actions: [{ label: 'Close' }] }); }
let gPending = 0;
const selId = () => T.cur.id;
const visibleCards = () => $$('[data-tid]', viewEl).filter(e => e.offsetParent !== null && !e.closest('.panel'));
function select(dir) { L.setAnchor(null); if (L.selection().size) { L.clearSel(); window.dispatchEvent(new Event('basana:sel')); } const c = visibleCards(); if (!c.length) return; let i = c.findIndex(e => +e.dataset.tid === T.cur.id); i = i < 0 ? (dir > 0 ? 0 : c.length - 1) : Math.max(0, Math.min(c.length - 1, i + dir)); T.setCur(+c[i].dataset.tid); c[i].scrollIntoView({ block: 'nearest' }); }
document.addEventListener('keydown', e => {
  if (!S.ready || !viewEl) return;
  const typing = /^(INPUT|TEXTAREA|SELECT)$/.test(e.target.tagName) || e.target.isContentEditable;
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') { e.preventDefault(); $('.pal') ? closeTop() : openPalette(); return; }
  if (typing || e.ctrlKey || e.metaKey || e.altKey) return; if (layerCount() && !Panel.isOpen()) return; if (layerCount() > (Panel.isOpen() ? 1 : 0)) return;
  const k = e.key.toLowerCase(), now = Date.now();
  if (gPending && now - gPending < 1200) { gPending = 0; const m = { d: '/', m: '/my-tasks', p: '/projects', c: '/calendar', t: '/timeline', a: '/activity' }[k]; if (m) { e.preventDefault(); go(m); } return; }
  if (k === 'escape') { if (L.selection().size || T.cur.id != null) { L.clearSel(); T.setCur(null); window.dispatchEvent(new Event('basana:sel')); } }
  else if (k === '/') { e.preventDefault(); openPalette(); } else if (k === '?') { help(); } else if (k === 'g') { gPending = now; }
  else if (k === 'c' && editor()) { e.preventDefault(); T.newTaskModal({ projectId: location.pathname.startsWith('/p/') ? +location.pathname.split('/')[2] : undefined }); }
  else if (/^\/p\/\d+/.test(location.pathname) && 'blt'.includes(k) && k.length === 1) { go('/p/' + location.pathname.split('/')[2] + '/' + ({ b: 'board', l: 'list', t: 'timeline' })[k]); }
  else if (k === 'j' || k === 'arrowdown') { e.preventDefault(); select(1); } else if (k === 'k' || k === 'arrowup') { e.preventDefault(); select(-1); }
  else if (k === 'enter' && selId()) { T.openTask(selId()); }
  else if (k === ' ' && selId() && editor()) { e.preventDefault(); const t = St.task(selId()); t && T.toggleDone(t); }
  else if ((k === 'a' || k === 'd') && selId() && editor()) { const t = St.task(selId()), el = $(`[data-tid="${selId()}"]`, viewEl); if (t && el) { e.preventDefault(); k === 'a' ? T.assignPop(el, t) : T.datePick(el, t); } }
});
window.addEventListener('resize', debounce(() => { paintTop(); }, 200));
boot();

// ---------- tooltips: every control explains itself ----------
// Controls without a title get one from their label, placeholder or text, so nothing is a mystery to hover over.
(function autoTitles() {
  const SEL = 'button,input,select,textarea,a.btn,[role="button"],summary,label';
  // Plain-English explanations for form fields; anything not listed here gets its own label as the tooltip.
  const EXPLAIN = {
    'title': 'What needs doing, in a few words.', 'name': 'What this is called. Shown everywhere it is listed.', 'description': 'Extra detail. Supports **bold**, _italic_, `code`, lists and links.',
    'project': 'Where the task lives. Choose "No project" for a personal task that only appears in My Tasks.', 'assignee': 'The one person responsible for doing it. It shows in their My Tasks.',
    'due': 'When it needs to be finished. Type a date like "fri", "15 dec" or "in 2 weeks", or use the calendar button.', 'due date': 'When it needs to be finished. Type a date like "fri", "15 dec" or "in 2 weeks", or use the calendar button.',
    'start date': 'When work begins. On the Timeline the bar runs from the start to the due date.', 'start from': 'Which date the repeat counts from: the due date, the start date, or when the task is completed.',
    'section': 'The column or group inside the project this task sits in.', 'colour': 'The colour used for this project in the sidebar and on the Timeline.', 'type': 'What kind of value this field holds.',
    'visibility': 'Team: every editor can see it. Private: only the owner and people added as collaborators.', 'options (dropdown and multi)': 'The choices people can pick from, one per line.',
    'folder link': 'A Google Drive folder to link to this project. Paste its address.', 'days': 'How many days.', 'create the next one': 'When the next copy of a repeating task is created.',
    'filter tasks': 'Type to show only tasks whose title contains these words.', 'add a subtask': 'Type a title and press Enter to add a smaller step under this task.',
    'comment': 'Write a comment. Enter starts a new line; Shift+Enter or Ctrl+Enter posts it.', 'search': 'Search tasks, projects and people, or run a command. Shortcut: Ctrl/Cmd+K.',
    'status': 'Where the task is in its progress.', 'priority': 'How urgent this is.', 'milestone': 'A key date or deliverable, shown as a diamond on the Timeline.', 'repeats': 'Make a new copy of this task on a schedule or when it is completed.',
    'collaborators': 'People who can see and help with this task without being assigned.', 'followers': 'People who get notified about this task.', 'projects': 'The projects this task appears in.',
    'show completed': 'Also list tasks that are already done.', 'add task': 'Create a task here. Type a title and press Enter.', 'new section': 'A group or column to organise tasks in this project.',
  };
  const explain = t => EXPLAIN[String(t).toLowerCase().replace(/[:….]+$/, '').trim()];
  const labelOf = el => {
    const al = el.getAttribute('aria-label'); if (al) return al;
    if (el.placeholder) return el.placeholder;
    const lab = el.closest('label,.fld,.field'); if (lab) { const sp = lab.querySelector('span,.lbl,small'); if (sp && sp.textContent.trim() && !sp.contains(el)) return sp.textContent.trim(); if (lab.tagName === 'LABEL' && lab.textContent.trim()) return lab.textContent.trim(); }
    const t = (el.textContent || '').trim(); if (t && t.length < 60) return t;
    if (el.classList.contains('sw')) return el.classList.contains('on') ? 'On. Click to turn off' : 'Off. Click to turn on';
    return '';
  };
  const apply = el => {
    if (el.title || el.type === 'hidden' || el.closest('[data-notitle]')) return;
    const t = labelOf(el); if (!t) return;
    const tag = el.tagName;
    const ex = explain(t); if (ex) { el.title = t.replace(/[:…]+$/, '') + ': ' + ex; return; }
    el.title = tag === 'INPUT' && el.type === 'checkbox' ? t : (tag === 'INPUT' || tag === 'TEXTAREA') ? (t.endsWith('…') || /^e\.g\./i.test(t) ? t : t) : tag === 'SELECT' ? 'Choose: ' + t : t;
  };
  const sweep = root => { if (root.nodeType !== 1) return; if (root.matches && root.matches(SEL)) apply(root); root.querySelectorAll && root.querySelectorAll(SEL).forEach(apply); };
  let pending = new Set(), queued = false;
  new MutationObserver(ms => { ms.forEach(m => m.addedNodes.forEach(n => pending.add(n))); if (!queued) { queued = true; requestAnimationFrame(() => { queued = false; const p = pending; pending = new Set(); p.forEach(sweep); }); } }).observe(document.body, { childList: true, subtree: true });
})();

// One toast per action when automations ran, so it is obvious something happened without flooding the screen.
window.addEventListener('basana:automation', ev => {
  const d = ev.detail || {}, runs = d.runs || [], bad = runs.filter(r => r.result !== 'ok'), ok = runs.length - bad.length;
  if (!runs.length) return;
  const one = runs[0], tail = d.task ? ' on “' + (d.task.length > 40 ? d.task.slice(0, 38) + '…' : d.task) + '”' : '';
  const msg = bad.length ? (runs.length === 1 ? '⚡ “' + one.name + '” couldn’t run: ' + one.detail : '⚡ ' + ok + ' ran, ' + bad.length + ' couldn’t' + tail)
    : runs.length === 1 ? '⚡ “' + one.name + '” ran' + tail : '⚡ ' + runs.length + ' automations ran' + tail;
  toast(msg, { kind: bad.length ? 'error' : 'info', action: { label: 'Details', title: 'See what each automation did', onClick: () => runsModal(d) } });
});
function runsModal(d) {
  const icoOf = r => r.result === 'ok' ? '✓' : '✕';
  openModal({ title: 'Automations that just ran' + (d.task ? ' on “' + d.task + '”' : ''), body: h('div', (d.runs || []).map(r => h('div.row', { style: { padding: '6px 0', alignItems: 'flex-start', gap: '10px' } },
    h('span', { style: { color: r.result === 'ok' ? 'var(--green)' : 'var(--red)', fontWeight: 600 } }, icoOf(r)), h('div.grow', h('div', { style: { fontWeight: 600 } }, r.name || 'Automation', r.result === 'paused' ? ' (paused)' : ''), h('div.hint', r.detail || (r.result === 'ok' ? 'Done' : ''))))),
    d.task_id ? h('button.btn.secondary.sm', { style: { marginTop: '8px' }, title: 'Open the task these ran on', on: { click: () => { const u = new URL(location.href); u.searchParams.set('task', d.task_id); history.pushState(null, '', u); window.dispatchEvent(new Event('basana:route')); } } }, 'Open task') : null), actions: [{ label: 'Close' }] });
}
