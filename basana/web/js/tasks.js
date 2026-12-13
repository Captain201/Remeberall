// Shared task components and actions used by every view and the panel.
import { h, icon, avatar, pill, menu, selectPop, datePop, openModal, confirmBox, toast, fmtDate, dueClass, today, addDays, dow, colourOf, startOfWeek, field, dateField, parseDateText } from './core.js';
import * as St from './store.js';
import { S, all, get, cmd, cmds } from './store.js';

// ---------- indexes (rebuilt when the store changes) ----------
let ix = null, ixStamp = -1;
export function idx() {
  if (ix && ixStamp === S.stamp) return ix;
  const sub = new Map(), com = new Map(), att = new Map(), plc = new Map(), kids = new Map();
  for (const t of all('tasks')) {
    if (t.parent_id) { const a = sub.get(+t.parent_id) || { n: 0, done: 0 }; a.n++; if (St.isDone(t)) a.done++; sub.set(+t.parent_id, a); (kids.get(+t.parent_id) || kids.set(+t.parent_id, []).get(+t.parent_id)).push(t); }
  }
  for (const c of all('comments')) com.set(+c.task_id, (com.get(+c.task_id) || 0) + 1);
  for (const a of all('attachments')) if (!a.removed) att.set(+a.task_id, (att.get(+a.task_id) || 0) + 1);
  for (const p of all('placements')) (plc.get(+p.task_id) || plc.set(+p.task_id, []).get(+p.task_id)).push(p);
  for (const l of kids.values()) l.sort((a, b) => a.pos - b.pos);
  ixStamp = S.stamp; return (ix = { sub, com, att, plc, kids });
}
export const kidsOf = id => idx().kids.get(+id) || [];
export const plcOf = id => idx().plc.get(+id) || [];

