// Project screen: header, Board, List, Timeline (Gantt), Overview, Settings, Automations. docs/08 sections 2-5, 9.
import { h, $, $$, clear, icon, avatar, menu, selectPop, popover, openModal, confirmBox, promptBox, toast, fmtDate, today, addDays, diffDays, parseD, fmtISO, dow, MONTHS, DAYS, colourOf, field, COLOURS, datePop, md, pill } from '../core.js';
import * as St from '../store.js';
import { S, all, get, cmd, cmds, pref } from '../store.js';
import * as T from '../tasks.js';
import * as L from '../layouts.js';
import { drivePicker, googleReady, googleState } from '../google.js';
import * as Auto from './automations.js';
import * as Notes from './notes.js';

export const showDoneOf = p => !!pref('show_done_' + p.id, false);
const filters = new Map(); // per project, in memory
const fof = pid => { if (!filters.has(pid)) filters.set(pid, {}); return filters.get(pid); };
window.addEventListener('basana:sel', () => { window.dispatchEvent(new Event('basana:repaint')); });
export const title = p => { const pr = St.project(p[0]); return pr ? pr.name : 'Project'; };

function projectTasks(pid, top = true) { return St.projectTasks(pid).filter(x => !top || !x.t.parent_id); }
function midPos(items, before, after, key) { return 0; }

export function render([id, tab]) {
  const p = St.project(id);
  if (!p) return h('div.pad-v', h('div.empty', icon('lock', 28), h('p', 'This project is no longer available.'), h('button.btn.secondary', { on: { click: () => window.basanaGo('/') } }, 'Go home')));
  tab = tab || pref('layout_' + p.id, 'board'); if (!['board', 'list', 'timeline', 'overview', 'notes', 'automations', 'settings'].includes(tab)) tab = 'board';
  if (tab === 'automations' && !St.editor()) tab = 'board';
  const root = h('div', { style: { display: 'flex', flexDirection: 'column', height: '100%' } });
  const member = St.isMember(p), edit = St.canEditProject(p);
  root.append(header(p, tab, member, edit));
  const body = h('div', { style: { flex: 1, minHeight: 0, overflow: tab === 'overview' || tab === 'notes' || tab === 'settings' || tab === 'automations' ? 'auto' : 'hidden', position: 'relative' } });
  if (tab === 'board' || tab === 'list' || tab === 'timeline') {
    const f = fof(p.id); const redraw = () => window.dispatchEvent(new Event('basana:sel'));
    const saved = all('saved_filters').filter(s => +s.project_id === +p.id);
    root.append(L.filterBar(f, redraw, { saved, members: St.editors(), onApply: spec => { Object.keys(f).forEach(k => delete f[k]); Object.assign(f, spec); redraw(); },
      onSave: async () => { const n = await promptBox({ title: 'Save filter', label: 'Name' }); if (n) cmd('filter.save', { project_id: p.id, name: n, spec: { ...f } }); }, onDeleteSaved: s => cmd('filter.delete', { id: s.id }) }));
    body.style.overflow = tab === 'list' ? 'auto' : 'hidden'; if (tab === 'list') body.dataset.keep = 'listwrap';
    body.append(tab === 'board' ? boardTab(p, f, edit) : tab === 'list' ? listTab(p, f, edit) : ganttTab(p, f, edit, null, !showDoneOf(p)));
    const bb = L.bulkBar(); if (bb) body.append(bb);
  } else if (tab === 'overview') body.append(overview(p, edit, member));
  else if (tab === 'notes') body.append(Notes.render(p, member));
  else if (tab === 'settings') body.append(settings(p, member));
  else body.append(Auto.render(p, member));
  root.append(body); return root;
}
window.addEventListener('basana:repaint', () => { });

function header(p, tab, member, edit) {
  const stars = all('stars').some(s => +s.project_id === +p.id);
  const owner = St.user(p.owner_id), collab = (p.collab || []).map(St.user).filter(Boolean);
  const name = h('h1', { tabindex: edit ? 0 : null, title: edit ? 'Click to rename' : '', on: { click: async () => { if (!edit) return; const v = await promptBox({ title: 'Rename project', value: p.name }); if (v && v !== p.name) cmd('project.update', { id: p.id, patch: { name: v } }); } } }, p.name);
  const tabs = [['board', 'board', 'Board'], ['list', 'list', 'List'], ['timeline', 'gantt', 'Timeline'], ['overview', 'info', 'Overview'], ['notes', 'file', 'Notes']]; if (member) tabs.push(['settings', 'settings', 'Settings']);
  const sd = showDoneOf(p), listy = ['board', 'list', 'timeline'].includes(tab);
  return h('div.ph2', h('div.r1', h('span.pdot', { style: { background: p.colour || '#6fbf73', width: '14px', height: '14px', borderRadius: '4px' } }), name,
    h('span.chip', { style: { cursor: 'default' } }, icon(p.visibility === 'private' ? 'lock' : 'globe', 12), p.visibility === 'private' ? 'Private' : 'Team'), p.archived ? h('span.chip', { style: { cursor: 'default' } }, 'Archived') : null, h('span.grow'),
    h('span.stack', { title: 'Owner and collaborators' }, avatar(owner, 26), collab.slice(0, 5).map(u => avatar(u, 26))),
    p.role === 'owner' || S.me.admin ? h('button.btn.secondary.sm', { on: { click: () => collabModal(p) } }, icon('plus', 13), 'Share') : null,
    h('button.ib', { class: stars ? 'on' : '', 'aria-label': stars ? 'Unstar' : 'Star', 'aria-pressed': stars, on: { click: () => cmd(stars ? 'project.unstar' : 'project.star', { id: p.id }) } }, icon('star', 18))),
    h('div.trow', h('div.tabs', tabs.map(([k, ic, l]) => h('a', { href: `/p/${p.id}/${k}`, class: tab === k ? 'on' : '', on: { click: () => { if (['board', 'list', 'timeline', 'overview', 'notes'].includes(k)) cmd('pref.set', { key: 'layout_' + p.id, value: k }, { quiet: true }); } } }, icon(ic, 14), l))), h('span.grow'),
      St.editor() ? h('a.chip', { href: `/p/${p.id}/automations`, class: tab === 'automations' ? 'on' : '', title: 'Automations for this project' }, icon('bolt', 12), 'Automations') : null,
      listy ? L.showDoneChip(sd, () => cmd('pref.set', { key: 'show_done_' + p.id, value: !sd })) : null));
}

