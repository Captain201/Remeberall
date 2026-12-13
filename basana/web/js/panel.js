// Task panel: slide-over (desktop), sheet (mobile). URL ?task=ID. docs/07 section 6.
import { h, $, clear, icon, avatar, pill, menu, selectPop, datePop, openModal, confirmBox, promptBox, toast, fmtDate, fmtTime, ago, fmtSize, md, debounce, colourOf, today, dueClass, field, pushLayer, popLayer, DAYS } from './core.js';
import * as St from './store.js';
import { S, all, get, cmd, cmds, getJSON, pref } from './store.js';
import * as T from './tasks.js';
import { attachFiles, attachThread, googleReady, mailUrl } from './google.js';
import { openFile, canPreview, viewUrl, downloadUrl } from './viewer.js';

let el = null, curId = null, layer = null, pendingRender = false, actCache = { id: 0, rows: [], loaded: false }, filterComments = null; // null = not read yet. Timeline shows comments only unless the person chose All
const drafts = new Map();

export function sync() {
  const id = +new URL(location.href).searchParams.get('task') || 0;
  if (!id) { if (el) closePanel(true); return; }
  if (id !== curId) { open(id); } else render();
}
function open(id) {
  const first = !el; curId = id; actCache = { id, rows: [], loaded: false };
  if (!el) {
    el = h('aside.panel', { role: 'dialog', 'aria-label': 'Task', 'aria-modal': 'false' });
    document.body.append(el);
    layer = pushLayer({ close: () => T.closeTaskParam(), el });
    requestAnimationFrame(() => el.classList.add('in'));
  }
  render(true);
  getJSON('/api/activity?task=' + id).then(r => { if (curId === id) { actCache = { id, rows: r || [], loaded: true }; render(); } });
}
function closePanel() {
  if (!el) return; const e = el; el = null; curId = null; e.classList.remove('in'); setTimeout(() => e.remove(), 320); if (layer) { popLayer(layer); layer = null; }
}
export const isOpen = () => !!el;
export function refresh() { if (el) render(); }
export function refreshActivity() { if (!el) return; const id = curId; getJSON('/api/activity?task=' + id).then(r => { if (curId === id && r) { actCache = { id, rows: r, loaded: true }; render(); } }); }

// Only hold off repainting while something half-typed would be lost. An empty focused box (e.g. the comment box right after posting) must not block the new comment from showing.
function editingInside() { const a = document.activeElement; if (!el || !a || !el.contains(a)) return false; if (a.tagName === 'SELECT') return true; return /^(INPUT|TEXTAREA)$/.test(a.tagName) && a.type !== 'checkbox' && !!a.value; }
function render(force) {
  if (!el) return;
  if (!force && editingInside()) { if (!pendingRender) { pendingRender = true; el.addEventListener('focusout', () => setTimeout(() => { pendingRender = false; if (!editingInside()) render(); }, 60), { once: true }); } return; }
  const t = St.task(curId);
  const scroll = $('.body', el) ? $('.body', el).scrollTop : 0;
  const refocus = document.activeElement && el.contains(document.activeElement) && document.activeElement.dataset ? document.activeElement.dataset.fk : '';
  clear(el);
  if (!t) { el.append(h('div.ph3', h('span.grow'), h('button.ib', { 'aria-label': 'Close', on: { click: T.closeTaskParam } }, icon('x'))), h('div.body', h('div.empty', icon('lock', 28), h('p', 'This task is no longer available to you.'), h('button.btn.secondary', { on: { click: T.closeTaskParam } }, 'Close')))); return; }
  const ed = St.editor(), done = St.isDone(t), blockers = openBlockers(t);
  el.append(
    h('div.ph3', T.statusPill(t), ed ? h('button.btn.sm', { class: done ? 'secondary' : 'primary', on: { click: () => T.toggleDone(t) } }, icon('check', 14), done ? 'Done' : 'Mark done') : h('span.chip', 'View only'),
      h('span.grow'), h('button.ib', { 'aria-label': 'More', on: { click: e => T.taskMenu(e.currentTarget, t) } }, icon('more')), h('button.ib', { 'aria-label': 'Close panel', on: { click: T.closeTaskParam } }, icon('x'))),
    h('div.body', titleEl(t, ed), blockers.length || t.blocked_by_hidden ? h('div.blockbar', icon('lock', 14), ' Blocked by ', blockers.map(b => b.title).join(', ') || 'a task you can\'t see') : null,
      fieldsGrid(t, ed), descEl(t, ed), subtasksEl(t, ed), depsEl(t, ed), linkedEl(t, ed), timelineEl(t, ed)));
  $('.body', el).scrollTop = scroll;
  if (refocus) { const n = el.querySelector('[data-fk="' + refocus + '"]'); if (n) n.focus(); }
}
const openBlockers = t => (t.blocked_by || []).map(St.task).filter(b => b && !St.isDone(b));

