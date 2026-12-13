// Activity: everything that changes, for everyone (docs/08 section 16). Rows about private things come back from the
// server already stripped, so this page only has to draw "Noah created a private task" when it is told a row is hidden.
import { h, icon, avatar, ago } from '../core.js';
import * as St from '../store.js';
import { all, getJSON } from '../store.js';
import * as T from '../tasks.js';

export const title = () => 'Activity';

const GROUPS = ['Tasks', 'Comments', 'Files and email', 'Projects', 'Automations', 'Settings', 'People and admin'];
const kindOf = op => /^(task|comment|link\.(add_file|remove_file|attach_thread|detach_thread)|attachment|file|email)/.test(op) ? 'task' : /^(project|section|note)/.test(op) ? 'project' : /^automation/.test(op) ? 'automation' : '';
// What each change reads like: a function of the target (already worded as a link or "a private task") and the detail.
const q = s => '“' + s + '”';
const O = {
  'task.create': (t) => ['created ', t], 'task.update': (t, d) => ['edited ', t, d ? ' (' + d + ')' : ''], 'task.set_status': (t, d) => ['set the status of ', t, d ? ' to ' + q(d) : ''],
  'task.assign': (t, d) => ['assigned ', t, d ? ' to ' + d : ''], 'task.set_field': (t, d) => ['changed ', d ? q(d) + ' on ' : 'a field on ', t], 'task.move': (t, d) => ['moved ', t, d ? ' to ' + d : ''],
  'task.place': (t, d) => ['added ', t, d ? ' to ' + d : ' to a project'], 'task.unplace': (t) => ['removed ', t, ' from a project'], 'task.reparent': (t) => ['moved ', t, ' under another task'],
  'task.duplicate': (t) => ['duplicated ', t], 'task.delete': (t) => ['deleted ', t], 'task.restore': (t) => ['restored ', t], 'task.add_dep': (t) => ['added a dependency to ', t], 'task.remove_dep': (t) => ['removed a dependency from ', t],
  'task.add_collab': (t, d) => ['added ' + (d || 'a collaborator') + ' to ', t], 'task.remove_collab': (t, d) => ['removed ' + (d || 'a collaborator') + ' from ', t],
  'comment.add': (t) => ['commented on ', t], 'comment.edit': (t) => ['edited a comment on ', t], 'comment.delete': (t) => ['deleted a comment on ', t],
  'link.add_file': (t, d) => ['linked a Drive file' + (d ? ' (' + d + ')' : '') + ' to ', t], 'link.remove_file': (t) => ['unlinked a Drive file from ', t], 'attachment.delete': (t, d) => ['removed a file' + (d ? ' (' + d + ')' : '') + ' from ', t],
  'attachment.admin_remove': (t, d) => ['removed a file' + (d ? ' (' + d + ')' : '') + ' as an admin from ', t], 'link.attach_thread': (t) => ['linked an email to ', t], 'link.detach_thread': (t) => ['unlinked an email from ', t],
  'file.uploaded': (t) => ['attached a file to ', t], 'email.reply': (t) => ['got an email reply on ', t],
  'project.create': (t) => ['created ', t], 'project.update': (t) => ['edited ', t], 'project.set_visibility': (t, d) => ['made ', t, d ? ' ' + d : ' a different visibility'], 'project.add_collaborator': (t, d) => ['added ' + (d || 'someone') + ' to ', t],
  'project.remove_collaborator': (t, d) => ['removed ' + (d || 'someone') + ' from ', t], 'project.transfer_owner': (t, d) => ['transferred ', t, d ? ' to ' + d : ''], 'project.reassign_owner': (t, d) => ['reassigned the owner of ', t, d ? ' to ' + d : ''],
  'project.archive': (t) => ['archived ', t], 'project.unarchive': (t) => ['unarchived ', t], 'project.delete': (t) => ['deleted ', t], 'project.restore': (t) => ['restored ', t], 'project.link_folder': (t) => ['linked a Drive folder to ', t],
  'project.unlink_folder': (t) => ['unlinked a Drive folder from ', t], 'project.set_fields': (t) => ['changed the fields of ', t], 'project.set_notify_details': (t) => ['changed what notifications show for ', t], 'project.save_as_template': (t) => ['saved ', t, ' as a template'],
  'section.create': (t, d) => ['added the section ' + (d ? q(d) : '') + ' to ', t], 'section.rename': (t, d) => ['renamed a section' + (d ? ' to ' + q(d) : '') + ' in ', t], 'section.move': (t) => ['moved a section in ', t], 'section.delete': (t, d) => ['deleted the section ' + (d ? q(d) : '') + ' from ', t],
  'note.create': (t, d) => ['added the note ' + (d ? q(d) : '') + ' to ', t], 'note.update': (t, d) => ['edited the note ' + (d ? q(d) : '') + ' in ', t], 'note.delete': (t, d) => ['deleted the note ' + (d ? q(d) : '') + ' from ', t], 'note.restore': (t, d) => ['restored the note ' + (d ? q(d) : '') + ' in ', t],
  'automation.create': (t) => ['created ', t], 'automation.update': (t) => ['edited ', t], 'automation.set_enabled': (t) => ['switched ', t, ' on or off'], 'automation.delete': (t) => ['deleted ', t], 'automation.import': (t) => ['imported ', t],
  'status.create': (t, d) => ['added the status ' + q(d || '')], 'status.update': (t, d) => ['edited the status ' + q(d || '')], 'status.move': () => ['reordered the statuses'], 'status.retire': () => ['retired a status'], 'status.set_default': () => ['changed the default status'],
  'field.create': (t, d) => ['added the field ' + q(d || '')], 'field.update': (t, d) => ['edited the field ' + q(d || '')], 'field.move': () => ['reordered the fields'], 'field.retire': () => ['retired a field'],
  'template.update': () => ['edited a template'], 'template.delete': () => ['deleted a template'], 'settings.set': (t, d) => ['changed the setting ' + q(d || '')],
  'library.publish': () => ['published to the library'], 'library.update': () => ['edited a library item'], 'library.delete': () => ['deleted a library item'],
  'admin.add': (t, d) => ['made ' + (d || 'someone') + ' an admin'], 'admin.remove': (t, d) => ['removed ' + (d || 'someone') + ' as an admin'], 'admin.remove_local_user': () => ['removed a local user'], 'user.set_active': (t, d) => ['changed access for ' + (d || 'someone')],
  'trash.purge': () => ['emptied the Trash'], 'backup.restore': () => ['restored a backup'],
};
const TYPES = Object.keys(O).map(op => [op, op.replace(/^([a-z]+)\./, (m, a) => a[0].toUpperCase() + a.slice(1) + ': ').replace(/_/g, ' ')]);
const CAT_OF = op => ({ task: 'Tasks', comment: 'Comments', link: 'Files and email', attachment: 'Files and email', file: 'Files and email', email: 'Files and email', project: 'Projects', section: 'Projects', note: 'Projects', automation: 'Automations', status: 'Settings', field: 'Settings', template: 'Settings', settings: 'Settings', library: 'Settings' })[op.split('.')[0]] || 'People and admin';
const RANGES = [['any', 'Any time'], ['today', 'Today'], ['yesterday', 'Yesterday'], ['7', 'Last 7 days'], ['30', 'Last 30 days'], ['custom', 'Pick dates…']];