// ---------- shared data ----------
function sectionGroups(p, f) {
  const secs = all('sections').filter(s => +s.project_id === +p.id).sort((a, b) => a.pos - b.pos);
  const px = St.projectTasks(p.id).filter(x => !x.t.parent_id);
  const filtered = new Set(L.applyFilter(px.map(x => x.t), f).map(t => t.id));
  const sorts = sortPref(p);
  const g = secs.map(s => { const tasks = px.filter(x => +x.p.section_id === +s.id && filtered.has(x.t.id)).sort((a, b) => a.p.pos - b.p.pos).map(x => x.t), so = sorts[s.id]; return { s, sort: so || null, tasks: so ? sortTasks(tasks, so) : tasks }; });
  const orphan = px.filter(x => !secs.some(s => +s.id === +x.p.section_id) && filtered.has(x.t.id)).map(x => x.t);
  if (orphan.length) g.unshift({ s: { id: 0, name: 'No section' }, tasks: orphan });
  return g;
}
// ---------- per-section sort (view only, one pref per project: { sectionId: { by, dir } }) ----------
// Manual order is never touched; the pref only changes how a section is shown to this person.
const SORT_BY = [['created', 'Created'], ['due', 'Due date'], ['priority', 'Priority'], ['activity', 'Last activity']];
export const sortPref = p => { const v = pref('sort_' + p.id, {}); return v && typeof v === 'object' ? v : {}; };
const sortLabel = so => `${(SORT_BY.find(x => x[0] === so.by) || ['', so.by])[1]} ${so.dir === 'desc' ? '↓' : '↑'}`;
export function sortTasks(tasks, so) {
  const pf = T.priorityField(), last = new Map();
  if (so.by === 'activity') all('comments').forEach(c => { if (c.at && c.at > (last.get(+c.task_id) || '')) last.set(+c.task_id, c.at); });
  // Blank values (no due date, no priority) sort last in both directions.
  const key = t => {
    if (so.by === 'created') return t.created_at || '';
    if (so.by === 'due') return t.due_date || '';
    if (so.by === 'priority') { const i = pf && t.fields ? (pf.options || []).findIndex(o => o.id === t.fields[pf.id]) : -1; return i < 0 ? '' : i; }
    const a = t.updated_at || '', b = last.get(+t.id) || ''; return a > b ? a : b;
  };
  const dir = so.dir === 'desc' ? -1 : 1, idx = new Map(tasks.map((t, i) => [t.id, i]));
  return tasks.slice().sort((a, b) => { const x = key(a), y = key(b); if (x === y) return idx.get(a.id) - idx.get(b.id); if (x === '') return 1; if (y === '') return -1; return (x < y ? -1 : 1) * dir; });
}
const setSort = (p, sid, so) => { const cur = { ...sortPref(p) }; if (so) cur[sid] = so; else delete cur[sid]; cmd('pref.set', { key: 'sort_' + p.id, value: Object.keys(cur).length ? cur : null }, { quiet: true }); };
// The "Sorted by …" chip in a section header; a click returns the section to manual order.
export const sortNote = (p, g, edit) => g.sort ? { note: 'Sorted: ' + sortLabel(g.sort), noteClick: edit ? () => setSort(p, g.s.id, null) : null } : {};
const canMove = p => St.editor();
function dropHandler(p) {
  return async (tid, key, before, after, nestId) => {
    if (nestId) { const r = await cmd('task.reparent', { id: tid, parent_id: nestId }); if (r.ok) toast('Made a subtask'); return; }
    const t = St.task(tid); const a = { id: tid, project_id: p.id, section_id: +key };
    // A sorted section has no manual order to drop into: moving in from another section is fine (it goes to the end), reordering inside it is not.
    if (sortPref(p)[key]) { if ((get('placements', `${tid}:${p.id}`) || {}).section_id === +key) return toast('This section is sorted. Choose Sort by, Manual to reorder by hand.'); before = after = null; }
    if (before) a.before = before; else if (after) a.after = after;
    const pk = `${tid}:${p.id}`; const prev = get('placements', pk);
    cmd('task.move', a, { opt: o => prev && o('placements', pk, { section_id: +key, pos: guessPos(p, +key, before, after, tid) }) });
  };
}
function guessPos(p, sid, before, after, tid) {
  const pl = id => (get('placements', `${id}:${p.id}`) || {}).pos;
  const b = before && pl(before), a = after && pl(after);
  if (b != null && a != null) return (a + b) / 2; if (b != null) return b - 500; if (a != null) return a + 500; return 1000;
}
// "Sort by" choices for one section. p only needs an id: a project, or { id: 'my' } for My Tasks.
export const sortMenu = (p, sid) => anchor => {
  const so = sortPref(p)[sid];
  menu(anchor, [{ label: (!so ? '✓ ' : '') + 'Manual order', onClick: () => setSort(p, sid, null) },
    ...SORT_BY.flatMap(([by, lbl]) => [['asc', 'ascending'], ['desc', 'descending']].map(([dir, dl]) => ({ label: (so && so.by === by && so.dir === dir ? '✓ ' : '') + lbl + ', ' + dl, onClick: () => setSort(p, sid, { by, dir }) })))]);
};
function sectionMenu(p, s, groups) {
  return anchor => menu(anchor, [{ label: 'Rename', icon: 'edit', onClick: async () => { const v = await promptBox({ title: 'Rename section', value: s.name }); if (v) cmd('section.rename', { id: s.id, name: v }); } },
    { label: 'Sort by…', icon: 'list', onClick: () => setTimeout(() => sortMenu(p, s.id)(anchor), 0) },
    { label: 'Add section after', icon: 'plus', onClick: async () => { const v = await promptBox({ title: 'New section' }); if (v) cmd('section.create', { project_id: p.id, name: v, after: s.id }); } },
    { label: 'Delete section', icon: 'trash', danger: true, onClick: async () => { const others = groups.filter(x => x.s.id !== s.id && x.s.id); const n = (groups.find(x => x.s.id === s.id) || { tasks: [] }).tasks.length; if (n && !others.length) return toast('Add another section first so the tasks have somewhere to go', { kind: 'error' }); if (await confirmBox({ title: 'Delete “' + s.name + '”?', body: n ? `Its ${n} task${n > 1 ? 's' : ''} will move to “${others[0].s.name}”.` : 'This section is empty.', confirmLabel: 'Delete', danger: true })) cmd('section.delete', { id: s.id, move_to: n ? others[0].s.id : null }); } }]);
}
const addSection = p => async () => { const v = await promptBox({ title: 'New section', label: 'Name' }); if (v) cmd('section.create', { project_id: p.id, name: v }); };

