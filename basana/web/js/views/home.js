// Home dashboard (docs/08 section 7): customisable widgets, per User.
import { h, icon, avatar, fmtDate, fmtTime, ago, today, addDays, dueClass, menu, toast, colourOf } from '../core.js';
import * as St from '../store.js';
import { S, all, get, cmd } from '../store.js';
import * as T from '../tasks.js';
import { tasksFor } from './mytasks.js';
import { googleReady } from '../google.js';
import { projChip } from '../layouts.js';
import { openBrowse } from './browse.js';
import { openFile, canPreview, viewUrl } from '../viewer.js';

export const title = () => 'Home';
const COLS = { s: 4, m: 6, w: 12 }; // older layouts stored a size name; new ones store a column count (of 12) and an optional height
const colsOf = w => Math.max(3, Math.min(12, +w.cols || COLS[w.size] || 6));
const WIDGETS = { quick: 'Quick add', due: 'My tasks due', recent: 'Recently assigned', starred: 'Starred projects', health: 'Project health', mentions: 'Mentions', calendar: 'Calendar', email: 'Linked email replies', files: 'Attached files', links: 'Linked files', activity: 'Recent activity', milestones: 'Milestones', workload: 'Workload' };
const DEFAULT = [['quick', 'w'], ['due', 'm'], ['recent', 'm'], ['starred', 'w'], ['mentions', 'm'], ['calendar', 'm'], ['health', 'm'], ['milestones', 'm'], ['email', 'm'], ['files', 'm'], ['links', 'm'], ['workload', 'm'], ['activity', 'w']].map(([id, size]) => ({ id, size, on: !['activity', 'workload', 'files', 'links'].includes(id) }));
let custom = false;

function layout() {
  const d = get('dashboard', 'dashboard'); let l = d && Array.isArray(d.layout) ? d.layout : (d && d.layout && d.layout.widgets) || null;
  l = (l && l.length ? l : DEFAULT).map(x => ({ id: x.id, size: x.size || 'm', cols: x.cols, h: x.h, on: x.on !== false })).filter(x => WIDGETS[x.id]);
  for (const k of Object.keys(WIDGETS)) if (!l.some(x => x.id === k)) l.push({ id: k, size: 'm', on: false });
  return l;
}
const save = l => cmd('dashboard.save', { layout: l });
const taskRow = (t, extra) => h('div.drow', { on: { click: () => T.openTask(t.id) } }, T.doneTick(t), h('span.tt', t.title), extra || null, T.dueChip(t));
const empty = m => h('div.hint', m);

