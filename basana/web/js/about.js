// "About Remeberall": build details any signed-in user can open from the version chip (and the Account menu).
import { h, openModal, toast, icon, md } from './core.js';
import * as St from './store.js';
import { S } from './store.js';

const dur = s => { s = Math.max(0, Math.floor(s)); const d = Math.floor(s / 86400), hh = Math.floor(s % 86400 / 3600), m = Math.floor(s % 3600 / 60); return (d ? d + 'd ' : '') + (d || hh ? hh + 'h ' : '') + m + 'm ' + (s % 60) + 's'; };
let TZ; const when = unix => unix ? new Date(unix * 1000).toLocaleString('en-AU', { dateStyle: 'medium', timeStyle: 'medium', timeZone: TZ }) : '—';

export async function aboutModal(startTab = 'details') {
  const body = h('div', h('p.sub', 'Loading…'));
  const L = openModal({ title: 'About Remeberall', body, wide: true, actions: [{ label: 'Close' }] });
  const v = await St.getJSON('/api/version');
  if (!v) { body.replaceChildren(h('p.sub', "Couldn't read the server's details. It may be offline.")); return; }
  const rows = () => {
    const up = v.uptime + (Date.now() / 1000 - v.fetched);
    const mine = St.BUILD;
    const stale = S.stale || (mine && v.build && mine !== v.build);
    return [
      ['Version', 'v' + v.version],
      ['Build', v.commit + (v.commit.endsWith('dirty') ? ' (local changes)' : '')],
      ['Built', v.built && v.built !== 'unknown' ? new Date(v.built).toLocaleString('en-AU', { dateStyle: 'medium', timeStyle: 'short' }) : 'unknown'],
      ['Server started', when(v.started)],
      ['Server uptime', dur(up)],
      ['Server time', new Date().toLocaleString('en-AU', { dateStyle: 'medium', timeStyle: 'medium', timeZone: v.tz }) + ' (' + v.tz + ')'],
      ['Go runtime', v.go + ' · ' + v.platform],
      ['Data schema', 'v' + v.schema + ' · revision ' + v.rev],
      ['Sign-in', v.sso ? 'Captain’s Tools' : v.auth_mode === 'accounts' ? 'Local accounts' : v.password_login ? 'Shared password' : 'Open mode (no sign-in)'],
      ['This browser', stale ? 'Out of date (reload to update)' : 'Up to date'],
      ['Connection', S.serverUp ? (S.streamUp ? 'Live' : 'Connecting…') : 'Server unreachable'],
    ];
  };
  v.fetched = Date.now() / 1000; TZ = v.tz;
  const table = h('table.t.about');
  const paint = () => { table.replaceChildren(...rows().map(([k, val]) => h('tr', h('th', { style: { textAlign: 'left', width: '40%', color: 'var(--muted)', fontWeight: 400 } }, k), h('td', val)))); };
  paint();
  const tick = setInterval(() => { if (!table.isConnected) return clearInterval(tick); paint(); }, 1000);
  const text = () => rows().map(([k, val]) => k + ': ' + val).join('\n');
  const details = h('div', table, h('div.row', { style: { marginTop: '12px', gap: '8px' } },
    h('button.btn.secondary.sm', { title: 'Copy these details to paste into a support message', on: { click: async () => { try { await navigator.clipboard.writeText(text()); toast('Copied'); } catch { toast("Couldn't copy", { kind: 'error' }); } } } }, icon('copy', 13), 'Copy details'),
    h('button.btn.secondary.sm', { title: 'Ask the server whether a newer version is running', on: { click: async () => { try { const r = await (await fetch('/api/ping', { cache: 'no-store' })).json(); St.checkBuild(r.build, r.started); toast(S.stale ? 'A new version is ready' : 'You are on the latest version'); paint(); } catch { toast("Couldn't reach the server", { kind: 'error' }); } } } }, 'Check for updates'),
    h('button.btn.secondary.sm', { title: 'Reload Remeberall now', on: { click: () => location.reload() } }, 'Reload')));
  const news = h('div.cl'); let newsLoaded = false;
  const tabBtn = (id, label) => h('button.cl-tab', { type: 'button', role: 'tab', dataset: { t: id }, on: { click: () => show(id) } }, label);
  const tabs = h('div.cl-tabs', { role: 'tablist' }, tabBtn('details', 'Details'), tabBtn('news', 'What’s new'));
  const pane = h('div');
  const show = id => {
    tabs.querySelectorAll('.cl-tab').forEach(b => { const on = b.dataset.t === id; b.classList.toggle('on', on); b.setAttribute('aria-selected', on); });
    pane.replaceChildren(id === 'news' ? news : details);
    if (id === 'news' && !newsLoaded) { newsLoaded = true; loadNews(news, v.version); }
  };
  body.replaceChildren(tabs, pane); show(startTab);
}