function boardTab(p, f, edit) {
  const groups = sectionGroups(p, f), hideDone = !showDoneOf(p);
  const wrap = h('div', { style: { height: '100%', display: 'flex', flexDirection: 'column' } });
  const cols = groups.map(g => ({ key: g.s.id, title: g.s.name, tasks: g.tasks, add: !!g.s.id, projectId: p.id, sectionId: g.s.id, moveId: g.s.id, menu: g.s.id ? sectionMenu(p, g.s, groups) : null, ...sortNote(p, g, edit) }));
  const b = L.board(cols, { onDrop: dropHandler(p), onMoveSection: a => cmd('section.move', a), addSection: addSection(p), hideDone, canEdit: edit }); b.style.flex = 1; b.style.minHeight = 0; wrap.append(b);
  if (!groups.length && edit) wrap.append(h('div.empty', 'No sections yet. Add one to start.'));
  return wrap;
}
function listTab(p, f, edit) {
  const groups = sectionGroups(p, f), hideDone = !showDoneOf(p);
  const extra = (p.fields || []).filter(x => x.in_list).map(pf => get('fields', pf.field_id)).filter(fl => fl && !fl.retired).map(fl => ({ label: fl.name, w: '110px', render: t => T.fieldChip(t, fl) || h('span.hint', '—') }));
  const gs = groups.map(g => ({ key: g.s.id, title: g.s.name, tasks: g.tasks, add: !!g.s.id, projectId: p.id, sectionId: g.s.id, moveId: g.s.id, menu: g.s.id ? sectionMenu(p, g.s, groups) : null, ...sortNote(p, g, edit) }));
  const wrap = h('div');
  wrap.append(L.list(gs, { onDrop: dropHandler(p), onMoveSection: a => cmd('section.move', a), canEdit: edit, hideDone, extraCols: extra, addSection: addSection(p) })); return wrap;
}

