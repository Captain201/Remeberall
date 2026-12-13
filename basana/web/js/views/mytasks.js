// My Tasks (docs/08 section 6): the User's own arrangement, independent of Project sections.
import { h, clear, icon, avatar, menu, promptBox, confirmBox, toast, today } from '../core.js';
import * as St from '../store.js';
import { S, all, get, cmd, pref } from '../store.js';
import * as T from '../tasks.js';
import * as L from '../layouts.js';
import { ganttTab, sortPref, sortTasks, sortNote, sortMenu } from './project.js';

const mf = {}; // the filter bar's state (kept while you move around)
let layout = localStorage.getItem('basana.my.layout') || 'list', kind = 'all', rel = localStorage.getItem('basana.my.rel') || 'mine';
// How a Task relates to a person: assigned to them, followed by them, or they are a Collaborator on it.
// A personal task (in no project) you own is yours even with nobody assigned, so it can never drop out of sight.
const ownPersonal = (t, uid) => t.owner_id === uid && !t.parent_id && !T.plcOf(t.id).length;
const relOf = (t, uid) => ({ mine: t.assignee_id === uid || ownPersonal(t, uid), following: (t.followers || []).includes(uid), collab: (t.collabs || []).includes(uid) });
const REL = [['mine', 'Assigned to me', 'Tasks assigned to you'], ['following', 'Following', 'Tasks you follow to get updates on, but are not assigned to'], ['collab', 'Collaborating', 'Tasks you were added to as a collaborator, but are not assigned to'], ['all', 'Everything', 'All of the above together']];
const inRel = (t, uid, k) => { const r = relOf(t, uid); return k === 'mine' ? r.mine : k === 'following' ? r.following && !r.mine : k === 'collab' ? r.collab && !r.mine : r.mine || r.following || r.collab; };
export const title = () => { const u = new URLSearchParams(location.search).get('user'); return u && u !== S.me.uid ? St.uname(u) + "'s tasks" : 'My Tasks'; };
export function tasksFor(uid) {
  return all('tasks').filter(t => !t.parent_id || t.assignee_id === uid).filter(t => t.assignee_id === uid || ownPersonal(t, uid) || (T.plcOf(t.id).length === 0 && (t.collabs || []).includes(uid)));
}
const kindOf = t => { const pl = T.plcOf(t.id); if (!pl.length) return 'personal'; return pl.some(p => (St.project(p.project_id) || {}).visibility === 'team') ? 'team' : 'private'; };