// ---- What's new: CHANGELOG.md (compiled into the server) as release cards ----
function parseChangelog(src) {
  const out = []; let cur = null, item = null;
  for (const raw of src.split('\n')) {
    const hm = raw.match(/^## (.+?)\s*$/);
    if (hm) { cur = { title: hm[1], ver: (hm[1].match(/^\d+\.\d+\.\d+/) || [''])[0], items: [] }; out.push(cur); item = null; continue; }
    if (!cur) continue;
    const bm = raw.match(/^(\s*)[-*] (.*)$/);
    if (bm) { item = { text: bm[2], subs: [] }; if (bm[1].length >= 2 && cur.items.length) cur.items[cur.items.length - 1].subs.push(bm[2]); else cur.items.push(item); }
    else if (raw.trim() && item) { item.text += ' ' + raw.trim(); }
    else if (raw.trim() && !item) { cur.intro = (cur.intro ? cur.intro + ' ' : '') + raw.trim(); }
  }
  return out;
}
// A small label from the first words of an entry, only when it is obvious.
const kindOf = t => /^(fixed|fix)\b/i.test(t) ? ['Fixed', 'fix'] : /^(added|new)\b/i.test(t) ? ['New', 'new'] : /^(removed|retired)\b/i.test(t) ? ['Removed', 'rm'] : /^(improved|faster|now|changed|moved|renamed)\b/i.test(t) ? ['Improved', 'imp'] : null;
async function loadNews(box, current) {
  box.replaceChildren(h('p.sub', 'Loading…'));
  const r = await St.getJSON('/api/changelog');
  if (!r) { box.replaceChildren(h('p.sub', "Couldn't load the change log.")); return; }
  const rels = parseChangelog(r.markdown).filter(x => x.items.length || x.intro);
  const total = rels.reduce((n, x) => n + x.items.length, 0);
  const open = new Set(rels.slice(0, 3).map(x => x.title)); let q = '', all = false;
  const list = h('div.cl-list');
  const entry = it => {
    const k = kindOf(it.text), m = it.text.match(/^\*\*(.+?)\*\*[:.]?\s*(.*)$/); // a bold lead-in becomes the headline
    return h('li.cl-it', k ? h('span.cl-k.' + k[1], k[0]) : h('span.cl-dot'), h('div.cl-tx',
      m ? [h('div.cl-h', { html: md(m[1]) }), m[2] ? h('div.cl-d', { html: md(m[2]) }) : null] : h('div', { html: md(it.text) }),
      it.subs.length ? h('ul.cl-sub', it.subs.map(x => h('li', { html: md(x) }))) : null));
  };
  const draw = () => {
    const needle = q.trim().toLowerCase();
    const shown = rels.map(x => ({ x, items: needle ? x.items.filter(i => (i.text + ' ' + i.subs.join(' ')).toLowerCase().includes(needle) || x.title.toLowerCase().includes(needle)) : x.items }))
      .filter(r => !needle || r.items.length);
    const cap = needle || all ? shown.length : 8;
    list.replaceChildren(...shown.slice(0, cap).map(({ x, items }) => {
      const isOpen = needle || open.has(x.title);
      return h('section.cl-rel', { class: x.ver === current ? 'cur' : '' },
        h('button.cl-hd', { type: 'button', 'aria-expanded': !!isOpen, on: { click: () => { open.has(x.title) ? open.delete(x.title) : open.add(x.title); draw(); } } },
          h('span.cl-v', x.ver ? 'v' + x.ver : x.title), x.ver === current ? h('span.cl-cur', 'You are here') : null,
          x.ver && x.ver !== x.title ? h('span.sub', x.title.slice(x.ver.length).trim()) : null,
          h('span.grow'), h('span.cl-n', items.length + (items.length === 1 ? ' change' : ' changes')), h('span.cl-chev', icon(isOpen ? 'down' : 'right', 14))),
        isOpen ? h('div.cl-bd', x.intro ? h('p.sub', x.intro) : null, h('ul.cl-ul', items.map(entry))) : null);
    }), shown.length > cap ? h('button.btn.secondary.sm', { style: { alignSelf: 'center' }, on: { click: () => { all = true; draw(); } } }, 'Show ' + (shown.length - cap) + ' older versions') : null,
      !shown.length ? h('p.sub', 'Nothing matches that.') : null);
  };
  const search = h('input.in', { type: 'search', placeholder: 'Search the change log…', 'aria-label': 'Search the change log', on: { input: e => { q = e.target.value; draw(); } } });
  box.replaceChildren(h('div.cl-top', h('div.sub', rels.length + ' releases · ' + total + ' changes'), search), list);
  draw();
}
