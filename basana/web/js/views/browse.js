// "Browse" windows for the three kinds of things attached to tasks: uploaded files, linked Google Drive files and
// linked emails. Each has search, filters and sorting so they stay usable as they grow. Opened from Home widgets
// and from the Admin storage screen.
import { h, clear, icon, avatar, openModal, ago, fmtSize } from '../core.js';
import * as St from '../store.js';
import { S, all, get } from '../store.js';
import * as T from '../tasks.js';
import { tasksFor } from './mytasks.js';
import { openFile, canPreview, viewUrl, downloadUrl } from '../viewer.js';
import { mailUrl } from '../google.js';

const EXTS = {
  Images: 'png jpg jpeg gif webp bmp avif svg ico heic', PDFs: 'pdf', Documents: 'doc docx odt rtf txt md pages', Spreadsheets: 'xls xlsx csv tsv ods numbers',
  Presentations: 'ppt pptx odp key', 'Video and audio': 'mp4 m4v mov webm mkv avi mp3 wav ogg m4a flac aac', Archives: 'zip 7z rar tar gz tgz', Drawings: 'dwg dxf skp',
};
const extOf = n => String(n || '').toLowerCase().split('.').pop();
export const fileCat = a => { const e = extOf(a.filename); for (const k in EXTS) if (EXTS[k].split(' ').includes(e)) return k; return 'Other'; };
export const driveCat = a => { const m = String(a.mime || ''); return m.includes('document') ? 'Docs' : m.includes('spreadsheet') ? 'Sheets' : m.includes('presentation') ? 'Slides' : m.endsWith('folder') ? 'Folders' : m === 'application/pdf' ? 'PDFs' : m.startsWith('image/') ? 'Images' : m.startsWith('video/') ? 'Video' : 'Other'; };

const projectsOf = id => T.plcOf(id).map(p => St.project(p.project_id)).filter(Boolean);
const DAYS = { any: 'Any time', 7: 'Last 7 days', 30: 'Last 30 days', 90: 'Last 90 days' };
const within = (iso, days) => days === 'any' || (iso && Date.now() - new Date(iso).getTime() <= +days * 864e5);