export function render() {
  const showDone = !!pref('my_show_done', false);
  const qp = new URLSearchParams(location.search), who = qp.get('user') || S.me.uid, mine = who === S.me.uid, fq = qp.get('f');
  const sections = all('my_sections').sort((a, b) => a.pos - b.pos), inbox = sections.find(s => s.is_inbox) || sections[0];
  const slot = new Map(all('my_slots').map(s => [+s.task_id, s]));
  const rt = all('tasks').filter(t => !t.parent_id || t.assignee_id === who);
  const relCount = k => rt.filter(t => inRel(t, who, k) && !St.isDone(t)).length;
  let tasks = rt.filter(t => inRel(t, who, rel)).filter(t => kind === 'all' || (kind === 'private' ? kindOf(t) !== 'team' : kindOf(t) === kind));
  tasks = L.applyFilter(tasks, mf);
  const cutoff = Date.now() - 7 * 864e5;
  tasks = tasks.filter(t => showDone || !St.isDone(t) || (t.completed_at && new Date(t.completed_at).getTime() > cutoff && false));
  if (fq === 'overdue') tasks = tasks.filter(t => t.due_date && t.due_date < today() && !St.isDone(t));
  const secOf = t => { const s = slot.get(+t.id); return s && sections.some(x => +x.id === +s.my_section_id) ? +s.my_section_id : inbox ? +inbox.id : 0; };
  const sortKey = { id: 'my' }, sorts = sortPref(sortKey); // view-only sort, same as projects (pref sort_my)
  const groups = sections.map(s => { const list = tasks.filter(t => secOf(t) === +s.id).sort((a, b) => { const pa = (slot.get(+a.id) || {}).pos ?? 1e12, pb = (slot.get(+b.id) || {}).pos ?? 1e12; return pa - pb || b.id - a.id; }), so = sorts[s.id]; return { s, sort: so || null, tasks: so ? sortTasks(list, so) : list }; });
  const edit = St.editor() && mine;
  if (!['list', 'board', 'timeline', 'overview'].includes(layout)) layout = 'list';
  const onDrop = (tid, key, before, after) => {
    if (sorts[key]) { const t = St.task(tid); if (t && secOf(t) === +key) return toast('This section is sorted. Choose Sort by, Manual to reorder by hand.'); before = after = null; }
    const a = { task_id: tid, my_section_id: +key }; if (before) a.before = before; else if (after) a.after = after;
    cmd('myslot.set', a, { opt: o => { const cur = get('my_slots', tid); const pos = (id) => (get('my_slots', id) || {}).pos; const b = before && pos(before), c = after && pos(after); const np = b != null && c != null ? (b + c) / 2 : b != null ? b - 500 : c != null ? c + 500 : 1000; o('my_slots', tid, { task_id: tid, id: tid, my_section_id: +key, pos: np }); } });
  };
  const sortItem = (s, anchor) => ({ label: 'Sort by…', icon: 'list', onClick: () => setTimeout(() => sortMenu(sortKey, s.id)(anchor), 0) });
  const secMenu = s => anchor => menu(anchor, s.is_inbox ? [sortItem(s, anchor), { label: 'Add section after', icon: 'plus', onClick: async () => { const v = await promptBox({ title: 'New section' }); if (v) cmd('mysection.create', { name: v, after: s.id }); } }] : [
    { label: 'Rename', icon: 'edit', onClick: async () => { const v = await promptBox({ title: 'Rename section', value: s.name }); if (v) cmd('mysection.rename', { id: s.id, name: v }); } },
    sortItem(s, anchor),
    { label: 'Add section after', icon: 'plus', onClick: async () => { const v = await promptBox({ title: 'New section' }); if (v) cmd('mysection.create', { name: v, after: s.id }); } },
    { label: 'Delete section', icon: 'trash', danger: true, onClick: async () => { if (await confirmBox({ title: 'Delete “' + s.name + '”?', body: 'Its tasks move back to Recently assigned.', confirmLabel: 'Delete', danger: true })) cmd('mysection.delete', { id: s.id }); } }]);
  const addSec = async () => { const v = await promptBox({ title: 'New section' }); if (v) cmd('mysection.create', { name: v }); };
  const adder = s => ({ add: edit, personal: true, onAdded: id => { if (!s.is_inbox) cmd('myslot.set', { task_id: id, my_section_id: s.id }); } });
  const wrap = h('div', { style: { display: 'flex', flexDirection: 'column', height: '100%' } });
  const repaint = () => window.dispatchEvent(new Event('basana:sel'));
  const TABS = [['board', 'board', 'Board'], ['list', 'list', 'List'], ['timeline', 'gantt', 'Timeline'], ['overview', 'info', 'Overview']];
  const SCOPE = { all: ['All', 'Every task'], personal: ['Personal', 'Tasks that are in no project'], team: ['Team', 'Tasks in a Team project, visible to every editor'], private: ['Private', 'Tasks only you and people you added can see: personal tasks and tasks only in private projects'] };
  // Same shape as a project header: people/scope row, then tabs with the actions on the right.
  wrap.append(h('div.ph2', h('div.r1',
    h('div.seg.relseg', { role: 'tablist' }, REL.map(([k, l, tip]) => h('button', { class: rel === k ? 'on' : '', title: tip, on: { click: () => { rel = k; localStorage.setItem('basana.my.rel', k); repaint(); } } }, l, ' ', h('span.hint', String(relCount(k)))))),
    !mine ? h('span.chip', { style: { cursor: 'default' } }, 'Viewing ' + St.uname(who)) : null, h('span.grow'),
    h('div.scope', Object.entries(SCOPE).map(([k, [l, tip]]) => h('button.chip', { class: kind === k ? 'on' : '', title: tip, on: { click: () => { kind = k; repaint(); } } }, l)))),
    h('div.trow', h('div.tabs', TABS.map(([k, ic, l]) => h('button', { class: layout === k ? 'on' : '', on: { click: () => { layout = k; localStorage.setItem('basana.my.layout', k); repaint(); } } }, icon(ic, 14), l))), h('span.grow'),
      mine && St.editor() ? h('a.chip', { href: '/automations', title: 'Automations that run for tasks assigned to you and your personal tasks' }, icon('bolt', 12), 'Automations') : null,
      layout !== 'overview' ? L.showDoneChip(showDone, () => cmd('pref.set', { key: 'my_show_done', value: !showDone })) : null)));
  if (layout !== 'overview') {
    const saved = all('saved_filters').filter(x => +x.project_id === 0);
    wrap.append(L.filterBar(mf, repaint, { saved, members: St.editors(), onApply: spec => { Object.keys(mf).forEach(k => delete mf[k]); Object.assign(mf, spec); repaint(); },
      onSave: async () => { const n = await promptBox({ title: 'Save filter', label: 'Name' }); if (n) cmd('filter.save', { project_id: 0, name: n, spec: { ...mf } }); }, onDeleteSaved: x => cmd('filter.delete', { id: x.id }) }));
  }
  const body = h('div', { style: { flex: 1, minHeight: 0, overflow: layout === 'list' || layout === 'overview' ? 'auto' : 'hidden' } });
  if (layout === 'overview') { body.append(overview(rt.filter(t => inRel(t, who, rel)).filter(t => kind === 'all' || (kind === 'private' ? kindOf(t) !== 'team' : kindOf(t) === kind)))); wrap.append(body); return wrap; }
  if (layout === 'timeline') { body.append(ganttTab(null, mf, edit, groups, false)); wrap.append(body); const bb = L.bulkBar(); if (bb) wrap.append(bb); return wrap; }
  if (!tasks.length && !groups.some(g => g.tasks.length)) body.append(h('div.empty', icon('check', 28), h('p', '' + (rel === 'following' ? 'You are not following any tasks. Open a task and choose Follow to get its updates here.' : rel === 'collab' ? 'You are not a collaborator on any tasks.' : 'Nothing here. Add a task below or ask a teammate to assign you one.') + '')));
  if (layout === 'board') { const cols = groups.map(g => ({ key: g.s.id, title: g.s.name, tasks: g.tasks, moveId: g.s.id, ...adder(g.s), menu: edit ? secMenu(g.s) : null, ...sortNote(sortKey, g, edit) })); const b = L.board(cols, { onDrop, onMoveSection: a => cmd('mysection.move', a), addSection: addSec, hideDone: false, canEdit: edit, showProject: true }); body.append(b); b.style.height = '100%'; }
  else body.append(L.list(groups.map(g => ({ key: 'my' + g.s.id, zoneKey: g.s.id, title: g.s.name, tasks: g.tasks, keepSubs: true, moveId: g.s.id, ...adder(g.s), menu: edit ? secMenu(g.s) : null, ...sortNote(sortKey, g, edit) })).map(g => g), { onDrop: (tid, key, b, a, nest) => nest ? cmd('task.reparent', { id: tid, parent_id: nest }) : onDrop(tid, String(key).replace('my', ''), b, a), onMoveSection: a => cmd('mysection.move', a), canEdit: edit, showProject: true, addSection: addSec }));
  wrap.append(body); const bb = L.bulkBar(); if (bb) wrap.append(bb); return wrap;
}