export const priorityField = () => all('fields').find(f => !f.retired && f.type === 'dropdown' && /priority/i.test(f.name));
export function fieldChip(t, f, ph) {
  const v = t.fields && t.fields[f.id]; if (v == null || v === '') return ph && f.type === 'dropdown' ? h('span.chip.nov', { title: 'No ' + f.name.toLowerCase() + ' set' }, 'No ' + f.name.toLowerCase()) : null;
  if (f.type === 'dropdown') { const o = (f.options || []).find(o => o.id === v); return o ? h('span.chip', { class: '', style: { borderColor: colourOf(o.colour), color: colourOf(o.colour) } }, o.name) : null; }
  return null;
}
export function dueChip(t, ph) {
  if (!t.due_date) return ph ? h('span.dchip.nov', { title: 'No due date' }, icon('clock', 12), 'No date') : null; const done = St.isDone(t);
  return h('span.dchip', { class: dueClass(t.due_date, done) }, icon('clock', 12), fmtDate(t.due_date));
}
export function statusPill(t, onChange) {
  const s = St.status(t.status_id) || { name: '?', colour: 'grey' };
  const el = h('button.pill', { 'aria-label': 'Status: ' + s.name, on: { click: e => { e.stopPropagation(); if (!St.editor()) return; statusMenu(el, t); } } }, h('span.dot', { style: { background: colourOf(s.colour) } }), s.name);
  return el;
}
export function statusMenu(anchor, t) {
  selectPop(anchor, St.activeStatuses().map(s => ({ value: s.id, label: s.name, colour: colourOf(s.colour), sub: s.type === 'done' ? 'Done' : s.type === 'waiting' ? 'Waiting' : '' })), t.status_id, v => setStatus(t, v), { search: false });
}
export async function setStatus(t, sid, askSubs = true) {
  const target = St.status(sid); if (!target || +sid === +t.status_id) return;
  let completeSubs = false;
  if (target.type === 'done' && askSubs) {
    const open = kidsOf(t.id).filter(k => !St.isDone(k));
    if (open.length) {
      const a = await new Promise(res => { let r = null; openModal({ title: 'Complete subtasks?', body: h('p.sub', `${open.length} subtask${open.length > 1 ? 's are' : ' is'} still open.`), onClose: () => res(r), actions: [{ label: 'Just this task', onClick: () => { r = 'one'; } }, { label: 'Complete all', kind: 'primary', onClick: () => { r = 'all'; } }] }); });
      if (!a) return; completeSubs = a === 'all';
    }
  }
  const now = new Date().toISOString();
  const r = await cmd('task.set_status', { id: t.id, status_id: +sid, complete_subtasks: completeSubs }, {
    opt: optTask(t.id, { status_id: +sid, completed_at: target.type === 'done' ? now : null }),
    onBlocked: j => blockedModal(t, j)
  });
  return r;
}
// the cmd() optimistic hook signature is (ent,key,patch) after binding cid; wrap for readability
export const optTask = (id, patch) => o => o('tasks', id, patch);
export function blockedModal(t, j) {
  const ids = (j.detail && j.detail.blockers) || [];
  openModal({ title: "This task is blocked", body: h('div', h('p.sub', 'Finish these first:'), ids.map(id => { const b = St.task(id); return b ? h('div.sub-row', h('a.nm', { href: '#', on: { click: e => { e.preventDefault(); openTask(b.id); } } }, b.title)) : h('div.sub-row.hint', 'A task you can\'t see'); })), actions: [{ label: 'Close' }] });
}
export function toggleDone(t) {
  if (!St.editor()) return;
  if (St.isDone(t)) { const d = St.defaultStatus(); return d && setStatus(t, d.id); }
  const d = St.doneStatus(); return d && setStatus(t, d.id);
}
export function doneTick(t) {
  const d = St.isDone(t);
  return h('button.tick', { class: d ? 'done' : '', 'aria-label': d ? 'Mark not done' : 'Mark done', on: { click: e => { e.stopPropagation(); toggleDone(t); } } }, icon('check', 12));
}
export function assignPop(anchor, t, after) {
  const opts = [{ value: '', label: 'Unassigned', node: avatar(null, 20) }, ...St.editors().map(u => ({ value: u.id, label: u.name, node: avatar(u, 20) }))];
  selectPop(anchor, opts, t.assignee_id || '', v => { cmd('task.assign', { id: t.id, user_id: v || null }, { opt: optTask(t.id, { assignee_id: v || null }) }); after && after(); });
}
export function datePick(anchor, t, fieldName = 'due_date') {
  datePop(anchor, t[fieldName], v => cmd('task.update', { id: t.id, patch: { [fieldName]: v } }, { opt: optTask(t.id, { [fieldName]: v }) }));
}
// The task the keyboard shortcuts (A, D, Space, Enter) act on. Clicking a task's background sets it; so do the arrow keys.
export const cur = { id: null };
export function markCur() {
  document.querySelectorAll('.cur').forEach(e => e.classList.remove('cur'));
  if (cur.id == null) return;
  const n = document.querySelector('[data-tid="' + cur.id + '"]:not(.panel *)'); if (n) n.classList.add('cur');
}
export function setCur(id) { cur.id = id == null ? null : +id; markCur(); }
// Clicking a task: the title opens it, anywhere else on its background just selects it.
export const INTERACTIVE = 'button,input,textarea,select,a,.pill,.tick,.chip,.handle,.av';
export function taskClick(e, t) {
  if (e.target.closest(INTERACTIVE)) return;
  if (e.target.closest('.tt,.tx')) openTask(t.id); else setCur(t.id);
}
export const openTask = id => { cur.id = +id; const u = new URL(location.href); u.searchParams.set('task', id); history.pushState({}, '', u); window.dispatchEvent(new Event('basana:route')); };
export const closeTaskParam = () => { const u = new URL(location.href); u.searchParams.delete('task'); history.pushState({}, '', u); window.dispatchEvent(new Event('basana:route')); };