const W = {
  quick: () => card('Quick add', null, h('div', T.quickAddInput({ placeholder: 'Add a task for yourself. Try “call supplier fri”', personal: true }), h('div.hint', { style: { marginTop: '6px' } }, 'Press Enter. Use @name to assign and a day like “fri” or “tomorrow” for a due date.'))),
  due: () => { const t0 = today(), mine = tasksFor(S.me.uid).filter(t => !St.isDone(t) && t.due_date); const od = mine.filter(t => t.due_date < t0), td = mine.filter(t => t.due_date === t0), wk = mine.filter(t => t.due_date > t0 && t.due_date <= addDays(t0, 7)).sort((a, b) => a.due_date.localeCompare(b.due_date));
    const sec = (l, a) => a.length ? [h('div.mh', { style: { padding: '8px 0 2px' } }, l + ' · ' + a.length), a.slice(0, 6).map(t => taskRow(t))] : null; return card('My tasks due', () => window.basanaGo('/my-tasks'), od.length || td.length || wk.length ? [sec('Overdue', od), sec('Today', td), sec('This week', wk)] : empty('Nothing due this week.')); },
  recent: () => { const l = tasksFor(S.me.uid).filter(t => !St.isDone(t)).sort((a, b) => b.id - a.id).slice(0, 6); return card('Recently assigned', () => window.basanaGo('/my-tasks'), l.length ? l.map(t => taskRow(t)) : empty('No tasks assigned to you.')); },
  starred: () => { const ids = new Set(all('stars').map(s => String(s.project_id))); const ps = all('projects').filter(p => ids.has(String(p.id)) && !p.archived); return card('Starred projects', () => window.basanaGo('/projects'), ps.length ? h('div.pgrid', ps.map(p => projCard(p))) : empty('Star a project to pin it here.')); },
  health: () => { const ps = all('projects').filter(p => !p.archived).map(p => ({ p, s: statsOf(p) })).filter(x => x.s.total).sort((a, b) => b.s.od - a.s.od).slice(0, 7); return card('Project health', () => window.basanaGo('/projects'), ps.length ? ps.map(({ p, s }) => h('div.drow', { on: { click: () => window.basanaGo('/p/' + p.id) } }, h('span.dot', { style: { background: p.colour || '#6fbf73' } }), h('span.tt', p.name), h('div.pbar', { style: { width: '90px' } }, h('i', { style: { width: Math.round(s.done * 100 / s.total) + '%' } })), s.od ? h('span.dchip.overdue', s.od + ' overdue') : h('span.hint', s.done + '/' + s.total))) : empty('No projects yet.')); },
  mentions: () => { const l = all('notifications').filter(n => n.kind === 'comment.mentioned').sort((a, b) => b.id - a.id).slice(0, 5); return card('Mentions', () => window.basanaGo('/inbox'), l.length ? l.map(n => h('div.drow', { on: { click: () => { cmd('notification.read', { ids: [n.id] }, { quiet: true }); n.task_id && T.openTask(n.task_id); } } }, icon('mail', 14), h('span.tt', n.message), h('span.hint', ago(n.at)))) : empty('No mentions.')); },
  calendar: () => { const g = get('google', 'google') || {}; if (!g.enabled) return card('Calendar', null, empty('Google isn’t set up on this server.')); if (!googleReady()) return card('Calendar', null, h('div', empty('Connect Google to see your day.'), h('a.btn.secondary.sm', { href: '/google/connect', style: { marginTop: '8px' } }, 'Connect Google')));
    const t0 = today(), evs = all('gcal').filter(e => (e.start || '').slice(0, 10) >= t0 && (e.start || '').slice(0, 10) <= addDays(t0, 6)).sort((a, b) => a.start.localeCompare(b.start)).slice(0, 7); return card('Calendar', () => window.basanaGo('/calendar'), evs.length ? evs.map(e => h(e.url ? 'a.drow' : 'div.drow', e.url ? { href: e.url, target: '_blank', rel: 'noopener' } : {}, icon('calendar', 14), h('span.tt', e.summary), h('span.hint', e.all_day ? fmtDate(e.start.slice(0, 10)) : fmtTime(e.start)))) : empty('Nothing on this week.')); },
  email: () => { const mine = new Set(tasksFor(S.me.uid).map(t => +t.id)); const l = all('linked_threads').filter(x => mine.has(+x.task_id) && x.last_message_at).sort((a, b) => b.last_message_at.localeCompare(a.last_message_at)).slice(0, 5); return card('Linked email replies', () => openBrowse('emails'), l.length ? l.map(x => h('div.drow', { on: { click: () => T.openTask(x.task_id) } }, icon('mail', 14), h('span.tt', x.subject || 'Email thread'), h('span.hint', ago(x.last_message_at)))) : empty('No linked emails on your tasks.')); },
  files: () => { const mine = new Set(tasksFor(S.me.uid).map(t => +t.id)); const l = all('attachments').filter(a => !a.removed && mine.has(+a.task_id)).sort((a, b) => (b.at || '').localeCompare(a.at || '')); return card('Attached files', () => openBrowse('files'), l.length ? [l.slice(0, 5).map(a => h('div.drow', { on: { click: () => canPreview(a) ? openFile(a, l.filter(canPreview)) : T.openTask(a.task_id) } }, icon('file', 14), h('span.tt', a.filename), h('span.hint', ago(a.at)))), l.length > 5 ? h('button.btn.ghost.sm', { style: { marginTop: '6px' }, on: { click: () => openBrowse('files') } }, `Browse all ${l.length} files`) : null] : empty('No files attached to your tasks.')); },
  links: () => { const mine = new Set(tasksFor(S.me.uid).map(t => +t.id)); const l = all('linked_files').filter(a => mine.has(+a.task_id)).sort((a, b) => (b.added_at || '').localeCompare(a.added_at || '')); return card('Linked files', () => openBrowse('links'), l.length ? [l.slice(0, 5).map(a => h('a.drow', { href: a.url, target: '_blank', rel: 'noopener noreferrer' }, icon('ext', 14), h('span.tt', a.name), h('span.hint', ago(a.added_at)))), l.length > 5 ? h('button.btn.ghost.sm', { style: { marginTop: '6px' }, on: { click: () => openBrowse('links') } }, `Browse all ${l.length} links`) : null] : empty('No Drive files linked to your tasks.')); },
  activity: () => { const l = all('tasks').filter(t => { const p = St.project((T.plcOf(t.id)[0] || {}).project_id); return p && p.role !== 'none'; }).sort((a, b) => (b.updated_at || '').localeCompare(a.updated_at || '')).slice(0, 8); return card('Recent activity', null, l.length ? l.map(t => taskRow(t, h('span.hint', ago(t.updated_at)))) : empty('Nothing yet.')); },
  milestones: () => { const l = all('tasks').filter(t => t.is_milestone && !St.isDone(t) && t.due_date).sort((a, b) => a.due_date.localeCompare(b.due_date)).slice(0, 6); return card('Milestones', null, l.length ? l.map(t => h('div.drow', { on: { click: () => T.openTask(t.id) } }, icon('diamond', 14), h('span.tt', t.title), projChip(t), T.dueChip(t))) : empty('No upcoming milestones.')); },
  workload: () => { const open = all('tasks').filter(t => !St.isDone(t) && t.assignee_id), by = new Map(); open.forEach(t => by.set(t.assignee_id, (by.get(t.assignee_id) || 0) + 1)); const max = Math.max(1, ...by.values()); return card('Workload', null, St.editors().map(u => h('div.drow', { style: { cursor: 'default' } }, avatar(u, 20), h('span.tt', u.name), h('div.pbar', { style: { width: '120px' } }, h('i', { style: { width: ((by.get(u.id) || 0) * 100 / max) + '%', background: 'var(--blue)' } })), h('span.hint', by.get(u.id) || 0)))); },
};
const statsOf = p => { const px = St.projectTasks(p.id).map(x => x.t), open = px.filter(t => !St.isDone(t)); return { total: px.length, done: px.length - open.length, od: open.filter(t => t.due_date && t.due_date < today()).length }; };
const projCard = p => { const s = statsOf(p), pct = s.total ? Math.round(s.done * 100 / s.total) : 0; return h('a.card.crd', { href: '/p/' + p.id, style: { textDecoration: 'none', color: 'inherit', padding: '12px' } }, h('div.row', h('span.dot', { style: { background: p.colour || '#6fbf73' } }), h('strong.grow', p.name)), h('div.pbar', { style: { margin: '8px 0 4px' } }, h('i', { style: { width: pct + '%' } })), h('div.hint', `${pct}% · ${s.total - s.done} open` + (s.od ? ` · ${s.od} overdue` : ''))); };
function card(t, more, body) { return h('div.card', h('h3', t, h('span.grow'), more ? h('button.ib', { style: { width: '24px', height: '24px' }, 'aria-label': 'Open ' + t, on: { click: more } }, icon('right', 14)) : null), body); }

