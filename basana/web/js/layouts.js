// Board and List layouts plus pointer-based drag and drop (docs/08 sections 3, 4). Used by projects and My Tasks.
import { h, $, $$, clear, icon, avatar, fmtDate, today, toast, colourOf, menu, selectPop, promptBox, confirmBox } from './core.js';
import * as St from './store.js';
import { S, all, cmd, pref } from './store.js';
import * as T from './tasks.js';

// ---------- drag and drop ----------
// zones: elements with data-zone; items: elements with data-tid inside zones. onDrop(tid, zoneKey, beforeId, afterId, nestId)
let sel = new Set(), anchor = null; export const selection = () => sel; export const clearSel = () => { sel = new Set(); anchor = null; };
const repaint = () => { S.stamp++; window.dispatchEvent(new Event('basana:sel')); };
// Keep the selection honest: only tasks that still exist and are actually on screen stay selected (called after every paint).
export function syncSel(root) {
  if (!sel.size) return; const shown = new Set([...root.querySelectorAll('.tc[data-tid],.lr[data-tid]')].map(e => +e.dataset.tid));
  const keep = [...sel].filter(id => shown.has(id) && St.task(id)); if (keep.length === sel.size) return;
  sel = new Set(keep); if (!sel.size) anchor = null; repaint();
}
export function dnd(root, { itemSel, zoneSel, onDrop, nest = false, handleSel }) {
  let st = null, timer = 0;
  root.addEventListener('pointerdown', e => {
    if (e.button > 0 || !St.editor()) return; const item = e.target.closest(itemSel); if (!item || !root.contains(item)) return;
    if (e.target.closest('button,a,input,textarea,select,.tick,.cell') && !(handleSel && e.target.closest(handleSel))) return;
    const touch = e.pointerType === 'touch', x0 = e.clientX, y0 = e.clientY, id = +item.dataset.tid;
    st = { item, id, x0, y0, active: false, touch, pid: e.pointerId };
    if (touch) timer = setTimeout(() => start(e), 300);
  });
  const start = e => { if (!st || st.active) return; st.active = true; document.body.classList.add('dragging'); try { getSelection().removeAllRanges(); } catch { } const r = st.item.getBoundingClientRect();
    st.ghost = st.item.cloneNode(true); st.ghost.classList.add('ghost-card'); st.ghost.style.width = r.width + 'px'; document.body.append(st.ghost); st.dx = st.x0 - r.left; st.dy = st.y0 - r.top; st.item.classList.add('drag');
    st.line = h('div.gap-line'); if (navigator.vibrate && st.touch) navigator.vibrate(10); };
  const move = e => {
    if (!st || e.pointerId !== st.pid) return;
    if (!st.active) { if (!st.touch && Math.hypot(e.clientX - st.x0, e.clientY - st.y0) > 4) start(e); else { if (st.touch && Math.hypot(e.clientX - st.x0, e.clientY - st.y0) > 8) { clearTimeout(timer); st = null; } return; } }
    e.preventDefault(); st.ghost.style.left = e.clientX - st.dx + 'px'; st.ghost.style.top = e.clientY - st.dy + 'px';
    // auto-scroll
    const sc = st.item.closest('.board,.view,[data-keep]') || root; const sr = sc.getBoundingClientRect(); if (e.clientY < sr.top + 50) sc.scrollTop -= 14; else if (e.clientY > sr.bottom - 50) sc.scrollTop += 14; if (sc.classList.contains('board')) { if (e.clientX < sr.left + 50) sc.scrollLeft -= 16; else if (e.clientX > sr.right - 50) sc.scrollLeft += 16; }
    st.ghost.style.display = 'none'; const under = document.elementFromPoint(e.clientX, e.clientY); st.ghost.style.display = '';
    $$('.drop', root).forEach(z => z.classList.remove('drop')); st.line.remove(); st.target = null;
    const zone = under && under.closest(zoneSel); if (!zone || !root.contains(zone)) return; zone.classList.add('drop');
    const items = $$(itemSel, zone).filter(i => i !== st.item && i.offsetParent !== null && i.closest(zoneSel) === zone);
    let before = null, after = null, nestId = null;
    for (const it of items) { const r = it.getBoundingClientRect(); if (e.clientY < r.top + r.height / 2) { before = it; break; } after = it; }
    if (nest && under) { const row = under.closest(itemSel); if (row && row !== st.item && !st.item.contains(row)) { const r = row.getBoundingClientRect(); if (e.clientY > r.top + r.height * .3 && e.clientY < r.bottom - r.height * .3) { nestId = +row.dataset.tid; row.classList.add('drop'); st.target = { zone: zone.dataset.zone, nestId }; return; } } }
    const holder = zone.querySelector('[data-items]') || zone; if (before) before.before(st.line); else if (after && after.nextSibling !== st.line) after.after(st.line); else holder.append(st.line);
    st.target = { zone: zone.dataset.zone, before: before ? +before.dataset.tid : null, after: before ? (before.previousElementSibling && before.previousElementSibling.dataset && before.previousElementSibling.dataset.tid ? +before.previousElementSibling.dataset.tid : null) : (after ? +after.dataset.tid : null) };
  };
  const end = e => {
    clearTimeout(timer); if (!st) return; const s = st; st = null;
    if (!s.active) return; document.body.classList.remove('dragging'); s.ghost.remove(); s.item.classList.remove('drag'); s.line.remove(); $$('.drop', root).forEach(z => z.classList.remove('drop'));
    if (e.type !== 'pointercancel' && s.target) onDrop(s.id, s.target.zone, s.target.before, s.target.after, s.target.nestId);
    s.item.dataset.justdragged = '1'; setTimeout(() => delete s.item.dataset.justdragged, 50);
  };
  document.addEventListener('pointermove', move, { passive: false }); document.addEventListener('pointerup', end); document.addEventListener('pointercancel', end);
  root.addEventListener('touchmove', e => { if (st && st.active) e.preventDefault(); }, { passive: false });
  root.addEventListener('click', e => { const it = e.target.closest(itemSel); if (it && it.dataset.justdragged) { e.stopPropagation(); e.preventDefault(); } }, true);
  root.addEventListener('contextmenu', e => { if (st && st.touch) e.preventDefault(); });
  // keyboard drag: focus a card, Space lifts, arrows move, Space drops (announced politely)
}

