// Per-User settings (docs/08 section 13) and the User's Trash (section 14).
import { h, clear, icon, avatar, toast, confirmBox, openModal, ago, field, fmtTime } from '../core.js';
import * as St from '../store.js';
import { S, all, get, cmd, getJSON, pref, clearLocal } from '../store.js';
import { googleState } from '../google.js';

export const title = () => 'Settings';
let trash = null;
const LV = ['none', 'low', 'medium', 'high'], rank = l => LV.indexOf(l);
export function trashCard(onChange) {
  const box = h('div.card', h('h3', 'Trash'), h('div.hint', 'Loading…'));
  const load = async () => { trash = await getJSON('/api/trash'); draw(); onChange && onChange(); };
  const gone = at => { const d = new Date(at); d.setDate(d.getDate() + (trash.days || 30)); return d; };
  const when = at => { const d = gone(at), n = Math.ceil((d - Date.now()) / 864e5); return (n <= 0 ? 'Deleted automatically at the next nightly clean-up' : n === 1 ? 'Deleted automatically tomorrow' : `Deleted automatically in ${n} days`) + ' (' + d.toLocaleDateString('en-AU', { timeZone: 'Australia/Brisbane', day: 'numeric', month: 'short', year: 'numeric' }) + ')'; };
  const draw = () => {
    clear(box).append(h('h3', 'Trash'));
    if (!trash) return box.append(h('div.hint', 'Couldn’t load the Trash.'));
    const rows = [...trash.projects.map(p => ({ k: 'project', id: p.id, name: p.name, at: p.deleted_at })), ...trash.tasks.map(t => ({ k: 'task', id: t.id, name: t.title, at: t.deleted_at }))].sort((a, b) => String(b.at).localeCompare(String(a.at)));
    box.append(h('p.hint', `Deleted tasks and projects stay here for ${trash.days} days, then are removed for good. You can restore them until then.`));
    if (!rows.length) return box.append(h('div.hint', 'Nothing in the Trash.'));
    rows.forEach(r => box.append(h('div.drow.trow', { style: { cursor: 'default' } }, icon(r.k === 'project' ? 'folder' : 'tasks', 14), h('span.tt', r.name, h('div.hint', `Deleted ${ago(r.at)} · ${when(r.at)}`)),
      h('button.btn.secondary.sm', { title: 'Put this back where it was', on: { click: async () => { const x = await cmd(r.k + '.restore', { id: r.id }); if (x.ok) { toast('Restored'); load(); } } } }, 'Restore'),
      h('button.btn.ghost.sm', { title: 'Remove this permanently now', on: { click: async () => { if (await confirmBox({ title: 'Delete forever?', body: r.name + ' can’t be recovered.', confirmLabel: 'Delete forever', danger: true })) { const x = await cmd('trash.purge', { kind: r.k, id: r.id }); if (x.ok) load(); } } } }, 'Delete now'))));
  };
  load(); return box;
}
export function render() {
  const me = S.me, g = googleState(), st = St.settings(), lv = Object.assign({}, st.notif_defaults || {}, pref('notif_levels', {}));
  const root = h('div.pad-v', h('div.ph', h('h1', 'Settings')));
  const grid = h('div.dgrid');
  grid.append(h('div.card.w-m', h('h3', 'Profile'), h('div.row', avatar({ id: me.uid, name: me.name }, 44), h('div', h('strong', me.name), h('div.hint', me.email || ''), h('div.hint', me.admin ? 'Admin · ' + me.access : me.access))), me.open_mode ? null : h('p.hint', { style: { marginTop: '8px' } }, 'Your name, email and access come from Captain’s Tools.')));
  // Google
  const gc = h('div.card.w-m', h('h3', 'Google'));
  if (!g.enabled) gc.append(h('div.hint', 'Google isn’t set up on this server.'));
  else if (!g.connected) gc.append(h('p.sub', 'Connect Google to link Drive files and emails to tasks and see your calendar. Remeberall only ever reads.'), St.editor() ? h('a.btn.primary', { href: '/google/connect' }, icon('globe', 14), 'Connect Google') : h('div.hint', 'View-only users can’t connect Google.'));
  else {
    gc.append(h('div.row', icon('check', 16), h('span.grow', 'Connected as ' + g.email), g.state === 'broken' ? h('span.chip.overdue', 'Needs reconnecting') : null), g.last_sync_at ? h('div.hint', 'Last sync ' + ago(g.last_sync_at)) : null, g.state === 'broken' ? h('div.hint', { style: { color: 'var(--amber)' } }, g.detail) : null,
      h('div.mh', { style: { paddingLeft: 0 } }, 'Calendars to show'), (g.calendars || []).map(c => h('label.row', { style: { padding: '3px 0' } }, h('input', { type: 'checkbox', checked: c.selected, on: { change: e => { const cur = new Set((g.calendars || []).filter(x => x.selected).map(x => x.id)); e.target.checked ? cur.add(c.id) : cur.delete(c.id); cmd('google.select_calendars', { cal_ids: [...cur] }); } } }), c.summary)),
      h('div.row', { style: { marginTop: '10px' } }, g.state === 'broken' ? h('a.btn.primary.sm', { href: '/google/connect' }, 'Reconnect') : null, h('button.btn.secondary.sm', { on: { click: async () => { if (await confirmBox({ title: 'Disconnect Google?', body: 'Linked Drive files stay. Linked email threads stop syncing and calendar events disappear until you reconnect.', confirmLabel: 'Disconnect', danger: true })) { await fetch('/google/disconnect', { method: 'POST', headers: { 'X-Requested-With': 'basana' } }); toast('Google disconnected'); } } } }, 'Disconnect')));
  }
  grid.append(gc);
  // Notifications
  const nc = h('div.card.w-w', h('h3', 'Notifications'), h('p.hint', 'How loud each kind of notification is. “None” silences it. ' + (me.open_mode ? 'Notifications arrive in Remeberall’s bell.' : 'Notifications arrive in Remeberall and, through Captain’s Tools, on your devices.')));
  (st.notif_types || []).forEach(t => nc.append(h('div.row', { style: { padding: '5px 0', borderBottom: '1px solid var(--line)' } }, h('span.grow', t.label), h('select.in', { style: { width: '110px' }, 'aria-label': t.label, on: { change: e => { lv[t.type] = e.target.value; cmd('notification.settings', { levels: lv }); } } }, LV.filter(l => rank(l) <= rank(t.max)).map(l => h('option', { value: l, selected: (lv[t.type] || t.default) === l }, l[0].toUpperCase() + l.slice(1)))))));
  grid.append(nc);
  grid.append(h('div.card.w-m', h('h3', 'Data'), h('p.hint', 'Remeberall keeps a copy of your data in this browser so it opens instantly.'), h('div.row.wrap', h('button.btn.secondary.sm', { on: { click: async () => { if (await confirmBox({ title: 'Clear local data?', body: 'Remeberall reloads and downloads everything again.', confirmLabel: 'Clear and reload' })) { await clearLocal(); location.reload(); } } } }, 'Clear local data'), h('button.btn.secondary.sm', { on: { click: () => cmd('dashboard.save', { layout: [] }).then(() => toast('Dashboard reset')) } }, 'Reset dashboard'), h('a.btn.secondary.sm', { href: '/api/export?format=json', download: '' }, icon('dl', 13), 'Export my data'))));
  const sc = h('div.card.w-m', { id: 'trash-anchor' }, h('h3', 'Keyboard'), h('p.hint', 'Press ? anywhere for the full list. Ctrl/Cmd+K searches everything.'));
  grid.append(sc);
  root.append(grid); return root;
}