// kind: 'files' | 'links' | 'emails'. preset: { project, scope } to open already filtered.
export function openBrowse(kind, preset = {}) {
  const C = CONFIG[kind], st = { q: '', scope: preset.scope || 'mine', project: preset.project ? String(preset.project) : '', cat: '', who: '', days: 'any', sort: C.sorts[0][0], limit: 100 };
  const q = h('input.in', { placeholder: C.placeholder, 'aria-label': 'Search', style: { flex: '1 1 220px' }, on: { input: e => { st.q = e.target.value; st.limit = 100; draw(); } } });
  const sel = (label, key, opts) => h('select.in', { 'aria-label': label, title: label, style: { width: 'auto' }, on: { change: e => { st[key] = e.target.value; st.limit = 100; if (key === 'scope') build(); draw(); } } }, opts.map(([v, t]) => h('option', { value: v, selected: String(st[key]) === String(v) }, t)));
  const list = h('div'), count = h('span.hint'), bar = h('div.row.wrap', { style: { gap: '8px', marginBottom: '10px' } });
  const getItems = () => { const l = C.items(); if (st.scope === 'all') return l; const m = mineIds(); return l.filter(x => m.has(+x.task_id)); };
  let layer = null; const close = () => layer && layer.close();
  const build = () => {
    const items = getItems();
    const projs = new Map(); items.forEach(x => projectsOf(x.task_id).forEach(p => projs.set(String(p.id), p.name)));
    if (st.project && !projs.has(st.project)) { const p = St.project(st.project); if (p) projs.set(String(p.id), p.name); }
    const cats = [...new Set(items.map(C.cat))].sort(), who = [...new Set(items.map(C.who).filter(Boolean))];
    clear(bar).append(q,
      sel('Whose tasks', 'scope', [['mine', 'My tasks'], ['all', 'Everything I can see']]),
      C.cats ? sel('Type', 'cat', [['', 'All types'], ...cats.map(c => [c, c])]) : null,
      sel('Project', 'project', [['', 'All projects'], ...[...projs].sort((a, b) => a[1].localeCompare(b[1])).map(([id, n]) => [id, n])]),
      C.whoLabel ? sel(C.whoLabel, 'who', [['', C.whoAll], ...who.map(u => [u, St.uname(u)])]) : null,
      sel('When', 'days', Object.entries(DAYS)), sel('Sort', 'sort', C.sorts), count);
  };
  function draw() {
    const items = getItems(), needle = st.q.trim().toLowerCase();
    let out = items.filter(x => (!st.cat || C.cat(x) === st.cat) && (!st.who || C.who(x) === st.who) && within(C.at(x), st.days)
      && (!st.project || projectsOf(x.task_id).some(p => String(p.id) === st.project)) && (!needle || C.text(x).toLowerCase().includes(needle)));
    out = out.sort(C.sorts.find(s => s[0] === st.sort)[2]);
    count.textContent = out.length === items.length ? `${out.length} ${out.length === 1 ? C.one : C.many}` : `${out.length} of ${items.length}`; count.style.marginLeft = 'auto';
    clear(list);
    if (!out.length) return list.append(h('div.empty', icon(C.icon, 28), h('p', items.length ? 'Nothing matches those filters.' : C.empty)));
    const prev = out.filter(x => kind === 'files' && canPreview(x));
    out.slice(0, st.limit).forEach(x => list.append(C.row(x, { close, prev })));
    if (out.length > st.limit) list.append(h('div.row', { style: { justifyContent: 'center', padding: '10px' } }, h('button.btn.secondary.sm', { on: { click: () => { st.limit += 200; draw(); } } }, `Show more (${out.length - st.limit} left)`)));
  }
  build(); draw();
  layer = openModal({ title: C.title, wide: true, body: h('div.browse', bar, h('div.blist', list)) });
  return layer;
}

const taskLine = (x, close) => {
  const t = get('tasks', x.task_id); if (!t) return h('span.hint', 'A task you can’t open');
  const pn = projectsOf(x.task_id).map(p => p.name);
  return h('span.hint', 'on ', h('a.fname', { href: '?task=' + t.id, title: 'Open this task', on: { click: e => { if (e.ctrlKey || e.metaKey || e.shiftKey || e.button) return; e.preventDefault(); close(); T.openTask(t.id); } } }, t.title || '(untitled)'), pn.length ? ' · ' + pn.join(', ') : ' · personal');
};
const mineIds = () => new Set(tasksFor(S.me.uid).map(t => +t.id));