// Dragging a whole Section by its header (Board: sideways, List: up and down). Sections carry data-move=<section id>;
// the drop sends onMove(id, beforeId, afterId) with the neighbours the section lands between.
function sectionDnd(root, { secSel, horizontal, onMove }) {
  let st = null, timer = 0;
  const scroller = el => { for (let n = el.parentElement; n; n = n.parentElement) { const o = getComputedStyle(n); if (/(auto|scroll)/.test(horizontal ? o.overflowX : o.overflowY) && (horizontal ? n.scrollWidth > n.clientWidth : n.scrollHeight > n.clientHeight)) return n; } return null; };
  const clearMarks = () => $$('.sec-before,.sec-after', root).forEach(z => z.classList.remove('sec-before', 'sec-after'));
  root.addEventListener('pointerdown', e => {
    if (e.button > 0 || !St.editor()) return;
    const head = e.target.closest(secSel + '>header'); if (!head || !root.contains(head) || e.target.closest('button,a,input,textarea,select')) return;
    const item = head.parentElement; if (!item.dataset.move) return;
    const touch = e.pointerType === 'touch'; st = { item, id: +item.dataset.move, x0: e.clientX, y0: e.clientY, active: false, touch, pid: e.pointerId };
    if (touch) timer = setTimeout(() => start(), 300);
  });
  const start = () => { if (!st || st.active) return; st.active = true; document.body.classList.add('dragging'); try { getSelection().removeAllRanges(); } catch { }
    const head = st.item.firstElementChild, r = head.getBoundingClientRect();
    st.ghost = head.cloneNode(true); st.ghost.classList.add('ghost-card', 'ghost-sec'); st.ghost.style.width = r.width + 'px'; document.body.append(st.ghost);
    st.dx = st.x0 - r.left; st.dy = st.y0 - r.top; st.item.classList.add('drag'); if (navigator.vibrate && st.touch) navigator.vibrate(10); };
  const move = e => {
    if (!st || e.pointerId !== st.pid) return;
    if (!st.active) { if (!st.touch && Math.hypot(e.clientX - st.x0, e.clientY - st.y0) > 4) start(); else { if (st.touch && Math.hypot(e.clientX - st.x0, e.clientY - st.y0) > 8) { clearTimeout(timer); st = null; } return; } }
    e.preventDefault(); st.ghost.style.left = e.clientX - st.dx + 'px'; st.ghost.style.top = e.clientY - st.dy + 'px';
    const sc = scroller(st.item); if (sc) { const sr = sc.getBoundingClientRect(); if (horizontal) { if (e.clientX < sr.left + 50) sc.scrollLeft -= 16; else if (e.clientX > sr.right - 50) sc.scrollLeft += 16; } else if (e.clientY < sr.top + 50) sc.scrollTop -= 14; else if (e.clientY > sr.bottom - 50) sc.scrollTop += 14; }
    clearMarks(); st.target = null;
    const secs = $$(secSel, root).filter(s => s !== st.item && s.dataset.move && s.offsetParent !== null);
    let before = null, after = null;
    for (const s of secs) { const r = s.getBoundingClientRect(), mid = horizontal ? r.left + r.width / 2 : r.top + r.height / 2; if ((horizontal ? e.clientX : e.clientY) < mid) { before = s; break; } after = s; }
    if (before) before.classList.add('sec-before'); else if (after) after.classList.add('sec-after'); else return;
    st.target = { before: before ? +before.dataset.move : null, after: !before && after ? +after.dataset.move : (before && before.previousElementSibling && before.previousElementSibling !== st.item && before.previousElementSibling.dataset.move ? +before.previousElementSibling.dataset.move : null) };
  };
  const end = e => {
    clearTimeout(timer); if (!st) return; const s = st; st = null;
    if (!s.active) return; document.body.classList.remove('dragging'); s.ghost.remove(); s.item.classList.remove('drag'); clearMarks();
    if (e.type !== 'pointercancel' && s.target) onMove(s.id, s.target.before, s.target.after);
    s.item.dataset.justdragged = '1'; setTimeout(() => delete s.item.dataset.justdragged, 50);
  };
  document.addEventListener('pointermove', move, { passive: false }); document.addEventListener('pointerup', end); document.addEventListener('pointercancel', end);
  root.addEventListener('touchmove', e => { if (st && st.active) e.preventDefault(); }, { passive: false });
  root.addEventListener('click', e => { const it = e.target.closest(secSel); if (it && it.dataset.justdragged) { e.stopPropagation(); e.preventDefault(); } }, true);
}
const moveCmd = onMoveSection => (id, before, after) => { const a = { id }; if (before) a.before = before; else if (after) a.after = after; onMoveSection(a); };