const f = { q: '', cat: '', op: '', user: '', range: 'any', from: '', to: '' };
let rows = [], more = false, next = '', state = 'idle', failed = false, timer = null, gen = 0, lastLoad = 0;

const dayStart = d => new Date(d.getFullYear(), d.getMonth(), d.getDate());
function bounds() {
  const t0 = dayStart(new Date()), iso = d => d.toISOString(), add = (d, n) => new Date(d.getFullYear(), d.getMonth(), d.getDate() + n);
  if (f.range === 'today') return [iso(t0), ''];
  if (f.range === 'yesterday') return [iso(add(t0, -1)), iso(t0)];
  if (f.range === '7') return [iso(add(t0, -6)), ''];
  if (f.range === '30') return [iso(add(t0, -29)), ''];
  if (f.range === 'custom') { const p = s => { const [y, m, d] = s.split('-').map(Number); return new Date(y, m - 1, d); }; return [f.from ? iso(p(f.from)) : '', f.to ? iso(add(p(f.to), 1)) : '']; }
  return ['', ''];
}
const repaint = () => window.dispatchEvent(new Event('basana:sel'));
async function load(append) {
  const my = ++gen; state = 'loading'; failed = false; lastLoad = Date.now();
  const [from, to] = bounds(), p = new URLSearchParams({ limit: '100' });
  for (const k of ['q', 'cat', 'op', 'user']) if (f[k]) p.set(k, f[k]);
  if (from) p.set('from', from); if (to) p.set('to', to); if (append && next) p.set('before', next);
  try { const r = await getJSON('/api/audit?' + p); if (my !== gen) return; if (!r) throw 0; rows = append ? rows.concat(r.rows || []) : (r.rows || []); more = !!r.more; next = r.next || ''; state = 'done'; }
  catch { if (my !== gen) return; failed = true; state = 'done'; }
  repaint();
}
const reload = () => { rows = []; more = false; next = ''; load(false); repaint(); };
let qt = null; const lazyReload = () => { clearTimeout(qt); qt = setTimeout(reload, 250); };