// ---------- cards ----------
// A task that is in no project is personal: only its owner and the collaborators added to it can see it.
export const isPersonal = t => !t.parent_id && !plcOf(t.id).length;
export function privBadge(t, long) {
  if (!isPersonal(t)) return null;
  const owner = St.user(t.owner_id || t.assignee_id) || {}, tip = `Private: only ${owner.name || 'the owner'} and the collaborators added to this task can see it. Add it to a Team project to share it.`;
  return h('span.dchip.priv', { title: tip }, icon('lock', 12), long ? 'Private. Only you and your collaborators can see this' : 'Private');
}
export function counts(t) {
  const i = idx(), out = [], s = i.sub.get(+t.id), c = i.com.get(+t.id), a = i.att.get(+t.id);
  // All three always show: coloured when there is something, grey when there isn't.
  out.push(h('span.dchip.b-sub', { class: s ? '' : 'zero', title: s ? `${s.done} of ${s.n} subtasks done` : 'No subtasks' }, icon('tasks', 12), s ? `${s.done}/${s.n}` : '0'));
  out.push(h('span.dchip.b-com', { class: c ? '' : 'zero', title: c ? (c === 1 ? '1 comment' : c + ' comments') : 'No comments' }, icon('mail', 12), c || 0));
  out.push(h('span.dchip.b-att', { class: a ? '' : 'zero', title: a ? (a === 1 ? '1 attachment' : a + ' attachments') : 'No attachments' }, icon('clip', 12), a || 0));
  return out;
}
export function flags(t) {
  const out = [];
  if ((t.blocked_by && t.blocked_by.length) || t.blocked_by_hidden) {
    const open = (t.blocked_by || []).some(b => { const x = St.task(b); return x && !St.isDone(x); }) || t.blocked_by_hidden;
    if (open) out.push(h('span.dchip.overdue', { title: 'Blocked' }, icon('lock', 12), 'Blocked'));
  }
  if (t.recurrence) out.push(h('span.dchip', { title: 'Repeats' }, icon('repeat', 12)));
  if (t.is_milestone) out.push(h('span.dchip', { title: 'Milestone' }, icon('diamond', 12)));
  return out;
}
export const badges = t => [...counts(t), ...flags(t)];
// Which Projects a Task is in, shown on My Tasks tiles: the first Project as a pill, "+N" for the rest.
// A personal Task (no Project) gets nothing; it already carries the Private badge.
function projectPills(t, withProject) {
  const ps = withProject ? plcOf(t.id).map(pl => St.project(pl.project_id)).filter(Boolean) : [], fl = flags(t);
  const first = ps.length ? (p => h('span.projpill', { title: ps.map(x => x.name).join(', ') }, p.visibility === 'private' ? icon('lock', 11) : h('span.dot', { style: { background: p.colour || '#6fbf73' } }), h('span.pn', p.name)))(ps[0]) : privBadge(t);
  if (!first && !fl.length) return null;
  // Project (or Private) on the left, state flags such as Blocked on the right, so neither can push the other onto a new line.
  return h('div.projrow', first, ps.length > 1 ? h('span.dchip', { title: ps.slice(1).map(x => x.name).join(', ') }, '+' + (ps.length - 1)) : null, h('span.grow'), fl);
}
export function taskCard(t, o = {}) {
  const pf = priorityField(), done = St.isDone(t), asg = t.assignee_id ? St.user(t.assignee_id) : null;
  // Every card has the same slots in the same order. Empty optional ones stay as greyed placeholders so cards line up.
  const card = h('div.tc', { class: done ? 'dn' : '', dataset: { tid: t.id }, tabindex: 0, role: 'button', on: { click: e => o.onClick ? o.onClick(e, t) : taskClick(e, t), keydown: e => { if (e.key === 'Enter') openTask(t.id); } } },
    h('div.row', doneTick(t), h('div.tt', t.title || '(untitled)')),
    projectPills(t, o.showProject),
    h('div.meta', done ? null : statusPill(t), dueChip(t, true)),
    h('div.meta', pf ? fieldChip(t, pf, true) : null, counts(t), h('span.grow'), asg ? avatar(asg, 22) : h('span.avph', { title: 'Unassigned' })));
  return card;
}