// Selecting tasks. Plain click: just that one (clears any multi-selection). Ctrl/Cmd-click: add or remove one.
// Shift-click: everything from the last clicked task to this one, in the order shown. Esc clears (see main.js).
function pick(e, t) {
  const root = e.currentTarget && e.currentTarget.closest ? (e.currentTarget.closest('#view') || document) : document;
  const order = [...root.querySelectorAll('.tc[data-tid],.lr[data-tid]')].filter(n => n.offsetParent !== null).map(n => +n.dataset.tid);
  if (e.shiftKey) {
    const from = order.includes(anchor) ? anchor : order.includes(T.cur.id) ? T.cur.id : t.id, a = order.indexOf(from), b = order.indexOf(t.id);
    sel = new Set(a < 0 || b < 0 ? [t.id] : order.slice(Math.min(a, b), Math.max(a, b) + 1)); anchor = from; return; // the anchor stays put so the range can be widened or narrowed
  } else {
    if (!sel.size && T.cur.id != null && T.cur.id !== t.id && order.includes(T.cur.id)) sel.add(T.cur.id); // the highlighted task joins the selection
    sel.has(t.id) ? sel.delete(t.id) : sel.add(t.id); anchor = t.id;
  }
  T.setCur(sel.has(t.id) ? t.id : null);
}
export const setAnchor = id => { anchor = id; };
function selectClick(e, t) {
  if (e.shiftKey || e.ctrlKey || e.metaKey) { if (!St.editor()) return true; e.preventDefault(); e.stopPropagation(); pick(e, t); repaint(); return true; }
  return false;
}
// A plain click on a task selects only it, so a multi-selection never lingers invisibly.
function plainClick(e, t) {
  if (selectClick(e, t)) return;
  T.taskClick(e, t); if (!e.target.closest(T.INTERACTIVE)) anchor = t.id;
  if (sel.size && !e.target.closest(T.INTERACTIVE)) { clearSel(); repaint(); }
}

