// Admin screens (docs/08 section 12). Admins only; the server enforces it too.
import { h, clear, icon, avatar, toast, confirmBox, openModal, promptBox, ago, fmtSize, fmtDate, field, selectPop, colourOf, COLOURS, menu } from '../core.js';
import * as St from '../store.js';
import { S, all, get, cmd, getJSON } from '../store.js';
import { trashCard } from './settings.js';
import * as Auto from './automations.js';
import * as T from '../tasks.js';
import { openFile, viewUrl } from '../viewer.js';
import { openBrowse } from './browse.js';

const TABS = [['statuses', 'Statuses'], ['fields', 'Fields'], ['people', 'People'], ['projects', 'Projects'], ['storage', 'Storage'], ['backups', 'Backups'], ['library', 'Library'], ['templates', 'Templates'], ['trash', 'Trash'], ['about', 'About']];
export const title = ([t]) => 'Admin' + (t ? ' · ' + ((TABS.find(x => x[0] === t) || [])[1] || '') : '');
const redraw = () => window.dispatchEvent(new Event('basana:sel'));
const cache = {}; function load(key, url, then) { if (cache[key] === undefined) { cache[key] = null; getJSON(url).then(r => { cache[key] = r || false; redraw(); }); } return cache[key]; }
const refresh = key => { delete cache[key]; redraw(); };