// ---------- Gantt ----------
const Z = { year: 4.4, quarter: 13, month: 35, week: 105, day: 283 }; let zoom = 'week';
let zoomAnchor = null; // {date, px}: the date to keep px from the left of the scroll box across the re-render a zoom causes
// opts.company: the company-wide Timeline. Rows stay flat (no nested subtasks), show their project, and a double-click adds nothing.
export function ganttTab(p, f, edit, groupsIn, hideDone, opts = {}) {
  const groups = (groupsIn || sectionGroups(p, f)).map(g => ({ ...g, tasks: g.tasks.filter(t => !(hideDone && St.isDone(t))) })), ppd = Z[zoom], ROW = 36, HEAD = 56, LW = innerWidth < 700 ? 150 : 300;
  const rows = []; const scheduled = [], unsched = [];
  // A group with g.vibe is the Vibe Timeline: one row per project holding that project's milestones ([{p, ms}]).
  groups.forEach(g => { const vr = (g.vibe || []).map(v => ({ vibe: v.p, ms: v.ms.filter(t => !(hideDone && St.isDone(t))) })).filter(v => v.ms.length); if (g.vibe && !vr.length) return; rows.push({ head: g.s.name }); vr.forEach(v => rows.push(v)); g.tasks.forEach(t => { const walk = (t, d) => { rows.push({ t, d }); if (!opts.company) T.kidsOf(t.id).forEach(k => walk(k, d + 1)); }; walk(t, 0); }); });
  const all_ = rows.filter(r => r.t); const dates = rows.flatMap(r => r.t ? [r.t.start_date, r.t.due_date] : r.vibe ? r.ms.flatMap(t => [t.start_date, t.due_date]) : []).filter(Boolean).sort(); const t0 = today();
  const minD = dates.length ? (dates[0] < t0 ? dates[0] : t0) : addDays(t0, -14), maxD = dates.length ? (dates[dates.length - 1] > t0 ? dates[dates.length - 1] : t0) : addDays(t0, 60);
  // 4 years either side of the earliest/latest date (minD/maxD already include today), so there is always room to scroll.
  const rs = addDays(minD, -1461), re = addDays(maxD, 1461), days = diffDays(re, rs) + 1, W = days * ppd, H = HEAD + rows.length * ROW + 40;
  const X = d => diffDays(d, rs) * ppd;
  const wrap = h('div', { style: { height: '100%', display: 'flex', flexDirection: 'column' } });
  wrap.append(h('div.row', { style: { padding: '6px 20px' } }, h('div.seg', Object.keys(Z).map(k => h('button', { class: zoom === k ? 'on' : '', on: { click: () => setZoom(k, sc.clientWidth / 2) } }, k[0].toUpperCase() + k.slice(1)))), h('button.btn.secondary.sm', { on: { click: () => { sc.scrollLeft = Math.max(0, X(t0) - 200); } } }, 'Today'), h('span.hint', 'Drag bars to move, edges to resize. Scroll wheel zooms.')));
  const sc = h('div.gr', { dataset: { keep: 'gantt' }, style: { flex: 1, minHeight: 0 } }), inner = h('div', { style: { position: 'relative', width: LW + W + 'px', height: H + 'px' } });
  // header
  const head = h('div.gh', { style: { position: 'sticky', top: 0, height: HEAD + 'px', zIndex: 6, width: LW + W + 'px' } });
  const hd = h('div', { style: { position: 'absolute', left: LW + 'px', top: 0, width: W + 'px', height: HEAD + 'px' } });
  const seg = (x, w, txt, top, hgt) => hd.append(h('span', { style: { position: 'absolute', left: x + 'px', width: w + 'px', top: top + 'px', height: hgt + 'px', borderLeft: '1px solid var(--line)', padding: '0 6px', fontSize: '11px', color: 'var(--muted)', whiteSpace: 'nowrap', overflow: 'hidden', display: 'flex', alignItems: 'center' } }, txt));
  { let d = rs; while (d <= re) { const dt = parseD(d); const mEnd = fmtISO(new Date(Date.UTC(dt.getUTCFullYear(), dt.getUTCMonth() + 1, 1))); const e = mEnd > re ? addDays(re, 1) : mEnd; seg(X(d), diffDays(e, d) * ppd, (zoom === 'quarter' || zoom === 'year' ? '' : MONTHS[dt.getUTCMonth()].slice(0, 3)) + ' ' + dt.getUTCFullYear(), 0, 26); d = e; } }
  if (zoom === 'quarter' || zoom === 'year') { let d = rs.slice(0, 7) + '-01'; while (d <= re) { const dt = parseD(d); const e = fmtISO(new Date(Date.UTC(dt.getUTCFullYear(), dt.getUTCMonth() + 1, 1))); seg(X(d), diffDays(e, d) * ppd, MONTHS[dt.getUTCMonth()][0], 26, 28); d = e; } }
  else if (zoom === 'month') { let d = addDays(rs, -dow(rs)); while (d <= re) { seg(X(d), 7 * ppd, +d.slice(8), 26, 28); d = addDays(d, 7); } }
  else { for (let i = 0; i < days; i++) { const d = addDays(rs, i); seg(i * ppd, ppd, zoom === 'day' ? DAYS[dow(d)] + ' ' + +d.slice(8) : DAYS[dow(d)][0], 26, 28); } }
  const corner = h('div', { style: { position: 'sticky', left: '0px', width: LW + 'px', height: HEAD + 'px', background: 'var(--bg-2)', zIndex: 8, borderRight: '1px solid var(--line)', display: 'flex', alignItems: 'flex-end', padding: '0 10px 6px', color: 'var(--faint)', fontSize: '12px' } }, 'Task');
  head.append(corner, hd);
  const wk = 7 * ppd;
  const bg = h('div.grid-bg', { style: { left: LW + 'px', top: HEAD + 'px', width: W + 'px', height: H - HEAD + 'px', backgroundImage: ppd >= 8 ? `linear-gradient(to right,transparent 0,transparent ${5 * ppd}px,rgba(255,255,255,.035) ${5 * ppd}px,rgba(255,255,255,.035) ${wk}px)` : 'none', backgroundSize: wk + 'px 100%', backgroundPosition: `${-dow(rs) * ppd}px 0` } });
  const tl = h('div.today-line', { style: { left: LW + X(t0) + Math.floor(ppd / 2) + 'px', top: HEAD + 'px', height: H - HEAD + 'px' } });
  const svgNS = 'http://www.w3.org/2000/svg'; const svg = document.createElementNS(svgNS, 'svg'); svg.setAttribute('width', LW + W); svg.setAttribute('height', H); svg.style.cssText = 'position:absolute;left:0;top:0;pointer-events:none;z-index:3';
  svg.innerHTML = '<defs><marker id="ah" viewBox="0 0 8 8" refX="7" refY="4" markerWidth="7" markerHeight="7" orient="auto"><path d="M0 0L8 4L0 8z" fill="#a39e95"/></marker><marker id="ahr" viewBox="0 0 8 8" refX="7" refY="4" markerWidth="7" markerHeight="7" orient="auto"><path d="M0 0L8 4L0 8z" fill="#e0605a"/></marker></defs>';
  const leftBox = h('div', { style: { position: 'sticky', left: '0px', width: LW + 'px', height: '0px', zIndex: 5 } });
  inner.append(leftBox, head, bg, tl, svg);
  const rowBox = h('div'); inner.append(rowBox); sc.append(inner);
  const pos = new Map(); // task id -> {x1,x2,y}
  // A milestone: a diamond on its date; with both a start and a due date, a diamond on each joined by a line.
  // The title sits right of the last diamond (z-index 4 like bars, so the sticky task column still covers it).
  // labelW limits the label so it stops short of the next milestone on a shared row; under 40px the label is dropped.
  const msMark = (t, y, labelW) => {
    const done = St.isDone(t), s = St.status(t.status_id) || {}, st = t.start_date || t.due_date, en = t.due_date || t.start_date, col = colourOf(s.colour);
    const cx = d => LW + X(d) + ppd / 2, tip = t.title + ' · ' + (st !== en ? fmtDate(st, false) + ' to ' : '') + fmtDate(en), open = () => T.openTask(t.id);
    const dia = d => h('div.gms', { style: { left: cx(d) - 9 + 'px', top: y + 9 + 'px', background: col, zIndex: 4 }, title: tip, on: { click: open } });
    if (st !== en) { rowBox.append(h('div', { style: { position: 'absolute', left: cx(st) + 'px', width: cx(en) - cx(st) + 'px', top: y + ROW / 2 - 1 + 'px', height: '2px', background: col, opacity: done ? .45 : .8, zIndex: 3, pointerEvents: 'none' } })); rowBox.append(dia(st)); }
    rowBox.append(dia(en));
    if (labelW == null || labelW >= 40) rowBox.append(h('span', { style: { position: 'absolute', left: cx(en) + 16 + 'px', top: y + 10 + 'px', lineHeight: '16px', fontSize: '12px', whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis', maxWidth: labelW == null ? '' : labelW + 'px', cursor: 'pointer', zIndex: 4, color: done ? 'var(--muted)' : '' }, title: tip, on: { click: open } }, t.title));
  };
  const draw = () => {
    clear(rowBox); clear(leftBox); [...svg.querySelectorAll('.dep')].forEach(n => n.remove()); pos.clear();
    leftBox.append(h('div', { style: { position: 'absolute', left: '0px', top: HEAD + 'px', width: LW + 'px', height: Math.max(0, H - HEAD) + 'px', background: 'var(--bg-2)', borderRight: '1px solid var(--line)' } })); // fills the pane below the last row
    const top = sc.scrollTop - HEAD, i0 = Math.max(0, Math.floor(top / ROW) - 8), i1 = Math.min(rows.length, Math.ceil((top + sc.clientHeight) / ROW) + 8);
    for (let i = i0; i < i1; i++) {
      const r = rows[i], y = HEAD + i * ROW;
      if (r.head != null) { leftBox.append(h('div', { style: { position: 'absolute', left: '0px', top: y + 'px', height: ROW + 'px', width: LW + 'px', background: 'var(--bg-2)', borderBottom: '1px solid var(--line)', borderRight: '1px solid var(--line)', fontFamily: 'var(--font-head)', textTransform: 'uppercase', letterSpacing: '.05em', padding: '8px 10px' } }, r.head)); rowBox.append(h('div', { style: { position: 'absolute', left: LW + 'px', top: y + 'px', width: W + 'px', height: ROW + 'px', background: 'rgba(255,255,255,.02)' } })); continue; }
      if (r.vibe) {
        leftBox.append(h('div.grow-l', { style: { position: 'absolute', left: '0px', top: y + 'px', width: LW + 'px', paddingLeft: '10px', background: 'var(--bg-2)', borderRight: '1px solid var(--line)' }, on: { click: () => window.basanaGo('/p/' + r.vibe.id) } }, h('span.dot', { style: { background: r.vibe.colour || '#6fbf73', flex: 'none' } }), h('span', { style: { overflow: 'hidden', textOverflow: 'ellipsis' } }, r.vibe.name)));
        rowBox.append(h('div', { style: { position: 'absolute', left: LW + 'px', top: y + 'px', width: W + 'px', height: ROW + 'px', borderBottom: '1px solid rgba(255,255,255,.04)' } }));
        const ms = r.ms.slice().sort((a, b) => (a.start_date || a.due_date).localeCompare(b.start_date || b.due_date));
        ms.forEach((t, k) => { const en = t.due_date || t.start_date, nx = ms[k + 1]; msMark(t, y, nx ? X(nx.start_date || nx.due_date) - X(en) - 16 - 10 : null); });
        continue;
      }
      const t = r.t, done = St.isDone(t), s = St.status(t.status_id) || {};
      leftBox.append(h('div.grow-l', { style: { position: 'absolute', left: '0px', top: y + 'px', width: LW + 'px', paddingLeft: 10 + r.d * 16 + 'px', background: 'var(--bg-2)', borderRight: '1px solid var(--line)' }, on: { click: () => T.openTask(t.id) } }, h('span', { style: { overflow: 'hidden', textOverflow: 'ellipsis', color: done ? 'var(--muted)' : '' } }, t.title), opts.company ? L.projChip(t) : null, h('span.grow'), t.assignee_id ? avatar(St.user(t.assignee_id), 18) : null));
      rowBox.append(h('div', { style: { position: 'absolute', left: LW + 'px', top: y + 'px', width: W + 'px', height: ROW + 'px', borderBottom: '1px solid rgba(255,255,255,.04)' }, on: { dblclick: async e => { if (!edit || opts.company || e.target !== e.currentTarget) return; const d = addDays(rs, Math.floor((e.clientX - e.currentTarget.getBoundingClientRect().left) / ppd)); const v = await promptBox({ title: 'New task on ' + fmtDate(d, false), label: 'Title' }); if (v) cmd('task.create', p ? { title: v, project_id: p.id, section_id: (get('placements', t.id + ':' + p.id) || {}).section_id || undefined, start_date: d, due_date: d } : { title: v, assignee_id: S.me.uid, start_date: d, due_date: d }); } } }));
      const st = t.start_date || t.due_date, en = t.due_date || t.start_date;
      if (!st) { continue; }
      const x = LW + X(st), w = Math.max(ppd, (diffDays(en, st) + 1) * ppd);
      pos.set(t.id, { x1: x, x2: x + w, y: y + ROW / 2 });
      if (t.is_milestone) { msMark(t, y); continue; }
      const od = !done && en < t0, bar = h('div.gbar', { class: (done ? 'dn ' : '') + (od ? 'od' : ''), title: `${t.title}\n${fmtDate(st, false)}${en !== st ? ' to ' + fmtDate(en, false) : ''}\n${St.uname(t.assignee_id)} · ${s.name || ''}`, style: { left: x + 'px', top: y + 8 + 'px', width: w + 'px', background: colourOf(s.colour), opacity: done ? .45 : .88, zIndex: 4 } }, h('span', { style: { pointerEvents: 'none' } }, w > 60 ? t.title : ''));
      if (edit) { bar.append(h('span.rs.l'), h('span.rs.r')); barDrag(bar, t, st, en, ppd, edit); }
      else bar.addEventListener('click', () => T.openTask(t.id));
      rowBox.append(bar);
      if (edit) { const dot = h('span', { style: { position: 'absolute', left: x + w + 4 + 'px', top: y + 14 + 'px', width: '8px', height: '8px', borderRadius: '50%', background: 'var(--muted)', cursor: 'crosshair', zIndex: 4 }, title: 'Drag to another bar to create a dependency' }); depDrag(dot, t, rowBox); rowBox.append(dot); }
    }
    // dependency arrows between visible bars
    all_.forEach(r => { const d = r.t; (d.blocked_by || []).forEach(bid => { const a = pos.get(bid), b = pos.get(d.id); if (!a || !b) return; const bad = b.x1 < a.x2; const mx = Math.max(a.x2 + 8, Math.min(b.x1 - 8, a.x2 + 12)); const path = document.createElementNS(svgNS, 'path'); path.setAttribute('class', 'dep'); path.setAttribute('d', `M${a.x2} ${a.y} H${mx} V${b.y} H${b.x1 - 2}`); path.setAttribute('fill', 'none'); path.setAttribute('stroke', bad ? '#e0605a' : '#a39e95'); path.setAttribute('stroke-width', '1.5'); path.setAttribute('marker-end', `url(#${bad ? 'ahr' : 'ah'})`); path.style.pointerEvents = 'stroke'; path.style.cursor = 'pointer'; path.addEventListener('click', e => { if (edit) menu(e.target, [{ label: 'Remove dependency', icon: 'trash', danger: true, onClick: () => cmd('task.remove_dep', { blocker_id: bid, dependent_id: d.id }) }]); }); svg.append(path); }); });
  };
  const barDrag = (bar, t, st, en, ppd, edit) => {
    bar.addEventListener('pointerdown', e => {
      if (e.button) return; const mode = e.target.classList.contains('l') ? 'l' : e.target.classList.contains('r') ? 'r' : 'm'; const x0 = e.clientX, l0 = parseFloat(bar.style.left), w0 = parseFloat(bar.style.width); let dd = 0, moved = false;
      bar.setPointerCapture(e.pointerId);
      const mv = ev => { const dx = ev.clientX - x0; if (Math.abs(dx) > 3) moved = true; dd = ev.altKey ? dx / ppd : Math.round(dx / ppd); const px = dd * ppd; if (mode === 'm') bar.style.left = l0 + px + 'px'; else if (mode === 'l') { bar.style.left = l0 + Math.min(px, w0 - ppd) + 'px'; bar.style.width = Math.max(ppd, w0 - px) + 'px'; } else bar.style.width = Math.max(ppd, w0 + px) + 'px'; };
      const up = () => { bar.removeEventListener('pointermove', mv); bar.removeEventListener('pointerup', up); if (!moved) return T.openTask(t.id); dd = Math.round(dd); if (!dd) return draw();
        let ns = st, ne = en; if (mode === 'm') { ns = addDays(st, dd); ne = addDays(en, dd); } else if (mode === 'l') ns = addDays(st, Math.min(dd, diffDays(en, st))); else ne = addDays(en, Math.max(dd, -diffDays(en, st)));
        const patch = { due_date: ne }; if (t.start_date || ns !== st) patch.start_date = ns; cmd('task.update', { id: t.id, patch }, { opt: T.optTask(t.id, patch) }).then(r => { if (r.ok && mode !== 'l' && dd > 0) { const dep = all('tasks').filter(x => (x.blocked_by || []).includes(t.id) && x.start_date && x.start_date < ne); if (dep.length) toast(`${dep.length} dependent task${dep.length > 1 ? 's start' : ' starts'} before this ends`, { undo: null }); } }); };
      bar.addEventListener('pointermove', mv); bar.addEventListener('pointerup', up);
    });
  };
  const depDrag = (dot, t, box) => {
    dot.addEventListener('pointerdown', e => { e.stopPropagation(); dot.setPointerCapture(e.pointerId); const line = document.createElementNS(svgNS, 'line'); const r = inner.getBoundingClientRect(); const x1 = e.clientX - r.left, y1 = e.clientY - r.top; line.setAttribute('x1', x1); line.setAttribute('y1', y1); line.setAttribute('stroke', '#6fbf73'); line.setAttribute('stroke-width', 2); line.classList.add('dep'); svg.append(line);
      const mv = ev => { const rr = inner.getBoundingClientRect(); line.setAttribute('x2', ev.clientX - rr.left); line.setAttribute('y2', ev.clientY - rr.top); }; const up = ev => { dot.removeEventListener('pointermove', mv); dot.removeEventListener('pointerup', up); line.remove(); const el = document.elementsFromPoint(ev.clientX, ev.clientY).find(x => x.classList && x.classList.contains('gbar') && x !== dot); const rr = inner.getBoundingClientRect();
        let tgt = null; for (const [id, q] of pos) { const y = ev.clientY - rr.top, x = ev.clientX - rr.left; if (id !== t.id && Math.abs(y - q.y) < 16 && x >= q.x1 - 6 && x <= q.x2 + 6) tgt = id; } if (tgt) cmd('task.add_dep', { blocker_id: t.id, dependent_id: tgt }); }; dot.addEventListener('pointermove', mv); dot.addEventListener('pointerup', up); });
  };
  let raf = 0; sc.addEventListener('scroll', () => { if (raf) return; raf = requestAnimationFrame(() => { raf = 0; draw(); }); });
  wrap.append(sc); setTimeout(() => { if (!sc.dataset.init) { sc.dataset.init = 1; if (zoomAnchor) { sc.scrollLeft = Math.max(0, LW + X(zoomAnchor.date) - zoomAnchor.px); zoomAnchor = null; } else if (!sc.scrollLeft) sc.scrollLeft = Math.max(0, X(t0) - 120); draw(); } }, 0); draw();
  // Change zoom, keeping the date at chartX (pixels from the left of the scroll box) where it is across the re-render.
  function setZoom(k, chartX) {
    if (k === zoom) return;
    zoomAnchor = { date: addDays(rs, Math.floor((sc.scrollLeft + chartX - LW) / ppd)), px: chartX };
    zoom = k; window.dispatchEvent(new Event('basana:sel'));
  }
  // Wheel over the chart zooms one level per flick. Sideways tilt, Shift and the task-name column keep normal scrolling.
  let lastZoomAt = 0;
  sc.addEventListener('wheel', e => {
    const x = e.clientX - sc.getBoundingClientRect().left, pinch = e.ctrlKey || e.metaKey;
    if (!pinch && (e.shiftKey || Math.abs(e.deltaX) > Math.abs(e.deltaY) || x < LW)) return;
    e.preventDefault();
    const now = Date.now(); if (now - lastZoomAt < 150) return;
    const ks = Object.keys(Z), i = ks.indexOf(zoom), n = Math.max(0, Math.min(ks.length - 1, i + (e.deltaY < 0 ? 1 : -1)));
    if (n !== i) { lastZoomAt = now; setZoom(ks[n], Math.max(LW, x)); }
  }, { passive: false });
  if (!all_.length && !rows.some(r => r.vibe)) wrap.append(h('div.empty', 'Nothing to show yet. Add tasks with dates to see them here.'));
  return wrap;
}

// ---------- Overview ----------
function overview(p, edit, member) {
  const px = St.projectTasks(p.id).map(x => x.t), total = px.length, done = px.filter(St.isDone).length, od = px.filter(t => t.due_date && t.due_date < today() && !St.isDone(t)).length;
  const byStatus = St.activeStatuses().map(s => ({ s, n: px.filter(t => +t.status_id === +s.id).length })).filter(x => x.n);
  const desc = h('textarea.in', { rows: 4, value: p.description || '', readonly: !member, placeholder: member ? 'Describe this project' : 'No description', 'aria-label': 'Description' }); desc.addEventListener('blur', () => { if (desc.value !== (p.description || '')) cmd('project.update', { id: p.id, patch: { description: desc.value } }); });
  const ms = px.filter(t => t.is_milestone && !St.isDone(t)).sort((a, b) => (a.due_date || '9').localeCompare(b.due_date || '9')).slice(0, 6);
  const pct = total ? Math.round(done * 100 / total) : 0;
  const f = p.folder;
  return h('div.pad-v', h('div.dgrid',
    h('div.card.w-m', h('h3', 'About'), desc),
    h('div.card.w-m', h('h3', 'Progress'), h('div.row', h('div', { style: { fontSize: '32px', fontWeight: 600 } }, pct + '%'), h('div.grow', h('div.pbar', h('i', { style: { width: pct + '%' } })), h('div.hint', `${done} of ${total} done` + (od ? ` · ${od} overdue` : '')))), h('div.row.wrap', { style: { marginTop: '10px' } }, byStatus.map(x => h('span.chip', { style: { cursor: 'default' } }, h('span.dot', { style: { background: colourOf(x.s.colour) } }), x.s.name + ' ' + x.n)))),
    h('div.card.w-m', h('h3', 'Upcoming milestones'), ms.length ? ms.map(t => h('div.drow', { on: { click: () => T.openTask(t.id) } }, icon('diamond', 14), h('span.tt', t.title), T.dueChip(t))) : h('div.hint', 'No open milestones.')),
    h('div.card.w-m', h('h3', 'Linked folder'), f ? h('div.row', icon('folder', 18), h('a.grow', { href: f.url, target: '_blank', rel: 'noopener noreferrer', title: 'Open this folder in Google Drive (new tab)' }, f.name), member ? h('button.btn.ghost.sm', { title: 'Remove the link (the folder itself is untouched)', on: { click: () => cmd('project.unlink_folder', { id: p.id }) } }, 'Unlink') : null) : h('div.hint', 'No folder linked. Link a Google Drive folder for quick access from this project.'),
      member ? h('button.btn.secondary.sm', { style: { marginTop: '8px' }, title: 'Link a Google Drive folder to this project', on: { click: () => linkFolderModal(p) } }, icon('folder', 13), f ? 'Change folder' : 'Link a Drive folder') : null),
    h('div.card.w-w', h('h3', 'People'), h('div.row.wrap', [p.owner_id, ...(p.collab || [])].map((u, i) => h('span.chip', { style: { cursor: 'default' } }, avatar(St.user(u), 18), St.uname(u), i === 0 ? ' (owner)' : ''))), p.visibility === 'team' ? h('div.hint', { style: { marginTop: '8px' } }, 'Team project: everyone with Remeberall access can see it.') : null)));
}

// Link a Drive folder: pick it with Google, or paste its address (works even when Google isn't connected).
export function linkFolderModal(p) {
  const url = h('input.in', { placeholder: 'https://drive.google.com/drive/folders/…', 'aria-label': 'Drive folder link', title: 'Paste the address of the Google Drive folder' });
  const nm = h('input.in', { placeholder: 'Folder name (shown in Remeberall)', 'aria-label': 'Folder name', title: 'What to call this folder here' });
  const g = googleState();
  const picker = googleReady() ? h('div', h('button.btn.primary', { title: 'Choose the folder in Google Drive', on: { click: () => drivePicker({ folders: true, multi: false }, async d => { if (d[0]) { const r = await cmd('project.link_folder', { id: p.id, drive_id: d[0].id, name: d[0].name, url: d[0].url }); if (r.ok) { L.close(); toast('Folder linked'); } } }) } }, icon('globe', 14), 'Choose in Google Drive'), h('div.hint', { style: { margin: '10px 0 4px' } }, 'Or paste a link:'))
    : h('p.hint', g.enabled ? 'Google isn’t connected for you yet (Settings, Google). You can still paste the folder’s address below.' : 'Google isn’t set up on this server, so paste the folder’s address below.');
  const L = openModal({ title: 'Link a Drive folder', body: h('div', picker, field('Folder link', url), field('Name', nm)), actions: [{ label: 'Cancel' }, { label: 'Link folder', kind: 'primary', onClick: async () => {
    const u = url.value.trim(); const m = u.match(/\/folders\/([\w-]+)/) || u.match(/[?&]id=([\w-]+)/);
    if (!/^https:\/\/drive\.google\.com\//.test(u) || !m) { toast('That doesn’t look like a Google Drive folder link', { kind: 'error' }); return false; }
    const r = await cmd('project.link_folder', { id: p.id, drive_id: m[1], name: nm.value.trim() || 'Drive folder', url: u }); if (!r.ok) return false; toast('Folder linked');
  } }] });
}

// ---------- Settings ----------
export function collabModal(p) {
  const draw = () => { const cur = St.project(p.id) || p; clear(body); body.append(h('div.row', h('span.grow', 'Visibility'), h('div.seg', ['team', 'private'].map(v => h('button', { class: cur.visibility === v ? 'on' : '', on: { click: async () => { if (cur.visibility === v) return; if (v === 'private' && !await confirmBox({ title: 'Make this project private?', body: 'Only you and collaborators will see it and its tasks.', confirmLabel: 'Make private' })) return; await cmd('project.set_visibility', { id: p.id, visibility: v }); draw(); } } }, v === 'team' ? 'Team' : 'Private')))),
    h('div.sub-row', avatar(St.user(cur.owner_id), 24), h('span.nm', St.uname(cur.owner_id)), h('span.hint', 'Owner')));
    (cur.collab || []).forEach(u => body.append(h('div.sub-row', avatar(St.user(u), 24), h('span.nm', St.uname(u)), h('button.ib', { 'aria-label': 'Remove', on: { click: async () => { if (u === S.me.uid && cur.visibility === 'private' && !await confirmBox({ title: 'Remove yourself from this project?', body: 'This project is private. After this you will not be able to see it or its tasks, unless you own or are a collaborator on a task in it. Someone in the project would need to add you back.', confirmLabel: 'Remove me', danger: true })) return; await cmd('project.remove_collaborator', { id: p.id, user_id: u }); draw(); } } }, icon('x', 14)))));
    body.append(h('button.btn.secondary.sm', { style: { marginTop: '8px' }, on: { click: e => selectPop(e.currentTarget, St.editors().filter(u => u.id !== cur.owner_id && !(cur.collab || []).includes(u.id)).map(u => ({ value: u.id, label: u.name, node: avatar(u, 20) })), '', async v => { await cmd('project.add_collaborator', { id: p.id, user_id: v }); draw(); }) } }, icon('plus', 13), 'Add collaborator'));
  };
  const body = h('div'); draw(); const unsub = St.subscribe(() => { if (document.contains(body)) draw(); });
  openModal({ title: 'Share “' + p.name + '”', body, actions: [{ label: 'Done', kind: 'primary' }] });
}
function settings(p, member) {
  if (!member) return h('div.pad-v', h('div.empty', 'Only the owner and collaborators can change settings.'));
  const owner = p.role === 'owner' || S.me.admin;
  const name = h('input.in', { value: p.name }), colour = h('div.row.wrap', Object.entries(COLOURS).map(([k, c]) => h('button.dot', { style: { background: c, width: '22px', height: '22px', border: p.colour === c ? '2px solid #fff' : '2px solid transparent', cursor: 'pointer' }, 'aria-label': k, on: { click: () => cmd('project.update', { id: p.id, patch: { colour: c } }) } })));
  name.addEventListener('change', () => name.value.trim() && cmd('project.update', { id: p.id, patch: { name: name.value.trim() } }));
  const fields = all('fields').filter(f => !f.retired).sort((a, b) => a.pos - b.pos);
  const shown = new Map((p.fields || []).map(x => [+x.field_id, x.in_list]));
  const setFields = () => cmd('project.set_fields', { id: p.id, fields: [...shown].map(([field_id, in_list]) => ({ field_id, in_list })) });
  return h('div.pad-v', h('div.dgrid',
    h('div.card.w-m', h('h3', 'Details'), field('Name', name), field('Colour', colour), h('div.row', h('div.grow', field('Start date', h('button.btn.secondary', { on: { click: e => datePop(e.currentTarget, p.start_date, v => cmd('project.update', { id: p.id, patch: { start_date: v } })) } }, p.start_date ? fmtDate(p.start_date, false) : 'Not set')))),
      h('div.row', h('span.grow', 'Include task details in notifications'), h('button.sw', { class: p.notify_details ? 'on' : '', 'aria-label': 'Notification details', on: { click: () => cmd('project.set_notify_details', { id: p.id, on: !p.notify_details }) } }))),
    h('div.card.w-m', h('h3', 'Linked folder'), p.folder ? h('div.row', icon('folder', 16), h('a.grow', { href: p.folder.url, target: '_blank', rel: 'noopener noreferrer', title: 'Open this folder in Google Drive (new tab)' }, p.folder.name), h('button.btn.ghost.sm', { title: 'Remove the link (the folder itself is untouched)', on: { click: () => cmd('project.unlink_folder', { id: p.id }) } }, 'Unlink')) : h('div.hint', 'No Google Drive folder linked yet.'), h('button.btn.secondary.sm', { style: { marginTop: '8px' }, title: 'Link a Google Drive folder to this project', on: { click: () => linkFolderModal(p) } }, icon('folder', 13), p.folder ? 'Change folder' : 'Link a Drive folder')),
    h('div.card.w-m', h('h3', 'Custom fields'), fields.map(fl => h('div.row', { style: { padding: '4px 0' } }, h('span.grow', fl.name), h('label.hint', h('input', { type: 'checkbox', checked: shown.has(+fl.id), on: { change: e => { e.target.checked ? shown.set(+fl.id, true) : shown.delete(+fl.id); setFields(); } } }), ' Use '), h('label.hint', h('input', { type: 'checkbox', checked: !!shown.get(+fl.id), disabled: !shown.has(+fl.id), on: { change: e => { shown.set(+fl.id, e.target.checked); setFields(); } } }), ' Show in list '))), !fields.length ? h('div.hint', 'No custom fields yet. Admins add them under Admin.') : null),
    owner ? h('div.card.w-w', h('h3', 'Owner actions'), h('div.row.wrap',
      h('button.btn.secondary', { on: { click: () => collabModal(p) } }, 'Visibility and collaborators'),
      h('button.btn.secondary', { on: { click: e => selectPop(e.currentTarget, St.editors().filter(u => u.id !== p.owner_id).map(u => ({ value: u.id, label: u.name, node: avatar(u, 20) })), '', async v => { if (await confirmBox({ title: 'Transfer ownership?', body: St.uname(v) + ' becomes the owner. You stay as a collaborator.', confirmLabel: 'Transfer' })) cmd('project.transfer_owner', { id: p.id, user_id: v }); }) } }, 'Transfer ownership'),
      h('button.btn.secondary', { on: { click: async () => { const n = await promptBox({ title: 'Save as template', label: 'Template name', value: p.name + ' template' }); if (n) { const r = await cmd('project.save_as_template', { id: p.id, name: n, description: '' }); if (r.ok) toast('Template saved'); } } } }, 'Save as template'),
      h('button.btn.secondary', { on: { click: () => cmd(p.archived ? 'project.unarchive' : 'project.archive', { id: p.id }) } }, p.archived ? 'Unarchive' : 'Archive'),
      h('a.btn.secondary', { href: `/api/export?project=${p.id}&format=csv`, download: '' }, icon('dl', 14), 'Export CSV'),
      h('button.btn.danger', { on: { click: async () => { if (await confirmBox({ title: 'Move “' + p.name + '” to Trash?', body: 'You can restore it from Trash for 30 days.', confirmLabel: 'Move to Trash', danger: true })) { await cmd('project.delete', { id: p.id }); window.basanaGo('/projects'); toast('Project moved to Trash', { undo: () => cmd('project.restore', { id: p.id }) }); } } } }, 'Delete project'))) : null));
}