export function render() {
  const l = layout(), root = h('div.pad-v');
  const hr = new Date().toLocaleString('en-AU', { timeZone: 'Australia/Brisbane', hour: 'numeric', hour12: false }); const g = +hr < 12 ? 'Good morning' : +hr < 17 ? 'Good afternoon' : 'Good evening';
  root.append(h('div.ph', h('h1', `${g}, ${S.me.name.split(' ')[0]}`), h('span.grow'), h('button.btn.secondary.sm', { on: { click: () => { custom = !custom; window.dispatchEvent(new Event('basana:sel')); } } }, icon('settings', 13), custom ? 'Done' : 'Customise')));
  if (!all('projects').length && !all('tasks').length) root.append(h('div.card', { style: { marginBottom: '16px' } }, h('div.empty', icon('folder', 28), h('p', 'Welcome to Remeberall. Start by creating a project, or add a personal task below.'), St.editor() ? h('button.btn.primary', { on: { click: () => import('./projects.js').then(m => m.newProjectModal()) } }, 'Create a project') : null)));
  const grid = h('div.dgrid' + (custom ? '.editing' : ''));
  const move = (from, to, after) => { const n = l.map(x => ({ ...x })); const [it] = n.splice(from, 1); let at = n.findIndex(x => x.id === l[to].id); if (at < 0) return; if (after) at++; n.splice(at, 0, it); save(n); };
  l.forEach((w, i) => {
    if (!w.on && !custom) return; let body; try { body = W[w.id](); } catch (e) { console.error(e); body = card(WIDGETS[w.id], null, h('div.hint', 'Could not show this widget.')); }
    const cell = h('div.wcell', { style: { gridColumn: 'span ' + colsOf(w), opacity: w.on ? 1 : .45 } }, body); cell.dataset.wid = w.id;
    if (w.h) { cell.style.height = w.h + 'px'; cell.classList.add('fixed'); }
    if (custom) {
      const grip = h('button.ib.grip', { 'aria-label': 'Drag to move ' + WIDGETS[w.id], title: 'Drag to move', draggable: 'true', on: {
        dragstart: e => { e.dataTransfer.effectAllowed = 'move'; e.dataTransfer.setData('text/plain', w.id); cell.classList.add('dragging'); grid.dataset.from = i; try { e.dataTransfer.setDragImage(cell, 20, 20); } catch {} },
        dragend: () => { cell.classList.remove('dragging'); grid.querySelectorAll('.dropb,.dropa').forEach(x => x.classList.remove('dropb', 'dropa')); },
        keydown: e => { if (e.key === 'ArrowUp' || e.key === 'ArrowLeft') { e.preventDefault(); if (i > 0) move(i, i - 1, false); } else if (e.key === 'ArrowDown' || e.key === 'ArrowRight') { e.preventDefault(); if (i < l.length - 1) move(i, i + 1, true); } } } }, icon('grip', 14));
      cell.prepend(h('div.row.whead', grip, h('strong.grow', WIDGETS[w.id]), h('span.hint', colsOf(w) + '/12'), h('button.sw', { class: w.on ? 'on' : '', 'aria-label': 'Show ' + WIDGETS[w.id], on: { click: () => { const n = l.map(x => ({ ...x })); n[i].on = !w.on; save(n); } } })));
      cell.addEventListener('dragover', e => { if (grid.dataset.from == null) return; e.preventDefault(); const r = cell.getBoundingClientRect(), after = e.clientX > r.left + r.width / 2 && Math.abs(e.clientY - (r.top + r.height / 2)) < r.height / 2; grid.querySelectorAll('.dropb,.dropa').forEach(x => x.classList.remove('dropb', 'dropa')); cell.classList.add(e.clientY > r.top + r.height / 2 || after ? 'dropa' : 'dropb'); });
      cell.addEventListener('drop', e => { e.preventDefault(); const from = +grid.dataset.from; delete grid.dataset.from; if (!(from >= 0) || from === i) return; const r = cell.getBoundingClientRect(); move(from, i, e.clientY > r.top + r.height / 2 || (e.clientX > r.left + r.width / 2 && Math.abs(e.clientY - (r.top + r.height / 2)) < r.height / 2)); });
      const handle = h('div.rsz', { role: 'separator', tabindex: 0, 'aria-label': 'Resize ' + WIDGETS[w.id] + '. Arrow keys change the width and height.', title: 'Drag to resize', on: {
        pointerdown: e => { e.preventDefault(); handle.setPointerCapture(e.pointerId); const gr = grid.getBoundingClientRect(), cr = cell.getBoundingClientRect(), colW = (gr.width + 16) / 12; cell.classList.add('resizing');
          const mv = ev => { const c = Math.max(3, Math.min(12, Math.round((ev.clientX - cr.left + 16) / colW))); cell.style.gridColumn = 'span ' + c; cell.dataset.c = c; const hh = Math.max(120, Math.min(1200, Math.round(ev.clientY - cr.top))); cell.style.height = hh + 'px'; cell.dataset.h = hh; };
          const up = () => { handle.removeEventListener('pointermove', mv); handle.removeEventListener('pointerup', up); handle.removeEventListener('pointercancel', up); cell.classList.remove('resizing'); const n = l.map(x => ({ ...x })); n[i].cols = +cell.dataset.c || colsOf(w); if (cell.dataset.h) n[i].h = +cell.dataset.h; delete n[i].size; save(n); };
          handle.addEventListener('pointermove', mv); handle.addEventListener('pointerup', up); handle.addEventListener('pointercancel', up); },
        dblclick: () => { const n = l.map(x => ({ ...x })); delete n[i].h; save(n); },
        keydown: e => { const n = l.map(x => ({ ...x })); let ch = true; if (e.key === 'ArrowRight') n[i].cols = Math.min(12, colsOf(w) + 1); else if (e.key === 'ArrowLeft') n[i].cols = Math.max(3, colsOf(w) - 1); else if (e.key === 'ArrowDown') n[i].h = Math.min(1200, (w.h || cell.offsetHeight) + 40); else if (e.key === 'ArrowUp') n[i].h = Math.max(120, (w.h || cell.offsetHeight) - 40); else ch = false; if (ch) { e.preventDefault(); delete n[i].size; save(n); } } } });
      cell.append(handle);
    }
    grid.append(cell);
  });
  grid.addEventListener('dragleave', e => { if (!grid.contains(e.relatedTarget)) grid.querySelectorAll('.dropb,.dropa').forEach(x => x.classList.remove('dropb', 'dropa')); });
  root.append(grid); if (custom) root.append(h('div.row', { style: { marginTop: '14px' } }, h('span.hint', 'Drag the grip to move a section. Drag the bottom-right corner to resize it; double-click the corner to reset its height.'), h('span.grow'), h('button.btn.ghost', { on: { click: () => save(DEFAULT) } }, 'Reset layout'), h('button.btn.ghost', { on: { click: e => menu(e.currentTarget, St.editors().filter(u => u.id !== S.me.uid).map(u => ({ label: 'Copy ' + u.name + '’s layout', onClick: () => cmd('dashboard.copy_from', { user_id: u.id }) }))) } }, 'Copy setup from a person…')));
  return root;
}