// ---------- bulk bar ----------
export function bulkBar() {
  if (!sel.size) return null; const ids = [...sel];
  const run = (op, args) => cmd('task.bulk', { ids, op, args }).then(r => { if (r.ok) { clearSel(); S.stamp++; window.dispatchEvent(new Event('basana:sel')); } });
  return h('div.bulk', h('strong', sel.size + ' selected'),
    h('button.btn.secondary.sm', { on: { click: e => selectPop(e.currentTarget, St.editors().map(u => ({ value: u.id, label: u.name, node: avatar(u, 20) })), '', v => run('task.assign', { user_id: v })) } }, 'Assign'),
    h('button.btn.secondary.sm', { on: { click: e => selectPop(e.currentTarget, St.activeStatuses().map(s => ({ value: s.id, label: s.name, colour: colourOf(s.colour) })), '', v => run('task.set_status', { status_id: +v }), { search: false }) } }, 'Status'),
    h('button.btn.secondary.sm', { on: { click: e => import('./core.js').then(c => c.datePop(e.currentTarget, null, v => run('task.update', { patch: { due_date: v } }))) } }, 'Due'),
    h('button.btn.danger.sm', { on: { click: async () => {
      const stuck = ids.filter(id => { const t = St.task(id); return t && !T.canRestoreLater(t); }).length;
      if (!await confirmBox({ title: 'Delete ' + ids.length + (ids.length === 1 ? ' task?' : ' tasks?'), body: 'They move to Trash.' + (stuck ? ' You can only see ' + (stuck === 1 ? 'one of them' : stuck + ' of them') + ' as a collaborator, so you will not be able to restore ' + (stuck === 1 ? 'it' : 'those') + ' from Trash yourself.' : ' You can restore them from Trash.'), confirmLabel: 'Delete', danger: true })) return;
      run('task.delete', {}); } } }, 'Delete'), h('button.ib', { 'aria-label': 'Clear selection', on: { click: () => { clearSel(); window.dispatchEvent(new Event('basana:sel')); S.stamp++; } } }, icon('x', 14)));
}

// "Sorted: Due date ↑" tag on a section header (c.note); clicking it (c.noteClick) goes back to manual order.
const sortChip = c => c.note ? h('button.chip', { title: c.noteClick ? 'Click to return to manual order' : '', style: { marginLeft: '8px', cursor: c.noteClick ? 'pointer' : 'default' }, on: { click: e => { e.stopPropagation(); c.noteClick && c.noteClick(); } } }, c.note) : null;