// A summary of the tasks in view: progress, what is due next, and where the work sits.
function overview(ts) {
  const done = ts.filter(St.isDone), open = ts.filter(t => !St.isDone(t)), t0 = today();
  const od = open.filter(t => t.due_date && t.due_date < t0), pct = ts.length ? Math.round(done.length * 100 / ts.length) : 0;
  const next = open.filter(t => t.due_date).sort((a, b) => a.due_date.localeCompare(b.due_date)).slice(0, 8);
  const byStatus = St.activeStatuses().map(s => ({ s, n: open.filter(t => +t.status_id === +s.id).length })).filter(x => x.n);
  const byProj = new Map(); open.forEach(t => { const pl = T.plcOf(t.id); (pl.length ? pl : [null]).forEach(x => { const k = x ? x.project_id : 0; byProj.set(k, (byProj.get(k) || 0) + 1); }); });
  const projRows = [...byProj.entries()].sort((a, b) => b[1] - a[1]).slice(0, 8);
  return h('div.pad-v', h('div.dgrid',
    h('div.card.w-m', h('h3', 'Progress'), h('div.row', h('div', { style: { fontSize: '32px', fontWeight: 600 } }, pct + '%'), h('div.grow', h('div.pbar', h('i', { style: { width: pct + '%' } })), h('div.hint', `${done.length} of ${ts.length} done` + (od.length ? ` · ${od.length} overdue` : ''))))),
    h('div.card.w-m', h('h3', 'Due next'), next.length ? next.map(t => h('div.drow', { on: { click: () => T.openTask(t.id) } }, T.doneTick(t), h('span.tt', t.title), T.dueChip(t))) : h('div.hint', 'Nothing with a due date.')),
    h('div.card.w-m', h('h3', 'By status'), byStatus.length ? byStatus.map(x => h('div.drow', h('span.tt', x.s.name), h('span.hint', String(x.n)))) : h('div.hint', 'No open tasks.')),
    h('div.card.w-m', h('h3', 'By project'), projRows.length ? projRows.map(([pid, n]) => h('div.drow', h('span.tt', pid ? (St.project(pid) || { name: 'Project' }).name : 'Personal (no project)'), h('span.hint', String(n)))) : h('div.hint', 'No open tasks.'))));
}