export function render([tab]) {
  if (!S.me.admin) return h('div.pad-v', h('div.empty', icon('lock', 28), h('p', 'Only admins can see this.')));
  tab = tab || 'statuses';
  const body = ({ statuses, fields, people, projects, storage, backups, library, templates, trash: () => trashCard(), about })[tab] || statuses;
  return h('div.pad-v', h('div.ph', h('h1', 'Admin')), h('div.tabs', { style: { marginBottom: '16px' } }, TABS.map(([k, l]) => h('a', { href: '/admin/' + k, class: tab === k ? 'on' : '' }, l))), body());
}
function statuses() {
  const list = St.activeStatuses(), retired = all('statuses').filter(s => s.retired);
  const edit = async s => { const name = h('input.in', { value: s ? s.name : '' }), type = h('select.in', ['open', 'waiting', 'done'].map(t => h('option', { value: t, selected: s && s.type === t }, t))), col = h('select.in', Object.keys(COLOURS).map(c => h('option', { value: c, selected: s && s.colour === c }, c)));
    openModal({ title: s ? 'Edit status' : 'New status', body: h('div', field('Name', name), field('Type', type, 'Done statuses complete a task. Waiting shows it is parked.'), field('Colour', col)), actions: [{ label: 'Cancel' }, { label: 'Save', kind: 'primary', onClick: async () => { const a = { name: name.value.trim(), type: type.value, colour: col.value }; if (!a.name) return false; const r = await cmd(s ? 'status.update' : 'status.create', s ? { id: s.id, ...a } : a); return r.ok; } }] }); };
  return h('div.card', h('h3', 'Statuses', h('span.grow'), h('button.btn.primary.sm', { on: { click: () => edit() } }, icon('plus', 13), 'New status')),
    list.map((s, i) => h('div.drow', { style: { cursor: 'default' } }, h('span.dot', { style: { background: colourOf(s.colour) } }), h('span.tt', s.name, s.is_default ? h('span.chip', { style: { marginLeft: '8px', cursor: 'default' } }, 'Default') : null), h('span.hint', s.type),
      h('button.ib', { 'aria-label': 'Move up', disabled: !i, on: { click: () => cmd('status.move', { id: s.id, before: list[i - 1].id }) } }, icon('up', 14)), h('button.ib', { 'aria-label': 'Move down', disabled: i === list.length - 1, on: { click: () => cmd('status.move', { id: s.id, after: list[i + 1].id }) } }, icon('down', 14)),
      h('button.ib', { 'aria-label': 'More', on: { click: e => menu(e.currentTarget, [{ label: 'Edit', icon: 'edit', onClick: () => edit(s) }, !s.is_default && s.type === 'open' && { label: 'Make default', onClick: () => cmd('status.set_default', { id: s.id }) }, { label: 'Retire', icon: 'archive', danger: true, onClick: () => cmd('status.retire', { id: s.id, retired: true }) }], { align: 'right' }) } }, icon('more')))),
    retired.length ? [h('div.mh', 'Retired'), retired.map(s => h('div.drow', { style: { cursor: 'default' } }, h('span.dot', { style: { background: colourOf(s.colour) } }), h('span.tt.mute', s.name), h('button.btn.ghost.sm', { on: { click: () => cmd('status.retire', { id: s.id, retired: false }) } }, 'Restore')))] : null);
}
function fields() {
  const edit = f => { const name = h('input.in', { value: f ? f.name : '' }), type = h('select.in', { disabled: !!f }, ['text', 'number', 'date', 'dropdown', 'multi', 'person'].map(t => h('option', { value: t, selected: f && f.type === t }, t))), opts = h('textarea.in', { rows: 4, placeholder: 'One option per line', value: f && f.options ? f.options.map(o => o.name).join('\n') : '' });
    openModal({ title: f ? 'Edit field' : 'New field', body: h('div', field('Name', name), field('Type', type), field('Options (dropdown and multi)', opts)), actions: [{ label: 'Cancel' }, { label: 'Save', kind: 'primary', onClick: async () => { const lines = opts.value.split('\n').map(x => x.trim()).filter(Boolean); const old = new Map(((f && f.options) || []).map(o => [o.name, o])); const options = lines.map((n, i) => old.get(n) || { id: n.toLowerCase().replace(/[^a-z0-9]+/g, '_').slice(0, 24) || 'o' + i, name: n, colour: 'grey' });
      const r = await cmd(f ? 'field.update' : 'field.create', f ? { id: f.id, name: name.value.trim(), options } : { name: name.value.trim(), type: type.value, options }); return r.ok; } }] }); };
  const l = all('fields').sort((a, b) => a.pos - b.pos);
  return h('div.card', h('h3', 'Custom fields', h('span.grow'), h('button.btn.primary.sm', { on: { click: () => edit() } }, icon('plus', 13), 'New field')), l.map(f => h('div.drow', { style: { cursor: 'default' } }, h('span.tt', { class: f.retired ? 'mute' : '' }, f.name), h('span.hint', f.type + (f.options ? ` · ${f.options.length} options` : '')), h('button.btn.ghost.sm', { on: { click: () => edit(f) } }, 'Edit'), h('button.btn.ghost.sm', { on: { click: () => cmd('field.retire', { id: f.id, retired: !f.retired }) } }, f.retired ? 'Restore' : 'Retire'))), !l.length ? h('div.hint', 'No fields.') : null);
}
function people() {
  const us = all('users').sort((a, b) => a.name.localeCompare(b.name)), inactive = new Set(us.filter(u => !u.active).map(u => u.id));
  const orphanP = all('projects').filter(p => inactive.has(p.owner_id)), orphanT = all('tasks').filter(t => t.assignee_id && inactive.has(t.assignee_id));
  const adminIds = new Set(us.filter(u => u.admin).map(u => u.id));
  return h('div', h('div.card', h('h3', 'People'), h('p.hint', 'Names and access come from Captain’s Tools. Admins are managed here.'), h('table.t', h('thead', h('tr', ['Name', 'Access', 'Role', 'Active', 'Admin'].map(c => h('th', c)))), h('tbody', us.map(u => h('tr', h('td', avatar(u, 22), ' ', u.name, h('div.hint', u.email || ''), u.id === 'local' && !St.me().open_mode ? h('button.btn.ghost.sm', { style: { marginTop: '4px' }, title: 'Delete this built-in test account. Its projects, tasks and comments move to you.', on: { click: removeLocal } }, 'Remove this account') : null), h('td', u.access), h('td', u.role || ''), h('td', h('button.sw', { class: u.active ? 'on' : '', 'aria-label': 'Active', on: { click: () => cmd('user.set_active', { user_id: u.id, active: !u.active }) } })),
    h('td', h('button.sw', { class: (u.admin || adminIds.has(u.id) ? 'on' : '') + (u.env_admin ? ' locked' : ''), disabled: !!u.env_admin, style: u.env_admin ? { opacity: '.5', cursor: 'not-allowed' } : null, 'aria-label': 'Admin', title: u.env_admin ? 'Admin is set in the server settings (BASANA_ADMINS) and can’t be changed here' : (u.admin ? 'Remove Admin rights' : 'Make this person an Admin'), on: { click: () => { if (!u.env_admin) cmd(u.admin ? 'admin.remove' : 'admin.add', { user_id: u.id }); } } }))))))),
    orphanP.length || orphanT.length ? h('div.card', { style: { marginTop: '14px' } }, h('h3', 'Needs a new owner'), orphanP.map(p => h('div.drow', { style: { cursor: 'default' } }, icon('folder', 14), h('span.tt', p.name), h('span.hint', 'owner is inactive'), h('button.btn.secondary.sm', { on: { click: e => selectPop(e.currentTarget, St.editors().map(u => ({ value: u.id, label: u.name })), '', v => cmd('project.reassign_owner', { id: p.id, user_id: v })) } }, 'Reassign'))), orphanT.length ? h('div.hint', `${orphanT.length} task${orphanT.length > 1 ? 's are' : ' is'} assigned to inactive people.`) : null) : null);
}
function projects() {
  const ps = all('projects').sort((a, b) => a.name.localeCompare(b.name));
  return h('div.card', h('h3', 'All projects'), h('table.t', h('thead', h('tr', ['Name', 'Visibility', 'Owner', ''].map(c => h('th', c)))), h('tbody', ps.map(p => h('tr', h('td', h('span.dot', { style: { background: p.colour || '#6fbf73' } }), ' ', p.name, p.archived ? h('span.hint', ' (archived)') : ''), h('td', p.visibility), h('td', St.uname(p.owner_id), !(St.user(p.owner_id) || {}).active ? h('span.chip.overdue', { style: { marginLeft: '6px', cursor: 'default' } }, 'inactive') : ''),
    h('td', h('button.btn.ghost.sm', { on: { click: e => selectPop(e.currentTarget, St.editors().map(u => ({ value: u.id, label: u.name })), p.owner_id, v => cmd('project.reassign_owner', { id: p.id, user_id: v })) } }, 'Reassign owner')))))));
}
// A file in the Largest files list: opens the in-app viewer; and the task it is on, when this admin may see that task.
const fileLink = a => h('a.fname', { href: viewUrl(a), title: 'Preview this file', on: { click: e => { if (e.ctrlKey || e.metaKey || e.shiftKey || e.button) return; e.preventDefault(); openFile(a, [a]); } } }, a.filename);
function taskHint(id) {
  const t = get('tasks', id); if (!t) return h('div.hint', icon('lock', 11), ' On a private task');
  const pl = T.plcOf(id).map(p => (get('projects', p.project_id) || {}).name).filter(Boolean);
  return h('div.hint', 'on ', h('a.fname', { href: '?task=' + id, title: 'Open this task', on: { click: e => { if (e.ctrlKey || e.metaKey || e.shiftKey || e.button) return; e.preventDefault(); T.openTask(id); } } }, t.title || '(untitled)'), pl.length ? ' · ' + pl.join(', ') : ' · personal task');
}
function storage() {
  const s = load('storage', '/api/admin/storage'); if (!s) return h('div.card', s === false ? 'Couldn’t load.' : 'Loading…');
  const bar = (l, n) => h('div.drow', { style: { cursor: 'default' } }, h('span.tt', l), h('span', fmtSize(n)));
  return h('div', h('div.card', h('h3', 'Storage'), bar('Database and data folder', s.data_bytes), bar(`Uploads (${s.attachments_files} files)`, s.attachments_bytes), bar(`Backups (${s.backups})`, s.backups_bytes), s.disk_free_bytes ? bar('Disk free', s.disk_free_bytes) : null),
    h('div.card', { style: { marginTop: '14px' } }, h('h3', 'Largest files', h('span.grow'), h('button.btn.ghost.sm', { on: { click: () => openBrowse('files') } }, 'Browse all files')), (s.largest || []).length ? (s.largest || []).map(a => h('div.drow', { style: { cursor: 'default' } }, icon('file', 14), h('span.tt', fileLink(a), taskHint(a.task_id)), h('span.hint', a.uploader || ''), h('span', fmtSize(a.size)), h('a.btn.ghost.sm', { href: `/files/${a.id}/${encodeURIComponent(a.filename)}`, download: a.filename }, icon('dl', 13)),
      h('button.btn.ghost.sm', { on: { click: async () => { const note = await promptBox({ title: 'Remove file', label: 'Note (shown on the task)', value: 'Removed by an admin to free space' }); if (note != null) { const r = await cmd('attachment.admin_remove', { id: a.id, note }); if (r.ok) refresh('storage'); } } } }, 'Remove'))) : h('div.hint', 'No uploads.')),
    h('div.card', { style: { marginTop: '14px' } }, h('h3', 'By project'), (s.top_projects || []).map(p => { const pr = get('projects', p.id), nm = pr ? h('a.fname', { href: '/p/' + p.id, title: 'Open this project', on: { click: e => { if (e.ctrlKey || e.metaKey || e.shiftKey || e.button) return; e.preventDefault(); window.basanaGo('/p/' + p.id); } } }, p.name) : h('span', { title: 'A private project: admins can see its name and size only' }, icon('lock', 12), ' ', p.name);
      return h('div.drow', { style: { cursor: 'default' } }, h('span.tt', nm), h('span.hint', p.files + (p.files === 1 ? ' file' : ' files')), h('span', fmtSize(p.bytes))); }),
      s.personal && s.personal.files ? h('div.drow', { style: { cursor: 'default' } }, h('span.tt', icon('lock', 12), ' Personal tasks (not in a project)', h('div.hint', 'Only their owners can see these')), h('span.hint', s.personal.files + (s.personal.files === 1 ? ' file' : ' files')), h('span', fmtSize(s.personal.bytes))) : null));
}
function backups() {
  const b = load('backups', '/api/admin/backups'); const a = load('about', '/api/admin/about');
  const when = iso => new Date(iso).toLocaleString('en-AU', { timeZone: 'Australia/Brisbane', weekday: 'short', day: 'numeric', month: 'short', hour: 'numeric', minute: '2-digit' });
  const day = iso => new Date(iso).toLocaleDateString('en-AU', { timeZone: 'Australia/Brisbane', day: 'numeric', month: 'short', year: 'numeric' });
  const items = b && b.items ? b.items : [];
  return h('div.card', h('h3', 'Backups', h('span.grow'), h('button.btn.primary.sm', { title: 'Write a backup of the database right now', on: { click: async e => { e.target.disabled = true; const r = await fetch('/api/admin/backup', { method: 'POST', headers: { 'X-Requested-With': 'basana' } }); const j = await r.json().catch(() => ({})); toast(r.ok ? 'Backup done' : (j.error || 'Backup failed'), { kind: r.ok ? 'info' : 'error' }); refresh('backups'); refresh('about'); } } }, 'Back up now')),
    b ? h('div.hint', { style: { marginBottom: '6px' } }, `Next automatic backup: ${when(b.next_backup)} (every night at ${b.backup_time}). The newest ${b.keep} are kept; older ones are removed automatically.`) : null,
    a && a.last_backup ? h('div.hint', 'Last backup ' + ago(a.last_backup)) : null,
    b ? (items.length ? items.map(x => h('div.drow', { style: { cursor: 'default' } }, icon('archive', 14), h('span.tt', x.name, h('div.hint', `Made ${ago(x.at)} · removed automatically about ${day(x.removed_about)}`)), h('span', fmtSize(x.size)), h('a.btn.ghost.sm', { href: '/api/admin/backups/' + encodeURIComponent(x.name), download: x.name, title: 'Download this backup' }, icon('dl', 13)), h('button.btn.secondary.sm', { title: 'Replace everything with this backup', on: { click: e => restore(x, e.currentTarget) } }, 'Restore'))) : h('div.hint', 'No backups yet.')) : h('div.hint', b === false ? 'Couldn’t load.' : 'Loading…'),
    h('p.hint', { style: { marginTop: '10px' } }, 'Backups stay on this server. Copy the data/backups folder somewhere else as well. Backups hold tasks, comments and settings; uploaded files are stored separately in data/files and are not changed by a restore.'));
}
async function restore(x, btn) {
  const when = new Date(x.at).toLocaleString('en-AU', { timeZone: 'Australia/Brisbane', weekday: 'short', day: 'numeric', month: 'short', hour: 'numeric', minute: '2-digit' });
  const ok = await confirmBox({ title: 'Restore this backup?', danger: true, confirmLabel: 'Restore',
    body: `This replaces ALL tasks, comments, projects and settings with how they were on ${when}. Anything changed since then is lost. Remeberall makes a fresh backup of the current data first, so you can undo this by restoring that one. Everyone's browser reloads. People stay signed in, and uploaded files and Google connections are not touched.` });
  if (!ok) return; btn.disabled = true; btn.textContent = 'Restoring…';
  let r, j = {}; try { r = await fetch('/api/admin/restore', { method: 'POST', headers: { 'X-Requested-With': 'basana', 'Content-Type': 'application/json' }, body: JSON.stringify({ name: x.name }) }); j = await r.json().catch(() => ({})); } catch { r = null; }
  if (!r || !r.ok) { btn.disabled = false; btn.textContent = 'Restore'; return toast((j && (j.error || j.message)) || 'The restore failed. Nothing was changed.', { kind: 'error' }); }
  toast('Restored. A backup of the data before the restore is saved as ' + j.safety_backup + '. Reloading…'); setTimeout(() => location.reload(), 1800);
}
const cl = o => JSON.parse(JSON.stringify(o));
function libraryEdit(x) {
  const body = cl(x.body || {}); const d = { triggers: body.triggers || [], conditions: body.conditions && body.conditions.op ? body.conditions : { op: 'and', items: [] }, actions: body.actions || [] };
  Auto.resolveLabels(d);
  const name = h('input.in', { value: x.name, 'aria-label': 'Name', title: 'The name people see in the library' }), desc = h('input.in', { value: x.description || '', 'aria-label': 'Description', title: 'A short line saying what it does' });
  const host = h('div'); const draw = () => clear(host).append(Auto.blocksEditor(d, draw)); draw();
  openModal({ title: 'Edit library automation', wide: true, body: h('div', field('Name', name), field('Description', desc), h('div', { style: { marginTop: '10px' } }, host)),
    actions: [{ label: 'Cancel' }, { label: 'Save', kind: 'primary', onClick: async () => {
      if (!name.value.trim()) { toast('Give it a name', { kind: 'error' }); return false; }
      const r = await cmd('library.update', { id: x.id, name: name.value.trim(), description: desc.value.trim(), body: { name: name.value.trim(), triggers: d.triggers, conditions: d.conditions.items.length ? d.conditions : null, actions: d.actions } });
      if (!r.ok) return false; toast('Saved');
    } }] });
}
function library() {
  const l = all('library');
  return h('div.card', h('h3', 'Automation library'), h('p.hint', 'Ready-made automations anyone can add to a project. Edit one to change what future copies do; copies already added are not affected.'),
    l.length ? l.map(x => h('div.drow', { style: { cursor: 'default' } }, icon('bolt', 14), h('span.tt', x.name, h('div.hint', x.description)),
      h('button.btn.secondary.sm', { title: 'Change the triggers, conditions and actions', on: { click: () => libraryEdit(x) } }, icon('edit', 13), 'Edit'),
      h('button.btn.ghost.sm', { title: 'Delete this library item', on: { click: async () => { if (await confirmBox({ title: 'Delete “' + x.name + '”?', body: 'Automations already imported keep working.', confirmLabel: 'Delete', danger: true })) cmd('library.delete', { id: x.id }); } } }, 'Delete'))) : h('div.hint', 'The library is empty. Save an automation to it from a project.'));
}
function templateEdit(x) {
  const spec = cl(x.spec || { sections: [] }); spec.sections = spec.sections || [];
  const name = h('input.in', { value: x.name, 'aria-label': 'Name', title: 'Template name' }), desc = h('input.in', { value: x.description || '', 'aria-label': 'Description', title: 'A short line saying what this template is for' });
  const host = h('div');
  const num = (v, on, ph, ttl) => h('input.in', { type: 'number', value: v ?? '', placeholder: ph, title: ttl, style: { width: '84px' }, on: { change: e => on(e.target.value === '' ? undefined : Math.round(+e.target.value)) } });
  const taskRow = (t, list, i, draw, depth) => h('div', { style: { marginLeft: depth * 20 + 'px', marginTop: '6px' } }, h('div.row', h('input.in.grow', { value: t.title, 'aria-label': 'Task title', title: 'Task title', on: { input: e => { t.title = e.target.value; } } }),
    num(t.start_off, v => { t.start_off = v; }, 'start +d', 'Start date, in days after the project starts'), num(t.due_off, v => { t.due_off = v; }, 'due +d', 'Due date, in days after the project starts'),
    h('label.row', { title: 'Mark as a milestone', style: { gap: '4px' } }, h('input', { type: 'checkbox', checked: !!t.milestone, on: { change: e => { t.milestone = e.target.checked || undefined; } } }), 'Milestone'),
    depth === 0 ? h('button.ib', { title: 'Add a subtask', 'aria-label': 'Add subtask', on: { click: () => { (t.subtasks = t.subtasks || []).push({ title: 'New subtask' }); draw(); } } }, icon('plus', 14)) : null,
    h('button.ib', { title: 'Remove this task', 'aria-label': 'Remove task', on: { click: () => { list.splice(i, 1); draw(); } } }, icon('trash', 14))),
    (t.subtasks || []).map((st, j) => taskRow(st, t.subtasks, j, draw, depth + 1)));
  const draw = () => {
    clear(host).append(spec.sections.map((sec, si) => h('div.card', { style: { marginBottom: '10px' } },
      h('div.row', h('input.in.grow', { value: sec.name, 'aria-label': 'Section name', title: 'Section name', on: { input: e => { sec.name = e.target.value; } } }),
        si > 0 ? h('button.ib', { title: 'Move section up', 'aria-label': 'Move up', on: { click: () => { [spec.sections[si - 1], spec.sections[si]] = [spec.sections[si], spec.sections[si - 1]]; draw(); } } }, icon('up', 14)) : null,
        si < spec.sections.length - 1 ? h('button.ib', { title: 'Move section down', 'aria-label': 'Move down', on: { click: () => { [spec.sections[si + 1], spec.sections[si]] = [spec.sections[si], spec.sections[si + 1]]; draw(); } } }, icon('down', 14)) : null,
        h('button.ib', { title: 'Remove this section and its tasks', 'aria-label': 'Remove section', on: { click: () => { spec.sections.splice(si, 1); draw(); } } }, icon('trash', 14))),
      (sec.tasks = sec.tasks || []).map((t, i) => taskRow(t, sec.tasks, i, draw, 0)),
      h('button.btn.ghost.sm', { style: { marginTop: '6px' }, title: 'Add a task to this section', on: { click: () => { sec.tasks.push({ title: 'New task' }); draw(); } } }, icon('plus', 13), 'Add task'))),
      h('button.btn.secondary.sm', { title: 'Add a section', on: { click: () => { spec.sections.push({ name: 'New section', tasks: [] }); draw(); } } }, icon('plus', 13), 'Add section'),
      (spec.automations || []).length ? h('div.card', { style: { marginTop: '10px' } }, h('h3', 'Automations in this template'), h('p.hint', 'To change what one does, edit the same automation in the Library, or save a project with the new version as a new template.'),
        spec.automations.map((a, i) => h('div.drow', { style: { cursor: 'default' } }, icon('bolt', 14), h('span.tt', a.name || 'Automation'), h('button.btn.ghost.sm', { title: 'Remove this automation from the template', on: { click: () => { spec.automations.splice(i, 1); draw(); } } }, 'Remove')))) : null);
  }; draw();
  openModal({ title: 'Edit template', wide: true, body: h('div', field('Name', name), field('Description', desc), h('p.hint', 'Offsets are days after the project’s start date. Leave them empty for no date.'), host),
    actions: [{ label: 'Cancel' }, { label: 'Save', kind: 'primary', onClick: async () => {
      if (!name.value.trim()) { toast('Give it a name', { kind: 'error' }); return false; }
      const r = await cmd('template.update', { id: x.id, name: name.value.trim(), description: desc.value.trim(), spec }); if (!r.ok) return false; toast('Saved');
    } }] });
}
function templates() {
  const l = all('templates');
  return h('div.card', h('h3', 'Project templates'), h('p.hint', 'Used when someone starts a project from a template. Edit the sections and tasks a new project begins with.'),
    l.length ? l.map(x => h('div.drow', { style: { cursor: 'default' } }, icon('folder', 14), h('span.tt', x.name, h('div.hint', x.description || '')),
      h('button.btn.secondary.sm', { title: 'Change the sections, tasks and dates', on: { click: () => x.spec ? templateEdit(x) : toast('Still loading, try again in a moment') } }, icon('edit', 13), 'Edit'),
      h('button.btn.ghost.sm', { title: 'Delete this template', on: { click: async () => { if (await confirmBox({ title: 'Delete “' + x.name + '”?', body: 'Projects made from it are not affected.', confirmLabel: 'Delete', danger: true })) cmd('template.delete', { id: x.id }); } } }, 'Delete'))) : h('div.hint', 'No templates yet. Save a project as a template from its settings.'));
}
function about() {
  const a = load('about', '/api/admin/about'); if (!a) return h('div.card', a === false ? 'Couldn’t load.' : 'Loading…');
  const row = (l, v, ok) => h('div.drow', { style: { cursor: 'default' } }, ok == null ? null : h('span.dot', { style: { background: ok ? 'var(--green)' : 'var(--red)' } }), h('span.tt', l), h('span.hint', v));
  const n = a.notifications || {};
  return h('div', h('div.card', h('h3', 'About'), row('Version', `${a.version} (${a.commit || 'dev'})`), row('Built', a.built || ''), row('Time zone', a.tz), row('Address', a.app_url), row('Database', fmtSize(a.db_bytes || 0)), row('Users', a.users), row('Sign-in', a.sso && a.sso.configured ? 'Captain’s Tools (audience ' + a.sso.audience + ')' : a.auth_mode === 'accounts' ? 'Local accounts (basana user add on the server).' : a.password_login ? 'Shared password (BASANA_PASSWORD). Everyone who signs in is the same admin user.' : 'Open mode. Anyone who can reach this address is an admin.', (a.sso && a.sso.configured) || !!a.password_login),
    row('Google', a.google && a.google.enabled ? 'Enabled' : 'Not configured', a.google && a.google.enabled), row('Notifications', n.configured ? `Configured · ${n.outbox_depth || 0} waiting · ${n.skipped || 0} skipped` : (a.open_mode ? 'In-app bell only (standalone)' : 'Not configured (needs CT_NOTIFY_URL and SSO_SECRET)'), a.open_mode ? null : !!n.configured),
    n.configured && h('div.row', { style: { marginTop: '10px' } }, h('button.btn.secondary.sm', { on: { click: async () => { const r = await fetch('/api/admin/test-notify', { method: 'POST', headers: { 'X-Requested-With': 'basana' } }); const j = await r.json().catch(() => ({})); toast(j.ok === false ? j.error : 'Test sent. Check Captain’s Tools.', { kind: j.ok === false ? 'error' : 'info' }); } } }, 'Send test notification'))),
    h('div.card', { style: { marginTop: '14px' } }, h('h3', 'Recent admin actions'), (a.admin_log || []).map(l => h('div.drow', { style: { cursor: 'default' } }, h('span.hint', { style: { width: '90px' } }, ago(l.at)), h('span.tt', St.uname(l.actor) + ' · ' + l.action + (l.detail ? ' · ' + l.detail : ''))))));
}

async function removeLocal() {
  if (!await confirmBox({ title: 'Remove the Local user?', body: 'This is the built-in account used before Captain’s Tools sign-in was turned on. Everything it owns or created (projects, tasks, comments, automations) is handed to you, and its personal settings are deleted. This can’t be undone.', confirmLabel: 'Remove and hand over to me', danger: true })) return;
  const r = await cmd('admin.remove_local_user', {});
  if (r && r.ok) { toast('Local user removed'); await St.clearLocal(); setTimeout(() => location.reload(), 600); }
}