function titleEl(t, ed) {
  const ta = h('textarea.ttl', { rows: 1, value: t.title, readonly: !ed, 'aria-label': 'Task title' });
  const fit = () => { ta.style.height = 'auto'; ta.style.height = ta.scrollHeight + 'px'; };
  const save = () => { const v = ta.value.trim(); if (v && v !== t.title) cmd('task.update', { id: t.id, patch: { title: v } }, { opt: T.optTask(t.id, { title: v }) }); else ta.value = t.title; };
  ta.addEventListener('input', fit); ta.addEventListener('blur', save);
  ta.addEventListener('keydown', e => { if (e.key === 'Enter') { e.preventDefault(); ta.blur(); } if (e.key === 'Escape') { ta.value = t.title; ta.blur(); e.stopPropagation(); } });
  setTimeout(fit, 0); return ta;
}

function chipBtn(label, onClick, ic, cls = '') { return h('button.chip.add', { class: cls, on: { click: onClick } }, ic ? icon(ic, 12) : null, label); }
function fieldsGrid(t, ed) {
  const g = h('div.fgrid');
  const TIPS = { 'Assignee': 'The one person responsible for doing this task. It appears in their My Tasks.', 'Due date': 'When the task needs to be finished. Drives reminders, overdue warnings and the calendar.',
    'Start date': 'When work begins. On the Timeline the bar runs from the start date to the due date; without one the task shows as a single marker on its due date. Repeating tasks also count from it.',
    'Projects': 'The projects this task appears in. A task can live in several projects and keeps one section in each.', 'Collaborators': 'People who can see and help with this task without being assigned. For tasks in private projects they also gain access to this task.',
    'Followers': 'People who get notified about comments and changes on this task. Following does not give access.', 'Priority': 'How urgent this is. Shown on cards and usable in filters and automations.',
    'Repeats': 'Create the next copy of this task automatically when this one is completed (or on a schedule).', 'Milestone': 'Marks this task as a milestone: a key date or deliverable shown as a diamond on the Timeline.' };
  const row = (l, c) => g.append(h('label', { title: TIPS[l] || l }, l), h('div.row.wrap', c));
  const asg = St.user(t.assignee_id);
  row('Assignee', h('button.chip', { class: asg ? '' : 'unset', on: { click: e => ed && T.assignPop(e.currentTarget, t) } }, avatar(asg, 18), asg ? asg.name : 'Unassigned'));
  row('Due date', [h('button.chip', { class: t.due_date ? dueClass(t.due_date, St.isDone(t)) : 'unset', on: { click: e => ed && T.datePick(e.currentTarget, t, 'due_date') } }, icon('clock', 12), t.due_date ? fmtDate(t.due_date) : 'No date'),
  t.start_date ? null : (ed ? chipBtn('Add start', e => T.datePick(e.currentTarget, t, 'start_date'), 'plus') : null)]);
  if (t.start_date) row('Start date', h('button.chip', { on: { click: e => ed && T.datePick(e.currentTarget, t, 'start_date') } }, icon('calendar', 12), fmtDate(t.start_date)));
  // projects
  const pls = T.plcOf(t.id);
  const pc = pls.map(p => { const pr = St.project(p.project_id), sc = get('sections', p.section_id); if (!pr) return null;
    return h('span.chip', { style: { cursor: 'default' } }, h('span.dot', { style: { background: pr.colour || 'var(--green)' } }), h('a', { href: '/p/' + pr.id, style: { color: 'inherit', textDecoration: 'none' }, on: { click: e => { e.preventDefault(); window.basanaGo('/p/' + pr.id); } } }, pr.name), sc ? h('span.hint', '· ' + sc.name) : null,
      ed ? h('button.ib', { style: { width: '18px', height: '18px' }, 'aria-label': 'Remove from ' + pr.name, on: { click: async () => { if (!keepsAccess(t, { dropProject: pr.id }) && !await confirmLoseAccess('Removing it from ' + pr.name + ' is the only way you can see this task.')) return; cmd('task.unplace', { id: t.id, project_id: pr.id }); } } }, icon('x', 12)) : null); });
  row('Projects', [pc, !t.parent_id && ed ? chipBtn('Add to project', e => addToProject(e.currentTarget, t), 'plus') : null, T.privBadge(t, true)]);
  row('Collaborators', [(t.collabs || []).length ? h('span.stack', (t.collabs || []).map(u => avatar(St.user(u), 22))) : null, ed ? chipBtn('Add', e => peoplePick(e.currentTarget, t, 'collabs'), 'plus') : null]);
  const me = S.me.uid, following = (t.followers || []).includes(me);
  row('Followers', [(t.followers || []).filter(u => u !== me).map(u => { const us = St.user(u) || {}; return h('span.chip', { style: { cursor: 'default' } }, avatar(us, 18), us.name || 'Someone', ed ? h('button.ib', { style: { width: '18px', height: '18px' }, 'aria-label': 'Remove ' + (us.name || 'follower'), title: 'Stop ' + (us.name || 'them') + ' following this task', on: { click: () => cmd('task.unfollow', { id: t.id, user_id: u }) } }, icon('x', 12)) : null); }), following ? h('span.stack', avatar(St.user(me), 22)) : null, ed ? chipBtn(following ? 'Unfollow' : 'Follow', () => cmd(following ? 'task.unfollow' : 'task.follow', { id: t.id, user_id: me }), following ? 'x' : 'plus') : null]);
  all('fields').filter(f => !f.retired).sort((a, b) => a.pos - b.pos).forEach(f => row(f.name, fieldEditor(t, f, ed)));
  const rec = t.recurrence; row('Repeats', h('button.chip', { class: rec ? '' : 'unset', on: { click: e => ed && recurrenceModal(t) } }, icon('repeat', 12), rec ? recText(rec) : 'Never'));
  row('Milestone', h('button.sw', { class: t.is_milestone ? 'on' : '', 'aria-label': 'Milestone', 'aria-pressed': !!t.is_milestone, on: { click: () => ed && cmd('task.update', { id: t.id, patch: { is_milestone: !t.is_milestone } }, { opt: T.optTask(t.id, { is_milestone: !t.is_milestone }) }) } }));
  const by = t.creator_id ? (String(t.creator_id).startsWith('automation:') ? 'an automation' : St.uname(t.creator_id)) : '';
  const when = t.created_at ? new Date(t.created_at).toLocaleString('en-AU', { weekday: 'short', day: 'numeric', month: 'short', year: 'numeric', hour: 'numeric', minute: '2-digit' }) : '';
  if (when) row('Created', h('span.created', { title: 'When this task was created and by whom' }, when, by ? [' by ', h('b', by)] : ''));
  return g;
}
export const recText = r => { const u = { day: 'day', week: 'week', month: 'month', year: 'year' }[r.unit] || r.unit; const wk = r.unit === 'week' && r.weekdays && r.weekdays.length ? ' on ' + r.weekdays.map(d => DAYS[(d + 6) % 7]).join(', ') : ''; return (r.every > 1 ? `Every ${r.every} ${u}s` : `Every ${u}`) + wk + (r.mode === 'schedule' ? ' (on schedule)' : ' (after done)'); };
function recurrenceModal(t) {
  const r = t.recurrence || { every: 1, unit: 'week', weekdays: [], mode: 'on_done' };
  const every = h('input.in', { type: 'number', min: 1, max: 365, value: r.every, style: { width: '80px' } });
  const unit = h('select.in', ['day', 'week', 'month', 'year'].map(u => h('option', { value: u, selected: u === r.unit }, u + '(s)')));
  const wd = new Set(r.weekdays || []); const wdBox = h('div.row.wrap');
  const drawWd = () => { clear(wdBox); wdBox.style.display = unit.value === 'week' ? '' : 'none'; [1, 2, 3, 4, 5, 6, 0].forEach(d => wdBox.append(h('button.chip', { class: wd.has(d) ? 'on' : '', on: { click: e => { wd.has(d) ? wd.delete(d) : wd.add(d); e.currentTarget.classList.toggle('on'); } } }, DAYS[(d + 6) % 7]))); };
  unit.addEventListener('change', drawWd); drawWd();
  const mode = h('select.in', h('option', { value: 'on_done', selected: r.mode !== 'schedule' }, 'When I complete it'), h('option', { value: 'schedule', selected: r.mode === 'schedule' }, 'On a fixed schedule'));
  openModal({ title: 'Repeat task', body: h('div', h('div.row', 'Every', every, unit), field('Days', wdBox), field('Create the next one', mode), h('p.hint', 'The next copy keeps the same people and fields, and gets new dates.')),
    actions: [{ label: 'Never repeat', onClick: () => cmd('task.update', { id: t.id, patch: { recurrence: null } }) }, { label: 'Save', kind: 'primary', onClick: async () => { const x = await cmd('task.update', { id: t.id, patch: { recurrence: { every: +every.value, unit: unit.value, weekdays: unit.value === 'week' ? [...wd] : [], mode: mode.value } } }); return x.ok; } }] });
}
function fieldEditor(t, f, ed) {
  const v = t.fields && t.fields[f.id];
  const set = val => cmd('task.set_field', { id: t.id, field_id: f.id, value: val }, { opt: T.optTask(t.id, { fields: { ...t.fields, [f.id]: val } }) });
  if (f.type === 'dropdown') { const o = (f.options || []).find(o => o.id === v); return h('button.chip', { class: o ? '' : 'unset', on: { click: e => ed && selectPop(e.currentTarget, [{ value: '', label: 'None' }, ...(f.options || []).map(o => ({ value: o.id, label: o.name, colour: colourOf(o.colour) }))], v || '', x => set(x || null), { search: false }) } }, o ? h('span.dot', { style: { background: colourOf(o.colour) } }) : null, o ? o.name : 'None'); }
  if (f.type === 'multi') { const sel = Array.isArray(v) ? v : []; return h('button.chip', { class: sel.length ? '' : 'unset', on: { click: e => ed && selectPop(e.currentTarget, (f.options || []).map(o => ({ value: o.id, label: o.name, colour: colourOf(o.colour) })), sel, (x) => { const n = new Set(sel); n.has(x) ? n.delete(x) : n.add(x); set([...n]); }, { multi: true, search: false }) } }, sel.length ? sel.map(id => ((f.options || []).find(o => o.id === id) || {}).name).join(', ') : 'None'); }
  if (f.type === 'person') { const u = St.user(v); return h('button.chip', { class: u ? '' : 'unset', on: { click: e => ed && selectPop(e.currentTarget, [{ value: '', label: 'None' }, ...St.editors().map(u => ({ value: u.id, label: u.name, node: avatar(u, 20) }))], v || '', x => set(x || null)) } }, u ? avatar(u, 18) : null, u ? u.name : 'None'); }
  if (f.type === 'date') return h('button.chip', { class: v ? '' : 'unset', on: { click: e => ed && datePop(e.currentTarget, v, x => set(x)) } }, v ? fmtDate(v) : 'No date');
  const inp = h('input.in', { value: v ?? '', type: f.type === 'number' ? 'number' : 'text', readonly: !ed, style: { maxWidth: '260px' } });
  inp.addEventListener('change', () => set(inp.value === '' ? null : f.type === 'number' ? +inp.value : inp.value)); return inp;
}
function addToProject(anchor, t) {
  const have = new Set(T.plcOf(t.id).map(p => +p.project_id));
  const opts = all('projects').filter(p => !p.archived && !have.has(+p.id) && St.canEditProject(p)).map(p => ({ value: p.id, label: p.name, colour: p.colour || '#6fbf73', sub: p.visibility === 'private' ? 'Private' : '' }));
  selectPop(anchor, opts, '', async pid => {
    const p = St.project(pid), prv = p.visibility === 'private';
    if (prv && T.plcOf(t.id).some(x => (St.project(x.project_id) || {}).visibility === 'team')) { if (!await confirmBox({ title: 'Add to a private project?', body: 'People who can only see the team project will not see it in the private one, but anyone in the private project can see this task.', confirmLabel: 'Add' })) return; }
    const sec = all('sections').filter(s => +s.project_id === +pid).sort((a, b) => a.pos - b.pos)[0];
    cmd('task.place', { id: t.id, project_id: +pid, section_id: sec ? sec.id : null });
  });
}
// Would this person still be able to open the task if they lost one route to it? Only counts routes we can be sure of.
function keepsAccess(t, { dropCollab = false, dropProject = 0 } = {}) {
  const me = S.me.uid;
  if (t.owner_id === me || (t.creator_id === me && t.owner_id)) return true; // creators keep access to personal tasks they made
  if (!dropCollab && (t.collabs || []).includes(me)) return true;
  return T.plcOf(t.id).some(pl => { if (+pl.project_id === +dropProject) return false; const p = St.project(pl.project_id); return !!p && (p.visibility === 'team' ? St.editor() : p.role !== 'none'); });
}
async function confirmLoseAccess(what) {
  return confirmBox({ title: 'You will lose access to this task', body: what + ' After this you will not be able to see or open the task, and it will disappear from your lists. Someone with access would need to add you back.', confirmLabel: 'Remove me', danger: true });
}
function peoplePick(anchor, t, key) {
  const cur = t[key] || [];
  selectPop(anchor, St.editors().map(u => ({ value: u.id, label: u.name, node: avatar(u, 20) })), cur, async uid => {
    if (cur.includes(uid)) {
      if (key === 'collabs' && uid === S.me.uid && !keepsAccess(t, { dropCollab: true }) && !await confirmLoseAccess('You are removing yourself as a collaborator, and that is how you can see this task.')) return;
      return cmd('task.remove_collab', { id: t.id, user_id: uid });
    }
    return cmd('task.add_collab', { id: t.id, user_id: uid });
  }, { multi: true });
}