const dayLabel = iso => { const d = dayStart(new Date(iso)), t0 = dayStart(new Date()), n = Math.round((t0 - d) / 864e5); return n === 0 ? 'Today' : n === 1 ? 'Yesterday' : d.toLocaleDateString('en-AU', { weekday: 'long', day: 'numeric', month: 'long', year: d.getFullYear() === t0.getFullYear() ? undefined : 'numeric' }); };
const stamp = iso => new Date(iso).toLocaleString('en-AU', { weekday: 'short', day: 'numeric', month: 'short', year: 'numeric', hour: 'numeric', minute: '2-digit', second: '2-digit' });

function who(r) {
  const auto = String(r.actor).startsWith('automation:');
  return auto ? h('span.av', { style: { width: '22px', height: '22px', display: 'inline-flex', alignItems: 'center', justifyContent: 'center', borderRadius: '50%', background: 'var(--surface2, #333)' } }, icon('settings', 13)) : avatar(St.user(r.actor) || { id: r.actor, name: r.actor }, 22);
}
function line(r) {
  const kind = kindOf(r.op), fn = O[r.op];
  const name = String(r.actor).startsWith('automation:') ? 'An automation' : St.uname(r.actor);
  let target = null;
  if (kind) {
    if (r.redacted) target = h('span.muted', { title: 'This is private, so only the event is shown' }, 'a private ' + kind);
    else if (r.label || r.label === '') {
      const open = e => { if (e.ctrlKey || e.metaKey || e.shiftKey || e.button) return; e.preventDefault(); if (r.task_id) T.openTask(r.task_id); else if (r.project_id) window.basanaGo('/p/' + r.project_id); };
      const href = r.task_id ? '?task=' + r.task_id : r.project_id ? '/p/' + r.project_id : null;
      target = [kind + ' ', href && r.label ? h('a.fname', { href, on: { click: open } }, q(r.label)) : h('b', r.label ? q(r.label) : '')];
    }
  }
  const parts = fn ? fn(target || '', r.redacted ? '' : r.detail) : [r.op];
  return h('span.tt', { style: { whiteSpace: 'normal' } }, h('b', name), ' ', parts.flat());
}