// ---------- board ----------
// columns: [{key,title,tasks,add(title),menu(anchor),count}] ; onDrop(tid, key, before, after)
export function board(columns, { onDrop, onMoveSection, addSection, hideDone, canEdit = true, showProject = false }) {
  const wrap = h('div.board', { dataset: { keep: 'board' } });
  columns.forEach(c => {
    const tasks = c.tasks.filter(t => !(hideDone && St.isDone(t))); const hidden = c.tasks.length - tasks.length;
    const cards = h('div.cards', { dataset: { items: 1 } }, tasks.map(t => { const k = T.taskCard(t, { onClick: plainClick, showProject }); if (sel.has(t.id)) k.classList.add('sel'); return k; }));
    if (!tasks.length) cards.append(h('div.hint', { style: { padding: '12px', textAlign: 'center', border: '1px dashed var(--line)', borderRadius: '10px' } }, 'No tasks'));
    const col = h('section.col', { dataset: { zone: c.key, move: canEdit && onMoveSection && c.moveId ? c.moveId : '' }, 'aria-label': c.title }, h('header', h('span.ml', c.title), sortChip(c), h('span.n', c.tasks.length + (hidden ? ` (${hidden} done hidden)` : '')), c.menu && canEdit ? h('button.ib', { 'aria-label': 'Column menu', on: { click: e => c.menu(e.currentTarget) } }, icon('more')) : null), cards,
      canEdit && c.add ? h('div.addrow', T.quickAddInput({ placeholder: '+ Add task', projectId: c.projectId, sectionId: c.sectionId, personal: c.personal, onAdded: c.onAdded })) : null);
    wrap.append(col);
  });
  if (addSection && canEdit) wrap.append(h('button.col', { style: { padding: '14px', color: 'var(--muted)', cursor: 'pointer', textAlign: 'left', background: 'transparent', borderStyle: 'dashed' }, on: { click: addSection } }, icon('plus', 14), ' Add section'));
  if (canEdit) dnd(wrap, { itemSel: '.tc', zoneSel: '.col[data-zone]', onDrop: (id, key, b, a) => onDrop(id, key, b, a) });
  if (canEdit && onMoveSection) sectionDnd(wrap, { secSel: '.col', horizontal: true, onMove: moveCmd(onMoveSection) });
  return wrap;
}