function descEl(t, ed) {
  const ta = h('textarea.in', { rows: 4, value: t.description || '', readonly: !ed, placeholder: ed ? 'Add a description. **bold**, _italic_, `code`, - lists, links' : '', 'aria-label': 'Description' });
  const save = () => { if (ta.value !== (St.task(t.id) || {}).description) cmd('task.update', { id: t.id, patch: { description: ta.value } }, { opt: T.optTask(t.id, { description: ta.value }), quiet: false }); };
  const idle = debounce(save, 1000); ta.addEventListener('input', idle); ta.addEventListener('blur', () => { idle.cancel(); save(); });
  return h('div.sect', h('h4', 'Description'), ta);
}
function subtasksEl(t, ed) {
  const kids = T.kidsOf(t.id), done = kids.filter(St.isDone).length;
  const list = h('div', kids.map(k => h('div.sub-row', T.doneTick(k), h('span.nm', { class: St.isDone(k) ? 'mute' : '', on: { click: () => T.openTask(k.id) } }, k.title), k.assignee_id ? avatar(St.user(k.assignee_id), 20) : null, T.dueChip(k))));
  const add = ed ? h('input.in', { placeholder: 'Add a subtask', 'aria-label': 'Add a subtask', on: { keydown: async e => { if (e.key !== 'Enter') return; e.preventDefault(); const v = e.target.value.trim(); if (!v) return; e.target.value = ''; await cmd('task.create', { title: v, parent_id: t.id }); setTimeout(() => { const i = $('input[aria-label="Add a subtask"]', el); i && i.focus(); }, 120); } } }) : null;
  return h('div.sect', h('h4', 'Subtasks', kids.length ? h('span.hint', `${done}/${kids.length}`) : null), list, add);
}
function depsEl(t, ed) {
  const blocking = all('tasks').filter(x => (x.blocked_by || []).includes(t.id));
  const row = (x, rm) => h('div.sub-row', T.doneTick(x), h('span.nm', { on: { click: () => T.openTask(x.id) } }, x.title), rm && ed ? h('button.ib', { 'aria-label': 'Remove dependency', on: { click: rm } }, icon('x', 14)) : null);
  const by = (t.blocked_by || []).map(St.task).filter(Boolean);
  // Both directions use the same command: "blocked by" picks the blocker, "blocking" picks the dependent.
  const pick = (anchor, skip, done) => { const opts = all('tasks').filter(x => x.id !== t.id && !skip.includes(x.id)).sort((a, b) => a.title.localeCompare(b.title)).slice(0, 400).map(x => ({ value: x.id, label: x.title, sub: (St.project((T.plcOf(x.id)[0] || {}).project_id) || {}).name || '' })); selectPop(anchor, opts, '', done, { placeholder: 'Find a task' }); };
  const addBy = ed ? chipBtn('Add blocked by', e => pick(e.currentTarget, t.blocked_by || [], id => cmd('task.add_dep', { blocker_id: +id, dependent_id: t.id })), 'plus') : null;
  const addBlocking = ed ? chipBtn('Add blocking', e => pick(e.currentTarget, blocking.map(x => x.id), id => cmd('task.add_dep', { blocker_id: t.id, dependent_id: +id })), 'plus') : null;
  return h('div.sect', h('h4', 'Dependencies'), by.length ? h('div.hint', 'Blocked by') : null, by.map(x => row(x, () => cmd('task.remove_dep', { blocker_id: x.id, dependent_id: t.id }))), blocking.length ? h('div.hint', 'Blocking') : null, blocking.map(x => row(x, () => cmd('task.remove_dep', { blocker_id: t.id, dependent_id: x.id }))), h('div.row', { style: { gap: '6px', flexWrap: 'wrap' } }, addBy, addBlocking));
}
function linkedEl(t, ed) {
  const g = get('google', 'google') || {}, files = all('linked_files').filter(f => +f.task_id === +t.id), threads = all('linked_threads').filter(x => +x.task_id === +t.id), atts = all('attachments').filter(a => +a.task_id === +t.id).sort((a, b) => a.id - b.id);
  const sec = h('div.sect', h('h4', 'Files and email'));
  atts.forEach(a => sec.append(h('div.fileline', icon('file', 16), a.removed ? h('div.grow.mute', `${a.filename} was removed${a.removed_note ? ': ' + a.removed_note : ''}`) : h('div.grow', h('a.fname', { href: viewUrl(a), target: canPreview(a) ? null : '_blank', rel: 'noopener', title: canPreview(a) ? 'Preview this file' : 'Open in your browser', on: { click: e => { if (e.ctrlKey || e.metaKey || e.shiftKey || e.button) return; if (canPreview(a)) { e.preventDefault(); openFile(a, atts); } } } }, a.filename), h('div.hint', fmtSize(a.size) + ' · ' + St.uname(a.user_id) + ' · ' + ago(a.at))),
    a.removed ? null : h('a.ib', { href: downloadUrl(a), download: a.filename, 'aria-label': 'Download ' + a.filename, title: 'Download' }, icon('dl', 14)),
    ed && !a.removed ? h('button.ib', { 'aria-label': 'Remove file', on: { click: async () => { if (await confirmBox({ title: 'Remove this file?', body: a.filename, confirmLabel: 'Remove', danger: true })) cmd('attachment.delete', { id: a.id }); } } }, icon('trash', 14)) : null)));
  files.forEach(f => sec.append(h('div.fileline', f.icon_url ? h('img', { src: f.icon_url, width: 16, height: 16, alt: '' }) : icon('file', 16), h('div.grow', h('a', { href: f.url, target: '_blank', rel: 'noopener noreferrer' }, f.name), h('div.hint', 'Google Drive')), ed ? h('button.ib', { 'aria-label': 'Unlink', on: { click: () => cmd('link.remove_file', { id: f.id }) } }, icon('x', 14)) : null)));
  threads.forEach(x => sec.append(h('div.fileline', icon('mail', 16), h('div.grow', h('a', { href: mailUrl(x.url) || '#', target: '_blank', rel: 'noopener noreferrer' }, x.subject || 'Email thread'), h('div.hint', (x.state !== 'ok' ? (x.state_detail || 'Not syncing') + ' · ' : '') + `${x.message_count || 0} messages` + (x.last_message_at ? ' · last ' + ago(x.last_message_at) : ''))),
    ed ? h('button.ib', { 'aria-label': 'Unlink email', on: { click: () => cmd('link.detach_thread', { id: x.id }) } }, icon('x', 14)) : null)));
  const up = h('input', { type: 'file', multiple: true, class: 'sr', on: { change: e => uploadFiles(t.id, [...e.target.files]) } });
  if (ed) sec.append(h('div.row.wrap', { style: { marginTop: '8px' } }, up, chipBtn('Upload file', () => up.click(), 'clip'), g.enabled && g.connected ? [chipBtn('Link Drive file', () => attachFiles({ task_id: t.id }), 'folder'), chipBtn('Link email', () => attachThread({ task_id: t.id }), 'mail')] : (g.enabled ? h('a.hint', { href: '/settings', on: { click: e => { e.preventDefault(); window.basanaGo('/settings'); } } }, 'Connect Google to link Drive files and email') : null)));
  el.addEventListener('dragover', onDrag); el.addEventListener('drop', onDrop);
  return sec;
}
const onDrag = e => { if (e.dataTransfer && [...e.dataTransfer.types].includes('Files')) { e.preventDefault(); el.classList.add('dropping'); } };
const onDrop = e => { if (e.dataTransfer && e.dataTransfer.files.length && St.editor()) { e.preventDefault(); uploadFiles(curId, [...e.dataTransfer.files]); } };
async function uploadFiles(tid, files) {
  const max = (St.settings().max_upload_mb || 25) * 1048576;
  for (const f of files) {
    if (f.size > max) { toast(`${f.name} is over the ${St.settings().max_upload_mb || 25} MB limit`, { kind: 'error' }); continue; }
    const fd = new FormData(); fd.append('file', f); const k = toast('Uploading ' + f.name + '…', { ms: 60000 });
    try { const r = await fetch('/api/upload?task=' + tid, { method: 'POST', headers: { 'X-Requested-With': 'basana' }, body: fd }); const j = await r.json().catch(() => ({})); k(); if (!r.ok || j.ok === false) toast(j.error || 'Upload failed', { kind: 'error' }); else toast('Uploaded ' + f.name); } catch { k(); toast('Upload failed', { kind: 'error' }); }
  }
}
const ACT = { 'task.created': 'created this task', 'task.deleted': 'deleted this task', 'task.assigned': d => `assigned this to ${St.uname(d.to)}`, 'task.status': d => `changed status to ${d.to_name || d.to || ''}`, 'task.updated': d => 'edited ' + (d.fields ? d.fields.join(', ') : 'this task'), 'task.moved': 'moved this', 'task.placed': 'added this to a project', 'task.unplaced': 'removed this from a project', 'task.reparented': 'moved this under another task', 'task.dep_added': 'added a dependency', 'task.field': 'changed a field', 'task.collab_added': 'added a collaborator', 'task.collab_removed': 'removed a collaborator', 'email.linked': 'linked an email thread', 'email.reply': 'New reply on a linked email', 'file.linked': 'linked a file', 'file.uploaded': 'uploaded a file' };
function timelineEl(t, ed) {
  if (filterComments === null) filterComments = !pref('timeline_all', false);
  const sec = h('div.sect', h('h4', 'Timeline', h('span.grow'), h('div.seg', h('button', { class: !filterComments ? 'on' : '', on: { click: () => { filterComments = false; cmd('pref.set', { key: 'timeline_all', value: true }, { quiet: true }); render(true); } } }, 'All'), h('button', { class: filterComments ? 'on' : '', on: { click: () => { filterComments = true; cmd('pref.set', { key: 'timeline_all', value: false }, { quiet: true }); render(true); } } }, 'Comments'))));
  const items = []; all('comments').filter(c => +c.task_id === +t.id).forEach(c => items.push({ at: c.at, c }));
  if (!filterComments) actCache.rows.filter(a => a.kind !== 'comment').forEach(a => items.push({ at: a.at, a }));
  items.sort((x, y) => (x.at < y.at ? -1 : 1));
  items.forEach(it => {
    if (it.c) { const c = it.c, mine = c.user_id === S.me.uid; sec.append(h('div.cm', avatar(St.user(c.user_id), 28), h('div.b', h('div.w', St.uname(c.user_id), ' · ', ago(c.at), c.edited_at ? ' · edited' : '', mine || S.me.admin ? h('span', { style: { float: 'right' } }, mine ? h('button.chip', { on: { click: () => editComment(c) } }, 'Edit') : null, ' ', h('button.chip', { on: { click: async () => { if (await confirmBox({ title: 'Delete this comment?', body: 'This cannot be undone.', confirmLabel: 'Delete', danger: true })) cmd('comment.delete', { id: c.id }); } } }, 'Delete')) : null), h('div', { html: md(c.body, id => St.uname(id)) }))));
    } else { const a = it.a, f = ACT[a.kind]; if (!f) return; const d = a.data || {}; sec.append(h('div.act-row', St.uname(a.actor), ' ', typeof f === 'function' ? f(d) : f, ' · ', ago(a.at))); }
  });
  if (!actCache.loaded && !filterComments) sec.append(h('div.hint', 'Loading history…'));
  if (ed) sec.append(composer(t));
  return sec;
}
// Mentions are stored as @[user:ID] but shown and typed as @Name. These convert both ways.
function mentionsToText(body) { return String(body || '').replace(/@\[user:([^\]]+)\]/g, (m, id) => { const u = St.user(id); return u ? '@' + u.name : m; }); }
function mentionsToStored(text, picked) {
  const users = all('users').filter(u => u.active && u.name).sort((a, b) => b.name.length - a.name.length);
  let out = String(text);
  for (const u of users) {
    const id = picked && picked.get(u.name.toLowerCase()) || u.id;
    const re = new RegExp('(^|[\\s(])@' + u.name.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') + '(?![\\w])', 'gi');
    out = out.replace(re, (m, pre) => pre + '@[user:' + id + ']');
  }
  return out;
}
function editComment(c) {
  promptBox({ title: 'Edit comment', value: mentionsToText(c.body), multiline: true }).then(v => { const nv = v && mentionsToStored(v); if (nv && nv !== c.body) cmd('comment.edit', { id: c.id, body: nv }); });
}
function composer(t) {
  const ta = h('textarea.in', { 'data-fk': 'composer', rows: 3, placeholder: 'Write a comment. Type @ to mention someone.', 'aria-label': 'Comment', title: 'Write a comment. Enter starts a new line; Shift+Enter or Ctrl+Enter posts it. Type @ to mention a teammate.', value: drafts.get(t.id) || '' });
  const picked = new Map(); let list = null, items = [], idx = 0;
  const closeList = () => { if (list) list.remove(); list = null; items = []; };
  const send = async () => { const v = mentionsToStored(ta.value.trim(), picked); if (!v) return; const r = await cmd('comment.add', { task_id: t.id, body: v }, { quiet: true }); if (r.ok) { ta.value = ''; drafts.delete(t.id); refreshActivity(); } else { toast(r.error || "Couldn't post the comment", { kind: 'error' }); if (r.code === 'invalid' && r.detail && r.detail.cannot_see && r.detail.cannot_see.length) offerCollab(t, r.detail.cannot_see); } };
  const choose = u => {
    const pre = ta.value.slice(0, ta.selectionStart).replace(/@[^\s@]*$/, ''), post = ta.value.slice(ta.selectionStart), ins = '@' + u.name + ' ';
    ta.value = pre + ins + post; ta.selectionStart = ta.selectionEnd = (pre + ins).length; picked.set(u.name.toLowerCase(), u.id); drafts.set(t.id, ta.value); closeList(); ta.focus();
  };
  const paintList = () => { list.replaceChildren(...items.map((u, i) => h('div.mention-opt', { class: i === idx ? 'on' : '', role: 'option', on: { mousedown: e => { e.preventDefault(); choose(u); }, mousemove: () => { if (idx !== i) { idx = i; paintList(); } } } }, avatar(u, 20), h('span', u.name), u.access === 'viewer' ? h('span.hint', 'view only') : null))); };
  ta.addEventListener('input', () => {
    drafts.set(t.id, ta.value); const m = ta.value.slice(0, ta.selectionStart).match(/(?:^|\s)@([^\s@]*)$/);
    if (!m) { closeList(); return; }
    const q = m[1].toLowerCase();
    items = all('users').filter(u => u.active && u.name.toLowerCase().includes(q)).sort((a, b) => (a.access === 'viewer') - (b.access === 'viewer') || (a.name.toLowerCase().startsWith(q) ? 0 : 1) - (b.name.toLowerCase().startsWith(q) ? 0 : 1)).slice(0, 6);
    if (!items.length) { closeList(); return; }
    idx = 0; if (!list) { list = h('div.mention-list', { role: 'listbox' }); box.append(list); } paintList();
  });
  ta.addEventListener('blur', () => setTimeout(closeList, 120));
  ta.addEventListener('keydown', e => {
    if (list) {
      if (e.key === 'ArrowDown') { e.preventDefault(); idx = (idx + 1) % items.length; paintList(); return; }
      if (e.key === 'ArrowUp') { e.preventDefault(); idx = (idx - 1 + items.length) % items.length; paintList(); return; }
      if (e.key === 'Enter' || e.key === 'Tab') { e.preventDefault(); choose(items[idx]); return; }
      if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); closeList(); return; }
    }
    if (e.key === 'Enter' && (e.shiftKey || e.ctrlKey || e.metaKey)) { e.preventDefault(); send(); } // plain Enter is a new line
  });
  const box = h('div.composer', { style: { position: 'relative' } }, ta, h('div.row', { style: { marginTop: '6px' } }, h('span.hint.grow', 'Enter for a new line · Shift+Enter or Ctrl+Enter to post'), h('button.btn.primary.sm', { title: 'Post this comment (Shift+Enter or Ctrl+Enter)', on: { click: send } }, 'Comment')));
  return box;
}
function offerCollab(t, ids) {
  openModal({ title: 'Some people can\'t see this task', body: h('p.sub', ids.map(St.uname).join(', ') + ' can\'t see this task. Add them as collaborators so they can read your comment?'),
    actions: [{ label: 'Not now' }, { label: 'Add as collaborators', kind: 'primary', onClick: async () => { await cmds(ids.map(id => ['task.add_collab', { id: t.id, user_id: id }])); toast('Added. Post your comment again.'); } }] });
}
