// Project Notes tab (docs/08 section 9b): titled notes kept with a Project, for variations, reminders and what the
// builder or client asked for. Everyone who can see the Project reads them; members (Owner, Collaborators, Admins on
// Team Projects) add, edit, pin, attach files, link Drive files and email threads, and delete.
import { h, icon, avatar, openModal, confirmBox, toast, fmtDate, ago, fmtSize, md, colourOf, field } from '../core.js';
import * as St from '../store.js';
import { all, cmd, get } from '../store.js';
import { attachFiles, attachThread, mailUrl } from '../google.js';
import { openFile, canPreview, viewUrl, downloadUrl } from '../viewer.js';

// Same list as the server's noteCategories (cmd_notes.go); the colour is only a visual cue.
const CATS = [['General', 'grey'], ['Variation', 'amber'], ['Client request', 'blue'], ['Builder request', 'violet'], ['Reminder', 'teal'], ['Decision', 'green']];
const ui = new Map(); // per project, in memory: { cat, q }
const stateOf = pid => { if (!ui.has(pid)) ui.set(pid, { cat: '', q: '' }); return ui.get(pid); };

export function render(p, member) {
  const st = stateOf(p.id), wrap = h('div.pad-v');
  const list = h('div', { style: { display: 'grid', gap: '12px', marginTop: '14px', maxWidth: '860px' } }), chips = h('div.row.wrap', { style: { gap: '6px' } });
  const paint = () => {
    const mine = all('project_notes').filter(n => +n.project_id === +p.id);
    chips.replaceChildren(...[['', 'All'], ...CATS.map(c => [c[0], c[0]])].map(([k, l]) => h('button.chip', { class: st.cat === k ? 'on' : '', on: { click: () => { st.cat = k; paint(); } } }, l + (k ? ' ' + mine.filter(n => n.category === k).length : ' ' + mine.length))));
    const q = st.q.trim().toLowerCase();
    const shown = mine.filter(n => (!st.cat || n.category === st.cat) && (!q || (n.title + ' ' + n.body).toLowerCase().includes(q)))
      .sort((a, b) => (b.pinned ? 1 : 0) - (a.pinned ? 1 : 0) || (b.created_at < a.created_at ? -1 : b.created_at > a.created_at ? 1 : b.id - a.id));
    list.replaceChildren(...(shown.length ? shown.map(n => card(n, member)) : [h('div.empty', mine.length ? 'No notes match.' : member ? 'No notes yet. Add one to record a variation, a reminder or something the builder or client asked for.' : 'No notes yet.')]));
  };
  const search = h('input.in', { placeholder: 'Search notes', 'aria-label': 'Search notes', value: st.q, style: { maxWidth: '240px' }, on: { input: e => { st.q = e.target.value; paint(); } } });
  wrap.append(h('div.row', { style: { gap: '10px', flexWrap: 'wrap' } }, h('h3', { style: { margin: 0 } }, 'Notes'), h('span.grow'), search, member ? h('button.btn.primary.sm', { on: { click: () => editNote(p) } }, icon('plus', 13), 'New note') : null), h('div', { style: { marginTop: '10px' } }, chips), list);
  paint();
  return wrap;
}

