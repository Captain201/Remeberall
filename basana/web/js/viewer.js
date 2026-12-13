// Built-in file viewer for task attachments: images, PDFs, video, audio, text, code, JSON, CSV and Markdown open in
// the app. Anything else opens in a browser tab (the browser shows what it can and only downloads what it can't).
// Every viewer has Download and Open in browser buttons.
import { h, $, clear, icon, openModal, md, fmtSize } from './core.js';

const EXT = {
  image: 'png jpg jpeg gif webp bmp avif ico svg', pdf: 'pdf', video: 'mp4 m4v webm mov ogv', audio: 'mp3 wav ogg oga opus m4a aac flac',
  text: 'txt log md markdown csv tsv json xml yaml yml ini conf cfg toml env sql sh bat ps1 py js mjs ts go java c h cpp cs rb php css html htm rs lua vb kt swift diff patch ics srt gcode',
};
const extOf = n => String(n).toLowerCase().split('.').pop();
export function kindOf(a) {
  const e = extOf(a.filename), m = String(a.mime || '');
  for (const k in EXT) if (EXT[k].split(' ').includes(e)) return k;
  if (m.startsWith('image/')) return 'image'; if (m.startsWith('video/')) return 'video'; if (m.startsWith('audio/')) return 'audio'; if (m.startsWith('text/')) return 'text';
  return 'other';
}
export const viewUrl = a => `/files/${a.id}/${encodeURIComponent(a.filename)}?inline=1`;
export const downloadUrl = a => `/files/${a.id}/${encodeURIComponent(a.filename)}`;
export const canPreview = a => kindOf(a) !== 'other';

// Click handler for a file name: preview what we can, hand everything else to the browser.
export function openFile(a, list) {
  if (!canPreview(a)) { h('a', { href: viewUrl(a), target: '_blank', rel: 'noopener' }).click(); return; }
  viewer(a, (list || [a]).filter(x => !x.removed && canPreview(x)));
}

const TEXT_MAX = 1024 * 1024; // preview the first 1 MB of a text file; Download gets the rest

function csvRows(text, sep) {
  const rows = []; let row = [], cur = '', q = false;
  for (let i = 0; i < text.length && rows.length <= 500; i++) {
    const c = text[i];
    if (q) { if (c === '"') { if (text[i + 1] === '"') { cur += '"'; i++; } else q = false; } else cur += c; }
    else if (c === '"') q = true; else if (c === sep) { row.push(cur); cur = ''; }
    else if (c === '\n') { row.push(cur.replace(/\r$/, '')); rows.push(row); row = []; cur = ''; } else cur += c;
  }
  if (cur || row.length) { row.push(cur); rows.push(row); } return rows;
}

async function textBody(a, stage, token) {
  stage.append(h('p.hint.vmsg', 'Loading…'));
  let r; try { r = await fetch(viewUrl(a), { headers: { Range: 'bytes=0-' + (TEXT_MAX - 1) }, credentials: 'same-origin' }); } catch { r = null; }
  if (token.dead) return; clear(stage);
  if (!r || !(r.ok || r.status === 206)) { stage.append(h('p.vmsg', 'Couldn’t load this file. Use Download or Open in browser.')); return; }
  let text = await r.text(); if (token.dead) return; const cut = +a.size > TEXT_MAX; if (text.includes('\u0000')) { stage.append(h('p.vmsg', 'This looks like a binary file, so there is no preview. Use Download.')); return; }
  const e = extOf(a.filename); let node;
  if (e === 'json' && !cut) { try { text = JSON.stringify(JSON.parse(text), null, 2); } catch { } }
  if ((e === 'csv' || e === 'tsv') && !cut) {
    const rows = csvRows(text, e === 'tsv' ? '\t' : ','); node = h('div.vscroll', h('table.t.vcsv', rows.slice(0, 500).map((r, i) => h('tr', r.map(c => h(i ? 'td' : 'th', c))))));
    if (rows.length > 500) stage.append(h('p.hint.vmsg', 'Showing the first 500 rows. Download for the rest.'));
  } else if ((e === 'md' || e === 'markdown') && !cut) node = h('div.vscroll.vmd', { html: md(text) });
  else node = h('pre.vtext', text);
  stage.append(node);
  if (cut) stage.append(h('p.hint.vmsg', 'Showing the first 1 MB. Download for the whole file.'));
}

function viewer(a0, list) {
  let i = Math.max(0, list.findIndex(x => x.id === a0.id)); let token = { dead: false };
  const stage = h('div.vstage'), count = h('span.hint'), meta = h('span.hint');
  const prev = h('button.ib', { 'aria-label': 'Previous file', on: { click: () => go(-1) } }, icon('left', 16)), next = h('button.ib', { 'aria-label': 'Next file', on: { click: () => go(1) } }, icon('right', 16));
  const dl = h('a.btn.secondary.sm', { download: '' }, icon('dl', 14), 'Download'), op = h('a.btn.secondary.sm', { target: '_blank', rel: 'noopener' }, icon('ext', 14), 'Open in browser');
  const bar = h('div.vbar', list.length > 1 ? [prev, count, next] : null, meta, h('span.grow'), op, dl);
  const body = h('div.viewer', bar, stage);
  function show() {
    token.dead = true; token = { dead: false }; const a = list[i], k = kindOf(a), url = viewUrl(a); clear(stage);
    meta.textContent = fmtSize(a.size); count.textContent = (i + 1) + ' of ' + list.length; dl.href = downloadUrl(a); dl.download = a.filename; op.href = url;
    const hd = body.closest('.modal') && $('.mh2 h2', body.closest('.modal')); if (hd) hd.textContent = a.filename;
    if (k === 'image') { const im = h('img.vimg', { src: url, alt: a.filename, on: { click: () => im.classList.toggle('full') } }); im.title = 'Click to toggle fit and full size'; stage.append(h('div.vscroll.vcenter', im)); }
    else if (k === 'pdf') stage.append(h('iframe.vframe', { src: url, title: a.filename }));
    else if (k === 'video') stage.append(h('div.vcenter', h('video.vmedia', { src: url, controls: true, preload: 'metadata' })));
    else if (k === 'audio') stage.append(h('div.vcenter', h('audio', { src: url, controls: true, preload: 'metadata' })));
    else textBody(a, stage, token);
  }
  function go(d) { if (list.length < 2) return; i = (i + d + list.length) % list.length; show(); }
  openModal({ title: list[i].filename, body, wide: true, onClose: () => { token.dead = true; clear(stage); } });
  requestAnimationFrame(() => { show(); const dlg = body.closest('.modal'); if (dlg) dlg.addEventListener('keydown', e => { if (e.target.closest('input,textarea,video,audio')) return; if (e.key === 'ArrowLeft') { e.preventDefault(); go(-1); } else if (e.key === 'ArrowRight') { e.preventDefault(); go(1); } }); });
}
