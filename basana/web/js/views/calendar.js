// Calendar (docs/08 section 10): read-only Google events plus (toggle) tasks with due dates.
import { h, icon, today, addDays, startOfWeek, parseD, fmtISO, MONTHS, DAYS, fmtDate, fmtTime, popover } from '../core.js';
import * as St from '../store.js';
import { S, all, get, cmd } from '../store.js';
import * as T from '../tasks.js';
import { googleReady } from '../google.js';

let cur = null, mode = 'month', showTasks = true;
export const title = () => 'Calendar';
const dayOf = s => (s || '').slice(0, 10);
export function render() {
  cur = cur || today().slice(0, 7) + '-01'; const g = get('google', 'google') || {}; const redraw = () => window.dispatchEvent(new Event('basana:sel'));
  const evs = googleReady() ? all('gcal') : []; const tasks = showTasks ? all('tasks').filter(t => t.due_date && t.assignee_id === S.me.uid && !St.isDone(t)) : [];
  const dt = parseD(cur); const move = n => { if (mode === 'month') { const x = parseD(cur); x.setUTCMonth(x.getUTCMonth() + n); cur = fmtISO(x); } else cur = addDays(cur, 7 * n); redraw(); };
  const head = h('div.ph', h('h1', mode === 'week' ? 'Week of ' + fmtDate(startOfWeek(cur), false) : MONTHS[dt.getUTCMonth()] + ' ' + dt.getUTCFullYear()), h('span.grow'),
    h('div.seg', ['month', 'week', 'agenda'].map(k => h('button', { class: mode === k ? 'on' : '', on: { click: () => { mode = k; redraw(); } } }, k[0].toUpperCase() + k.slice(1)))),
    h('button.ib', { 'aria-label': 'Previous', on: { click: () => move(-1) } }, icon('left')), h('button.btn.secondary.sm', { on: { click: () => { cur = today().slice(0, 7) + '-01'; if (mode === 'week') cur = startOfWeek(today()); redraw(); } } }, 'Today'), h('button.ib', { 'aria-label': 'Next', on: { click: () => move(1) } }, icon('right')),
    h('button.chip', { class: showTasks ? 'on' : '', on: { click: () => { showTasks = !showTasks; redraw(); } } }, 'My tasks'));
  const root = h('div.pad-v', head);
  if (!g.enabled) root.append(h('div.banner.ro', icon('info', 15), 'Google isn’t set up on this server, so only your tasks show here.'));
  else if (!g.connected) root.append(h('div.banner.ro', icon('info', 15), 'Connect Google in ', h('a', { href: '/settings' }, 'Settings'), ' to see your calendar.'));
  const ev = e => h('div.ev', { title: e.summary, on: { click: ev0 => popEvent(ev0.currentTarget, e) } }, (e.all_day ? '' : new Date(e.start).toLocaleTimeString('en-AU', { timeZone: 'Australia/Brisbane', hour: 'numeric', minute: '2-digit' }) + ' ') + e.summary);
  const tk = t => h('div.ev.tk', { title: t.title, on: { click: () => T.openTask(t.id) } }, '✓ ' + t.title);
  const cell = (d, out) => h('div.cd', { class: (out ? 'out ' : '') + (d === today() ? 'today' : '') }, h('div.n', +d.slice(8)), evs.filter(e => dayOf(e.start) <= d && d < (e.all_day ? dayOf(e.end) : addDays(dayOf(e.end || e.start), 1)) || dayOf(e.start) === d).filter((e, i, a) => a.indexOf(e) === i).slice(0, 4).map(ev), tasks.filter(t => t.due_date === d).slice(0, 3).map(tk));
  if (mode === 'agenda') { const t0 = today(), lim = addDays(t0, 30); const items = [...evs.filter(e => dayOf(e.start) >= t0 && dayOf(e.start) <= lim).map(e => ({ d: dayOf(e.start), e })), ...tasks.filter(t => t.due_date >= t0 && t.due_date <= lim).map(t => ({ d: t.due_date, t }))].sort((a, b) => a.d.localeCompare(b.d));
    root.append(items.length ? h('div.card', items.map(i => h('div.drow', { on: { click: () => i.t ? T.openTask(i.t.id) : popEvent(null, i.e) } }, h('span.hint', { style: { width: '96px' } }, fmtDate(i.d)), icon(i.t ? 'check' : 'calendar', 14), h('span.tt', (i.t || i.e).title || i.e.summary)))) : h('div.empty', 'Nothing in the next 30 days.')); return root; }
  const grid = h('div.cal'); DAYS.forEach(n => grid.append(h('div.dh', n)));
  const first = mode === 'month' ? startOfWeek(cur) : startOfWeek(cur), n = mode === 'month' ? 42 : 7;
  for (let i = 0; i < n; i++) { const d = addDays(first, i); grid.append(cell(d, mode === 'month' && d.slice(0, 7) !== cur.slice(0, 7))); }
  root.append(grid);
  if (g.connected) root.append(h('div.hint', { style: { marginTop: '10px' } }, 'Read-only. Choose which calendars show in ', h('a', { href: '/settings' }, 'Settings'), '.'));
  return root;
}
function popEvent(anchor, e) {
  const body = h('div', { style: { padding: '12px', width: '260px' } }, h('strong', e.summary), h('div.hint', e.all_day ? fmtDate(dayOf(e.start), false) : fmtTime(e.start)), e.location ? h('div.hint', e.location) : null, e.url ? h('a.btn.secondary.sm', { href: e.url, target: '_blank', rel: 'noopener noreferrer', style: { marginTop: '8px' } }, icon('ext', 13), 'Open in Google Calendar') : null);
  popover(anchor || document.body, body);
}
