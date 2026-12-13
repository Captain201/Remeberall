// Google Picker and Gmail thread search (docs/10). Only used when Google is enabled and connected.
import { h, openModal, toast, ago, icon, clear } from './core.js';
import { cmd, getJSON, S, get } from './store.js';

let pickerLoaded = null;
function loadPicker() {
  if (pickerLoaded) return pickerLoaded;
  return (pickerLoaded = new Promise((res, rej) => {
    const s = document.createElement('script'); s.src = 'https://apis.google.com/js/api.js'; s.onload = () => window.gapi.load('picker', { callback: res, onerror: rej }); s.onerror = rej; document.head.append(s);
  }));
}
// Links saved before v0.6.2 used /mail/u/<email>/, which Gmail refuses; rewrite them to the ?authuser=<email> form.
export const mailUrl = u => String(u || '').replace(/^https:\/\/mail\.google\.com\/mail\/u\/([^/]+)\/#all\//, (m, e) => 'https://mail.google.com/mail/?authuser=' + e + '#all/');
export const googleState = () => get('google', 'google') || {};
export const googleReady = () => { const g = googleState(); return g.enabled && g.connected && g.state === 'ok'; };
export async function drivePicker({ folders = false, multi = true }, cb) {
  const tok = await getJSON('/google/picker-token'); if (!tok) return toast("Couldn't open Google Drive. Reconnect Google in Settings.", { kind: 'error' });
  try { await loadPicker(); } catch { return toast("Couldn't load Google Picker", { kind: 'error' }); }
  const g = window.google.picker;
  // Several ways in, so nobody has to search: My Drive (folders first), Shared drives, Shared with me, Recent.
  // If this Picker build lacks a method used here, fall back to the plain single view rather than failing.
  const dv = (label, fn) => { let v = new g.DocsView(g.ViewId.DOCS).setIncludeFolders(true); if (folders) v = v.setSelectFolderEnabled(true); v = fn(v) || v; if (v.setLabel) v.setLabel(label); return v; };
  let b = new g.PickerBuilder();
  try {
    b = b.addView(dv('My Drive', v => v.setParent('root').setOwnedByMe(true))).addView(dv('Shared drives', v => v.setEnableDrives(true))).addView(dv('Shared with me', v => v.setOwnedByMe(false))).addView(new g.DocsView().setIncludeFolders(folders)).enableFeature(g.Feature.SUPPORT_DRIVES);
  } catch (e) { console.warn('picker views', e); b = new g.PickerBuilder().addView(new g.DocsView().setIncludeFolders(true).setSelectFolderEnabled(folders)); }
  b = b.setOAuthToken(tok.token).setOrigin(location.origin).setCallback(d => { if (d.action === g.Action.PICKED) cb(d.docs); });
  if (tok.api_key) b = b.setDeveloperKey(tok.api_key); if (tok.app_id) b = b.setAppId(tok.app_id); if (multi && !folders) b = b.enableFeature(g.Feature.MULTISELECT_ENABLED);
  b.build().setVisible(true);
}
// on = { task_id } or { note_id }: where the link goes.
export function attachFiles(on) {
  drivePicker({}, docs => docs.forEach(d => cmd('link.add_file', { ...on, drive_id: d.id, name: d.name, mime: d.mimeType || '', url: d.url || '', icon_url: d.iconUrl || '' })));
}
export function attachThread(on) {
  const q = h('input.in', { placeholder: 'Search Gmail (subject, person, words)' }), list = h('div');
  const run = async () => {
    clear(list).append(h('p.sub', 'Searching…')); const r = await getJSON('/api/gmail/threads?q=' + encodeURIComponent(q.value));
    clear(list); if (!r) return list.append(h('p.sub', "Couldn't search Gmail. Reconnect Google in Settings."));
    if (!r.length) return list.append(h('p.sub', 'No threads found.'));
    r.forEach(t => list.append(h('div.fileline', icon('mail', 16), h('div.grow', h('div', t.subject || '(no subject)'), h('div.hint', (t.participants || []).map(p => p.raw).slice(0, 2).join(', ') + ' · ' + ago(t.last_at))),
      h('button.btn.secondary.sm', { on: { click: async e => { e.target.disabled = true; const x = await cmd('link.attach_thread', { ...on, thread_id: t.id }); if (x.ok) { toast('Email linked'); L.close(); } } } }, 'Link'))));
  };
  q.addEventListener('keydown', e => { if (e.key === 'Enter') run(); });
  const L = openModal({ title: 'Link an email thread', wide: true, body: h('div', h('div.row', q, h('button.btn.primary', { on: { click: run } }, 'Search')), h('div', { style: { marginTop: '12px' } }, list)) });
  run();
}