function card(n, member) {
  const cat = CATS.find(c => c[0] === n.category) || CATS[0], files = all('attachments').filter(a => +a.note_id === +n.id && !a.removed).sort((a, b) => a.id - b.id);
  const links = all('linked_files').filter(x => +x.note_id === +n.id), threads = all('linked_threads').filter(x => +x.note_id === +n.id), g = get('google', 'google') || {};
  const edited = n.updated_at !== n.created_at;
  const up = h('input', { type: 'file', multiple: true, class: 'sr', on: { change: e => { uploadFiles(n.id, [...e.target.files]); e.target.value = ''; } } });
  return h('div.card', { dataset: { note: n.id }, style: { padding: '14px 16px' } },
    h('div.row', { style: { gap: '8px', alignItems: 'center' } }, n.pinned ? h('span', { title: 'Pinned', style: { color: 'var(--amber, #e0a84a)', display: 'inline-flex' } }, icon('flag', 14)) : null, h('h4', { style: { margin: 0, fontSize: '16px' } }, n.title),
      h('span.chip', { style: { cursor: 'default', borderColor: colourOf(cat[1]), color: colourOf(cat[1]) } }, n.category), h('span.grow'),
      member ? [h('button.ib', { 'aria-label': n.pinned ? 'Unpin note' : 'Pin note', title: n.pinned ? 'Unpin' : 'Pin to top', on: { click: () => cmd('note.update', { id: n.id, patch: { pinned: !n.pinned } }) } }, icon('flag', 15)),
        h('button.ib', { 'aria-label': 'Edit note', title: 'Edit', on: { click: () => editNote(St.project(n.project_id), n) } }, icon('edit', 15)),
        h('button.ib', { 'aria-label': 'Delete note', title: 'Delete', on: { click: async () => { if (await confirmBox({ title: 'Delete this note?', body: n.title, confirmLabel: 'Delete', danger: true })) cmd('note.delete', { id: n.id }); } } }, icon('trash', 15))] : null),
    h('div.hint', { style: { margin: '2px 0 8px' } }, `${St.uname(n.author_id)} · ${fmtDate(n.created_at.slice(0, 10), false)}` + (edited ? ` · edited by ${St.uname(n.updated_by)} ${ago(n.updated_at)}` : '')),
    n.body ? h('div', { html: md(n.body, id => St.uname(id)), style: { lineHeight: 1.5, overflowWrap: 'anywhere' } }) : null,
    files.length || links.length || threads.length || member ? h('div', { style: { marginTop: '10px' } }, files.map(a => h('div.fileline', icon('file', 16), h('div.grow', h('a.fname', { href: viewUrl(a), target: canPreview(a) ? null : '_blank', rel: 'noopener', title: canPreview(a) ? 'Preview this file' : 'Open in your browser', on: { click: e => { if (e.ctrlKey || e.metaKey || e.shiftKey || e.button) return; if (canPreview(a)) { e.preventDefault(); openFile(a, files); } } } }, a.filename), h('div.hint', fmtSize(a.size) + ' · ' + St.uname(a.user_id) + ' · ' + ago(a.at))),
      h('a.ib', { href: downloadUrl(a), download: a.filename, 'aria-label': 'Download ' + a.filename, title: 'Download' }, icon('dl', 14)),
      member ? h('button.ib', { 'aria-label': 'Remove file', on: { click: async () => { if (await confirmBox({ title: 'Remove this file?', body: a.filename, confirmLabel: 'Remove', danger: true })) cmd('attachment.delete', { id: a.id }); } } }, icon('trash', 14)) : null)),
      links.map(x => h('div.fileline', x.icon_url ? h('img', { src: x.icon_url, width: 16, height: 16, alt: '' }) : icon('file', 16), h('div.grow', h('a', { href: x.url, target: '_blank', rel: 'noopener noreferrer' }, x.name), h('div.hint', 'Google Drive')),
        member ? h('button.ib', { 'aria-label': 'Unlink', on: { click: () => cmd('link.remove_file', { id: x.id }) } }, icon('x', 14)) : null)),
      threads.map(x => h('div.fileline', icon('mail', 16), h('div.grow', h('a', { href: mailUrl(x.url) || '#', target: '_blank', rel: 'noopener noreferrer' }, x.subject || 'Email thread'), h('div.hint', (x.state !== 'ok' ? (x.state_detail || 'Not syncing') + ' · ' : '') + `${x.message_count || 0} messages` + (x.last_message_at ? ' · last ' + ago(x.last_message_at) : ''))),
        member ? h('button.ib', { 'aria-label': 'Unlink email', on: { click: () => cmd('link.detach_thread', { id: x.id }) } }, icon('x', 14)) : null)),
      member ? h('div.row.wrap', { style: { marginTop: '6px', gap: '6px' } }, up, chip('Upload file', 'clip', () => up.click()),
        g.enabled && g.connected ? [chip('Link Drive file', 'folder', () => attachFiles({ note_id: n.id })), chip('Link email', 'mail', () => attachThread({ note_id: n.id }))]
          : g.enabled ? h('a.hint', { href: '/settings', on: { click: e => { e.preventDefault(); window.basanaGo('/settings'); } } }, 'Connect Google to link Drive files and email') : null) : null) : null);
}

const chip = (label, ic, onClick) => h('button.chip.add', { on: { click: onClick } }, icon(ic, 12), label);

// Create (n undefined) or edit a note in a dialog.
function editNote(p, n) {
  const title = h('input.in', { value: n ? n.title : '', maxlength: 150, 'aria-label': 'Title', placeholder: 'e.g. Variation: extra GPO in the plant room' });
  const cat = h('select.in', { 'aria-label': 'Category' }, CATS.map(c => h('option', { value: c[0], selected: n ? n.category === c[0] : c[0] === 'General' }, c[0])));
  const body = h('textarea.in', { rows: 10, value: n ? n.body : '', 'aria-label': 'Note', placeholder: 'What was said, asked or changed? **bold**, _italic_, - lists and links work.' });
  const pin = h('input', { type: 'checkbox', checked: !!(n && n.pinned) });
  openModal({ title: n ? 'Edit note' : 'New note', wide: true, body: h('div', { style: { display: 'grid', gap: '12px' } }, field('Title', title), field('Category', cat), field('Note', body), h('label.row', { style: { gap: '8px' } }, pin, 'Pin to the top')),
    actions: [{ label: 'Cancel' }, { label: 'Save', kind: 'primary', onClick: async () => {
      const t = title.value.trim(); if (!t) { toast('Give the note a title', { kind: 'error' }); title.focus(); return false; }
      const r = n ? await cmd('note.update', { id: n.id, patch: { title: t, body: body.value, category: cat.value, pinned: pin.checked } }) : await cmd('note.create', { project_id: p.id, title: t, body: body.value, category: cat.value, pinned: pin.checked });
      if (!r.ok) return false;
    } }] });
}

async function uploadFiles(nid, files) {
  const mb = St.settings().max_upload_mb || 25, max = mb * 1048576;
  for (const f of files) {
    if (f.size > max) { toast(`${f.name} is over the ${mb} MB limit`, { kind: 'error' }); continue; }
    const fd = new FormData(); fd.append('file', f); const k = toast('Uploading ' + f.name + '…', { ms: 60000 });
    try { const r = await fetch('/api/upload?note=' + nid, { method: 'POST', headers: { 'X-Requested-With': 'basana' }, body: fd }); const j = await r.json().catch(() => ({})); k(); if (!r.ok || j.ok === false) toast(j.error || 'Upload failed', { kind: 'error' }); else toast('Uploaded ' + f.name); } catch { k(); toast('Upload failed', { kind: 'error' }); }
  }
}