const CONFIG = {
  files: {
    title: 'Attached files', icon: 'clip', one: 'file', many: 'files', placeholder: 'Search file names or tasks', empty: 'No files have been attached yet.', cats: true, whoLabel: 'Uploaded by', whoAll: 'Anyone',
    sorts: [['new', 'Newest first', (a, b) => (b.at || '').localeCompare(a.at || '')], ['old', 'Oldest first', (a, b) => (a.at || '').localeCompare(b.at || '')], ['big', 'Largest first', (a, b) => b.size - a.size], ['name', 'Name A to Z', (a, b) => a.filename.localeCompare(b.filename)]],
    items: () => all('attachments').filter(a => !a.removed && +a.task_id), cat: fileCat, who: a => a.user_id, at: a => a.at,
    text: a => a.filename + ' ' + ((get('tasks', a.task_id) || {}).title || '') + ' ' + projectsOf(a.task_id).map(p => p.name).join(' '),
    row: (a, { close, prev }) => h('div.drow.brow', { style: { cursor: 'default' } }, icon('file', 16),
      h('span.tt', h('a.fname', { href: viewUrl(a), target: canPreview(a) ? null : '_blank', rel: 'noopener', title: canPreview(a) ? 'Preview' : 'Open in your browser', on: { click: e => { if (e.ctrlKey || e.metaKey || e.shiftKey || e.button) return; if (canPreview(a)) { e.preventDefault(); openFile(a, prev); } } } }, a.filename), h('div', taskLine(a, close))),
      h('span.hint', fileCat(a)), h('span.hint', St.uname(a.user_id)), h('span.hint', ago(a.at)), h('span', fmtSize(a.size)),
      h('a.ib', { href: downloadUrl(a), download: a.filename, 'aria-label': 'Download ' + a.filename, title: 'Download' }, icon('dl', 14))),
  },
  links: {
    title: 'Linked files', icon: 'folder', one: 'link', many: 'links', placeholder: 'Search linked file names or tasks', empty: 'No Google Drive files have been linked to tasks yet.', cats: true, whoLabel: 'Linked by', whoAll: 'Anyone',
    sorts: [['new', 'Newest first', (a, b) => (b.added_at || '').localeCompare(a.added_at || '')], ['old', 'Oldest first', (a, b) => (a.added_at || '').localeCompare(b.added_at || '')], ['name', 'Name A to Z', (a, b) => a.name.localeCompare(b.name)]],
    items: () => all('linked_files').filter(a => +a.task_id), cat: driveCat, who: a => a.added_by, at: a => a.added_at,
    text: a => a.name + ' ' + ((get('tasks', a.task_id) || {}).title || '') + ' ' + projectsOf(a.task_id).map(p => p.name).join(' '),
    row: (a, { close }) => h('div.drow.brow', { style: { cursor: 'default' } }, a.icon_url ? h('img', { src: a.icon_url, width: 16, height: 16, alt: '' }) : icon('file', 16),
      h('span.tt', h('a.fname', { href: a.url, target: '_blank', rel: 'noopener noreferrer', title: 'Open in Google Drive' }, a.name), h('div', taskLine(a, close))),
      h('span.hint', driveCat(a)), h('span.hint', St.uname(a.added_by)), h('span.hint', ago(a.added_at)), h('a.ib', { href: a.url, target: '_blank', rel: 'noopener noreferrer', 'aria-label': 'Open in Google Drive', title: 'Open in Google Drive' }, icon('ext', 14))),
  },
  emails: {
    title: 'Linked emails', icon: 'mail', one: 'thread', many: 'threads', placeholder: 'Search subjects, people or tasks', empty: 'No emails have been linked to tasks yet.', cats: false, whoLabel: 'Linked by', whoAll: 'Anyone',
    sorts: [['reply', 'Latest reply', (a, b) => (b.last_message_at || b.added_at || '').localeCompare(a.last_message_at || a.added_at || '')], ['old', 'Oldest reply', (a, b) => (a.last_message_at || a.added_at || '').localeCompare(b.last_message_at || b.added_at || '')], ['msgs', 'Most messages', (a, b) => b.message_count - a.message_count], ['subj', 'Subject A to Z', (a, b) => (a.subject || '').localeCompare(b.subject || '')]],
    items: () => all('linked_threads').filter(a => +a.task_id), cat: () => '', who: a => a.attached_by, at: a => a.last_message_at || a.added_at,
    text: a => (a.subject || '') + ' ' + (a.participants || []).map(p => p.raw || p.email || p.name || '').join(' ') + ' ' + ((get('tasks', a.task_id) || {}).title || '') + ' ' + projectsOf(a.task_id).map(p => p.name).join(' '),
    row: (a, { close }) => h('div.drow.brow', { style: { cursor: 'default' } }, icon('mail', 16),
      h('span.tt', h('a.fname', { href: mailUrl(a.url) || '#', target: '_blank', rel: 'noopener noreferrer', title: a.attached_by === S.me.uid ? 'Open in Gmail' : 'Opens in the Gmail of the person who linked it' }, a.subject || '(no subject)'),
        h('div.hint', (a.participants || []).map(p => p.raw || p.email || p.name).filter(Boolean).slice(0, 3).join(', ')), h('div', taskLine(a, close))),
      h('span.hint', a.message_count + (a.message_count === 1 ? ' message' : ' messages')), h('span.hint', St.uname(a.attached_by)), h('span.hint', a.last_message_at ? ago(a.last_message_at) : '')),
  },
};