// ---------- creating ----------
export function parseQuick(text) {
  let title = text.trim(), due = null, assignee = null;
  const t0 = today();
  const m1 = title.match(/(?:^|\s)@([\w.'-]+(?:\s[\w'-]+)?)\s*$/);
  const phr = [[/\b(today)\b/i, () => t0], [/\b(tomorrow|tmrw)\b/i, () => addDays(t0, 1)], [/\bin (\d+) days?\b/i, m => addDays(t0, +m[1])],
  [/\bnext (mon|tue|wed|thu|fri|sat|sun)\w*\b/i, m => addDays(startOfWeek(t0), 7 + ['mon', 'tue', 'wed', 'thu', 'fri', 'sat', 'sun'].indexOf(m[1].toLowerCase()))],
  [/\b(mon|tue|wed|thu|fri|sat|sun)(?:day|sday|nesday|rsday|urday)?\b/i, m => { const w = ['mon', 'tue', 'wed', 'thu', 'fri', 'sat', 'sun'].indexOf(m[1].toLowerCase()); let d = addDays(startOfWeek(t0), w); if (d <= t0) d = addDays(d, 7); return d; }]];
  for (const [re, f] of phr) { const m = title.match(re); if (m) { due = f(m); title = title.replace(re, '').replace(/\s+/g, ' ').trim(); break; } }
  if (!due) { // forgiving: a misspelt "tomorrow" or "friday" on the end of the title still counts
    const parts = title.split(' '), last = parts[parts.length - 1]; if (parts.length > 1 && last.length >= 5 && /^[a-z]+$/i.test(last)) { const g = parseDateText(last); if (g.length) { due = g[0].date; title = parts.slice(0, -1).join(' '); } }
  }
  if (m1) { const u = St.editors().find(u => u.name.toLowerCase().startsWith(m1[1].toLowerCase())); if (u) { assignee = u.id; title = title.replace(m1[0], '').trim(); } }
  return { title, due, assignee };
}
export async function createTask(args, o = {}) {
  if (!args.title) return null;
  const r = await cmd('task.create', args);
  if (r.ok && r.result && r.result.kept_access) toast('Made for someone else, so you have been added as a collaborator and can still open it.');
  return r.ok ? r.result.id : null;
}
export function quickAddInput({ projectId, sectionId, personal, placeholder = 'Add task', onAdded, keep = true }) {
  const inp = h('input.in', { placeholder, 'aria-label': placeholder, title: 'Type a task name and press Enter. Add "fri" or "@name" for a due date or assignee.', dataset: { fk: 'qa:' + (projectId || 'p') + ':' + (sectionId || 's') }, on: { keydown: async e => {
    if (e.key === 'Escape') { inp.value = ''; inp.blur(); return; }
    if (e.key !== 'Enter') return; e.preventDefault(); e.stopPropagation();
    const q = parseQuick(inp.value); if (!q.title) return; inp.value = '';
    const args = { title: q.title };
    if (projectId) { args.project_id = projectId; if (sectionId) args.section_id = sectionId; if (q.assignee) args.assignee_id = q.assignee; }
    else args.assignee_id = q.assignee || S.me.uid;
    if (q.due) args.due_date = q.due;
    const id = await createTask(args); if (id && onAdded) onAdded(id); if (keep) inp.focus();
  } } });
  return inp;
}
export function newTaskModal({ projectId, sectionId } = {}) {
  const projects = all('projects').filter(p => !p.archived && St.canEditProject(p)).sort((a, b) => a.name.localeCompare(b.name));
  const title = h('input.in', { placeholder: 'What needs doing?' });
  const proj = h('select.in', h('option', { value: '' }, 'No project (personal task)'), projects.map(p => h('option', { value: p.id, selected: +p.id === +projectId }, p.name)));
  const sec = h('select.in');
  const fillSec = () => { sec.innerHTML = ''; all('sections').filter(s => +s.project_id === +proj.value).sort((a, b) => a.pos - b.pos).forEach(s => sec.append(h('option', { value: s.id, selected: +s.id === +sectionId }, s.name))); sec.parentElement.style.display = proj.value ? '' : 'none'; };
  const asg = h('select.in', h('option', { value: '' }, 'Unassigned'), St.editors().map(u => h('option', { value: u.id, selected: u.id === S.me.uid && !projectId }, u.name)));
  const due = dateField({ clearable: true });
  // Warn up front when a private task is being made for somebody else
  const note = h('div.hint', { style: { margin: '-4px 0 10px', display: 'none' } });
  const showNote = () => { const other = !proj.value && asg.value && asg.value !== S.me.uid; note.style.display = other ? '' : 'none'; if (other) note.textContent = 'This will be a private task owned by ' + St.uname(asg.value) + '. You will be added as a collaborator so you can still open it.'; };
  const body = h('div', field('Title', title), field('Project', proj), h('div', field('Section', sec)), h('div.row', { style: { alignItems: 'flex-start' } }, h('div.grow', field('Assignee', asg)), h('div.grow', field('Due', due))), note);
  setTimeout(fillSec, 0); proj.addEventListener('change', () => { fillSec(); showNote(); }); asg.addEventListener('change', showNote); setTimeout(showNote, 0);
  const go = async layer => {
    const q = parseQuick(title.value); if (!q.title) { toast('Give the task a title', { kind: 'error' }); return false; }
    const dv = due.getValue(); if (dv === undefined) { toast('I don’t understand that due date. Pick one from the suggestions or the calendar.', { kind: 'error' }); return false; }
    const args = { title: q.title }; if (proj.value) { args.project_id = +proj.value; if (sec.value) args.section_id = +sec.value; }
    if (asg.value || q.assignee) args.assignee_id = asg.value || q.assignee; if (dv) args.due_date = dv; else if (q.due) args.due_date = q.due;
    const id = await createTask(args); if (id) openTask(id);
  };
  const L = openModal({ title: 'New task', body, actions: [{ label: 'Cancel' }, { label: 'Add task', kind: 'primary', onClick: go }] });
  title.addEventListener('keydown', e => { if (e.key === 'Enter') { e.preventDefault(); go(L).then(r => r !== false && L.close()); } });
}
// Trash restore is open to the creator, assignee, owner, project members and admins. A task that only a collaborator can see can't be restored later.
export function canRestoreLater(t) {
  const me = S.me.uid; if (S.me.admin || t.parent_id) return true;
  if (t.creator_id === me || t.assignee_id === me || t.owner_id === me) return true;
  return plcOf(t.id).some(pl => { const p = St.project(pl.project_id); return !!p && p.role !== 'none'; });
}
export async function deleteTask(t) {
  if (!canRestoreLater(t) && !await confirmBox({ title: 'Delete this task?', body: 'You can see this task as a collaborator, so you will not be able to restore it from Trash afterwards. Only the Undo button that appears right after deleting will work.', confirmLabel: 'Delete', danger: true })) return { ok: false };
  const r = await cmd('task.delete', { id: t.id });
  if (r.ok) toast('Task moved to Trash', { undo: () => cmd('task.restore', { id: t.id }) });
  return r;
}
export function taskMenu(anchor, t) {
  const ed = St.editor();
  menu(anchor, [
    { label: 'Open', icon: 'right', onClick: () => openTask(t.id) },
    ed && { label: St.isDone(t) ? 'Mark not done' : 'Mark done', icon: 'check', onClick: () => toggleDone(t) },
    ed && { label: 'Duplicate', icon: 'copy', onClick: () => cmd('task.duplicate', { id: t.id, with_subtasks: true }) },
    { label: 'Copy link', icon: 'link', onClick: () => { navigator.clipboard && navigator.clipboard.writeText(location.origin + '/?task=' + t.id); toast('Link copied'); } },
    ed && { sep: true }, ed && { label: 'Delete', icon: 'trash', danger: true, onClick: () => deleteTask(t) }]);
}