// ---------- list ----------
const collapsed = new Set(JSON.parse(sessionStorage.getItem('basana.collapsed') || '[]'));
const expanded = new Set(JSON.parse(sessionStorage.getItem('basana.expanded') || '[]'));
const save = () => { sessionStorage.setItem('basana.collapsed', JSON.stringify([...collapsed])); sessionStorage.setItem('basana.expanded', JSON.stringify([...expanded])); };
function inlineEdit(el, t) {
  const inp = h('input.inl', { value: t.title }); el.replaceWith(inp); inp.focus(); inp.select();
  let done = false; const fin = ok => { if (done) return; done = true; const v = inp.value.trim(); if (ok && v && v !== t.title) cmd('task.update', { id: t.id, patch: { title: v } }, { opt: T.optTask(t.id, { title: v }) }); S.stamp++; window.dispatchEvent(new Event('basana:sel')); };
  inp.addEventListener('keydown', e => { if (e.key === 'Enter') { e.preventDefault(); fin(true); } else if (e.key === 'Escape') { e.stopPropagation(); fin(false); } }); inp.addEventListener('blur', () => fin(true));
}
// groups: [{key,title,tasks,add,menu,projectId,sectionId}], cols: [{id,label,w,render(t)}]
export function list(groups, { onDrop, onMoveSection, canEdit = true, hideDone, extraCols = [], showProject = false, addSection }) {
  const cols = [{ label: 'Status', w: '130px', render: t => T.statusPill(t) }, { label: 'Assignee', w: '130px', render: t => { const u = St.user(t.assignee_id); const b = h('div.cell', { on: { click: e => { e.stopPropagation(); canEdit && T.assignPop(b, t); } } }, avatar(u, 20), h('span', { style: { overflow: 'hidden', textOverflow: 'ellipsis' } }, u ? u.name.split(' ')[0] : '')); return b; } },
  { label: 'Due', w: '110px', render: t => { const b = h('div.cell', { on: { click: e => { e.stopPropagation(); canEdit && T.datePick(b, t); } } }, T.dueChip(t) || h('span.hint', '—')); return b; } }, ...extraCols];
  const tpl = `minmax(220px,1fr) ${cols.map(c => c.w).join(' ')}`;
  const wrap = h('div.pad-v', { dataset: { keep: 'list' }, style: { paddingTop: '8px' } });
  wrap.append(h('div.lh', { style: { gridTemplateColumns: tpl } }, h('span', 'Name'), cols.map(c => h('span', c.label))));
  const row = (t, depth, zoneKey) => {
    const kids = T.kidsOf(t.id).filter(k => !(hideDone && St.isDone(k))), open = expanded.has(t.id), done = St.isDone(t), subs = T.idx().sub.get(+t.id);
    const nm = h('span.tx', { title: 'Open this task' }, t.title || '(untitled)');
    const r = h('div.lr', { class: (done ? 'dn ' : '') + (sel.has(t.id) ? 'sel' : ''), dataset: { tid: t.id }, style: { gridTemplateColumns: tpl }, tabindex: 0, on: { click: e => plainClick(e, t), keydown: e => { if (e.key === 'Enter' && e.target === r) { e.ctrlKey || e.metaKey ? T.openTask(t.id) : inlineEdit(nm, t); } } } },
      h('div.nm', { style: { paddingLeft: depth * 22 + 'px' } }, canEdit ? h('span.handle', { 'aria-label': 'Drag', title: 'Drag' }, icon('drag', 14)) : null, kids.length || subs ? h('button.car.ib', { style: { width: '18px', height: '18px' }, 'aria-label': open ? 'Collapse' : 'Expand', on: { click: e => { e.stopPropagation(); open ? expanded.delete(t.id) : expanded.add(t.id); save(); S.stamp++; window.dispatchEvent(new Event('basana:sel')); } } }, icon(open ? 'down' : 'right', 12)) : h('span.car'),
        T.doneTick(t), nm, T.privBadge(t), subs ? h('span.hint', `${subs.done}/${subs.n}`) : null, showProject ? projChip(t) : null, T.badges(t).slice(1, 3)),
      cols.map(c => h('div', c.render(t))));
    return [r, open ? kids.map(k => row(k, depth + 1, zoneKey)) : null];
  };
  groups.forEach(g => {
    const tasks = g.tasks.filter(t => !(hideDone && St.isDone(t)) && !t.parent_id || (g.keepSubs && !(hideDone && St.isDone(t)))); const key = g.key; const shut = collapsed.has(key);
    wrap.append(h('section.lsec', { dataset: { zone: g.key, move: canEdit && onMoveSection && g.moveId ? g.moveId : '' } }, h('header', { on: { click: () => { shut ? collapsed.delete(key) : collapsed.add(key); save(); S.stamp++; window.dispatchEvent(new Event('basana:sel')); } } }, icon(shut ? 'right' : 'down', 14), h('span', g.title), sortChip(g), h('span.hint', g.tasks.filter(t => !t.parent_id || g.keepSubs).length), h('span.grow'), g.menu && canEdit ? h('button.ib', { 'aria-label': 'Section menu', on: { click: e => { e.stopPropagation(); g.menu(e.currentTarget); } } }, icon('more')) : null),
      shut ? null : h('div', { dataset: { items: 1 } }, tasks.map(t => row(t, 0, g.key)), canEdit && g.add ? h('div.addrow', T.quickAddInput({ placeholder: '+ Add task', projectId: g.projectId, sectionId: g.sectionId, personal: g.personal })) : null)));
  });
  if (addSection && canEdit) wrap.append(h('button.btn.ghost', { on: { click: addSection } }, icon('plus', 14), 'Add section'));
  if (canEdit) dnd(wrap, { itemSel: '.lr', zoneSel: '.lsec[data-zone]', nest: true, handleSel: '.handle', onDrop: (id, key, b, a, nestId) => onDrop(id, key, b, a, nestId) });
  if (canEdit && onMoveSection) sectionDnd(wrap, { secSel: '.lsec', horizontal: false, onMove: moveCmd(onMoveSection) });
  return wrap;
}
const projChip = t => { const p = St.project((T.plcOf(t.id)[0] || {}).project_id); return p ? h('span.chip', { style: { cursor: 'default' } }, p.visibility === 'private' ? icon('lock', 11) : h('span.dot', { style: { background: p.colour || '#6fbf73' } }), p.name) : h('span.chip', { style: { cursor: 'default' } }, icon('user', 11), 'Personal'); };
export { projChip };