export function render() {
  clearTimeout(timer); if (location.pathname === '/activity') timer = setTimeout(() => { if (document.visibilityState === 'visible' && !document.querySelector('.backdrop') && location.pathname === '/activity') load(false); else if (location.pathname === '/activity') repaint(); }, 30000);
  // Opening the page, or any repaint after the data is a few seconds old (which is what a change from anyone causes), fetches fresh rows.
  if (state === 'idle' || (state === 'done' && Date.now() - lastLoad > 3000)) load(false);
  const sel = (label, key, opts, after) => h('select.in', { 'aria-label': label, title: label, style: { width: 'auto', maxWidth: '200px' }, on: { change: e => { f[key] = e.target.value; if (after) after(); reload(); } } }, opts.map(([v, t]) => h('option', { value: v, selected: f[key] === v }, t)));
  const users = all('users').slice().sort((a, b) => a.name.localeCompare(b.name));
  const ops = TYPES.filter(([op]) => !f.cat || CAT_OF(op) === f.cat);
  const dirty = Object.entries(f).some(([k, v]) => v && !(k === 'range' && v === 'any'));
  const bar = h('div.filters', icon('filter', 14),
    h('input.in', { placeholder: 'Search people, tasks, projects', value: f.q, 'data-fk': 'actq', style: { width: '230px' }, 'aria-label': 'Search the activity log', on: { input: e => { f.q = e.target.value; lazyReload(); } } }),
    sel('Type of change', 'cat', [['', 'All changes'], ...GROUPS.map(g => [g, g])], () => { if (f.op && f.cat && CAT_OF(f.op) !== f.cat) f.op = ''; }),
    sel('What changed', 'op', [['', 'Any action'], ...ops]),
    sel('Person', 'user', [['', 'Everyone'], ['automation', 'Automations'], ...users.map(u => [u.id, u.name])]),
    sel('Date', 'range', RANGES),
    f.range === 'custom' ? [h('input.in', { type: 'date', value: f.from, 'aria-label': 'From date', style: { width: 'auto' }, on: { change: e => { f.from = e.target.value; reload(); } } }), 'to', h('input.in', { type: 'date', value: f.to, 'aria-label': 'To date', style: { width: 'auto' }, on: { change: e => { f.to = e.target.value; reload(); } } })] : null,
    dirty ? h('button.btn.ghost.sm', { on: { click: () => { Object.assign(f, { q: '', cat: '', op: '', user: '', range: 'any', from: '', to: '' }); reload(); } } }, 'Clear') : null,
    h('span.grow'), h('button.btn.ghost.sm', { title: 'Check for new activity', on: { click: () => load(false) } }, icon('repeat', 13), 'Refresh'));
  const list = h('div.alist');
  let day = '';
  for (const r of rows) {
    const d = dayLabel(r.at); if (d !== day) { day = d; list.append(h('div.mh', { style: { padding: '14px 0 4px' } }, d)); }
    list.append(h('div.drow.arow', { style: { cursor: 'default', alignItems: 'flex-start' } }, who(r), line(r),
      h('span.hint.chipcat', r.cat), r.redacted ? h('span.hint', { title: 'Private' }, icon('lock', 12)) : null, h('span.hint.at', { title: stamp(r.at) }, new Date(r.at).toLocaleTimeString('en-AU', { hour: 'numeric', minute: '2-digit' }), h('span.agotxt', ' · ' + ago(r.at)))));
  }
  const body = state === 'loading' && !rows.length ? h('div.hint', { style: { padding: '24px 0' } }, 'Loading…') : failed ? h('div.empty', icon('x', 28), h('p', 'Couldn’t load the activity log.'), h('button.btn.secondary', { on: { click: reload } }, 'Try again'))
    : !rows.length ? h('div.empty', icon('clock', 28), h('p', dirty ? 'Nothing matches those filters.' : 'No activity yet.')) : list;
  return h('div.pad-v', h('div.ph', h('h1', 'Activity'), h('span.grow'), h('span.hint', 'Every change, with who and when. Private items show the event only.')),
    h('div', { style: { maxWidth: '1120px' } }, bar, body, more ? h('div.row', { style: { justifyContent: 'center', padding: '12px' } }, h('button.btn.secondary.sm', { on: { click: () => load(true) } }, state === 'loading' ? 'Loading…' : 'Show older')) : null));
}