// ---------- filters ----------
export function applyFilter(tasks, f) {
  return tasks.filter(t => {
    if (f.q && !(t.title + ' ' + (t.description || '')).toLowerCase().includes(f.q.toLowerCase())) return false;
    if (f.assignee && (f.assignee === '_none' ? t.assignee_id : t.assignee_id !== f.assignee)) return false;
    if (f.status && String(t.status_id) !== String(f.status)) return false;
    if (f.due) { const d = t.due_date; const td = today(); if (f.due === 'overdue' && !(d && d < td && !St.isDone(t))) return false; if (f.due === 'today' && d !== td) return false; if (f.due === 'week' && !(d && d >= td && d <= addDaysStr(td, 7))) return false; if (f.due === 'none' && d) return false; }
    if (f.blocked && !((t.blocked_by || []).some(b => { const x = St.task(b); return x && !St.isDone(x); }) || t.blocked_by_hidden)) return false;
    if (f.files && !T.idx().att.get(+t.id)) return false;
    return true;
  });
}
const addDaysStr = (s, n) => { const d = new Date(s + 'T00:00:00Z'); d.setUTCDate(d.getUTCDate() + n); return d.toISOString().slice(0, 10); };
export const showDoneChip = (on, toggle) => h('button.chip', { class: on ? 'on' : '', 'aria-pressed': !!on, title: 'Completed tasks are hidden until you turn this on. Remembered for next time.', on: { click: toggle } }, icon('check', 12), 'Show completed');
export function filterBar(f, onChange, { saved = [], onSave, onApply, onDeleteSaved, members } = {}) {
  const chip = (label, active, onClick) => h('button.chip', { class: active ? 'on' : '', on: { click: onClick } }, label, active ? icon('x', 11) : icon('down', 11));
  const set = (k, v) => { f[k] = v; onChange(); };
  const who = f.assignee === '_none' ? 'Unassigned' : (St.user(f.assignee) || {}).name, st = (St.status(f.status) || {}).name;
  return h('div.filters', icon('filter', 14),
    h('input.in', { placeholder: 'Filter tasks', value: f.q || '', style: { width: '180px' }, 'aria-label': 'Filter tasks', dataset: { fk: 'filter-q' }, on: { input: e => { f.q = e.target.value; clearTimeout(filterBar.t); filterBar.t = setTimeout(onChange, 200); } } }),
    chip(f.assignee ? 'Assignee: ' + who : 'Assignee', !!f.assignee, e => f.assignee ? set('assignee', '') : selectPop(e.currentTarget, [{ value: '_none', label: 'Unassigned' }, ...(members || St.editors()).map(u => ({ value: u.id, label: u.name, node: avatar(u, 20) }))], '', v => set('assignee', v))),
    chip(f.status ? 'Status: ' + st : 'Status', !!f.status, e => f.status ? set('status', '') : selectPop(e.currentTarget, St.activeStatuses().map(s => ({ value: s.id, label: s.name, colour: colourOf(s.colour) })), '', v => set('status', v), { search: false })),
    chip(f.due ? 'Due: ' + ({ overdue: 'overdue', today: 'today', week: 'this week', none: 'no date' })[f.due] : 'Due', !!f.due, e => f.due ? set('due', '') : selectPop(e.currentTarget, [{ value: 'overdue', label: 'Overdue' }, { value: 'today', label: 'Today' }, { value: 'week', label: 'Next 7 days' }, { value: 'none', label: 'No date' }], '', v => set('due', v), { search: false })),
    h('button.chip', { class: f.blocked ? 'on' : '', on: { click: () => set('blocked', !f.blocked) } }, 'Blocked'), h('button.chip', { class: f.files ? 'on' : '', on: { click: () => set('files', !f.files) } }, 'Has files'),
    Object.values(f).some(Boolean) ? h('button.btn.ghost.sm', { on: { click: () => { Object.keys(f).forEach(k => delete f[k]); onChange(); } } }, 'Clear') : null,
    h('span.grow'), onSave ? h('button.btn.ghost.sm', { on: { click: e => menu(e.currentTarget, [...saved.map(s => ({ label: s.name, icon: 'filter', onClick: () => onApply(s.spec) })), saved.length ? { sep: true } : null, { label: 'Save current filter…', icon: 'plus', onClick: onSave }, ...saved.map(s => ({ label: 'Delete “' + s.name + '”', icon: 'trash', danger: true, onClick: () => onDeleteSaved(s) }))], { align: 'right' }) } }, icon('star', 13), 'Saved filters') : null);
}
