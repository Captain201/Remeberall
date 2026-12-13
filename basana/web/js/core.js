// Shared helpers and components: DOM builder, icons, dates, layers (modal, popover, menu, toast), date picker.
// Native append/prepend turn null and false into the text "null"/"false". Conditional UI (`ok && node`, `ok ? node : null`)
// is used everywhere, so make them skip empty values like h() does.
for (const m of ['append', 'prepend', 'replaceChildren']) {
  const orig = Element.prototype[m];
  Element.prototype[m] = function (...a) { return orig.apply(this, a.flat(Infinity).filter(x => x != null && x !== false)); };
}
export function h(tag, props, ...kids) {
  let id, cls = [];
  const m = tag.match(/^([a-z0-9]+)((?:[.#][\w-]+)*)$/i);
  const el = (/^(svg|path|circle|rect|g|line|polyline)$/.test(m ? m[1] : '')) ? document.createElementNS('http://www.w3.org/2000/svg', m[1]) : document.createElement(m ? m[1] : tag);
  if (m && m[2]) for (const part of m[2].match(/[.#][\w-]+/g)) part[0] === '#' ? (el.id = part.slice(1)) : cls.push(part.slice(1));
  if (cls.length) el.setAttribute('class', cls.join(' '));
  if (props && (typeof props !== 'object' || props.nodeType || Array.isArray(props))) { kids.unshift(props); props = null; }
  for (const k in props || {}) {
    const v = props[k];
    if (v == null || v === false) continue;
    if (k === 'class') el.setAttribute('class', ((el.getAttribute('class') || '') + ' ' + v).trim());
    else if (k === 'style' && typeof v === 'object') Object.assign(el.style, v);
    else if (k === 'on') for (const ev in v) el.addEventListener(ev, v[ev]);
    else if (k === 'dataset') Object.assign(el.dataset, v);
    else if (k === 'value' || k === 'checked' || k === 'disabled' || k === 'indeterminate') el[k] = v;
    else if (k === 'html') el.innerHTML = v;
    else el.setAttribute(k, v === true ? '' : v);
  }
  add(el, kids);
  return el;
}
function add(el, kids) {
  for (const k of kids) {
    if (k == null || k === false) continue;
    if (Array.isArray(k)) add(el, k);
    else el.append(k.nodeType ? k : document.createTextNode(String(k)));
  }
}
export const $ = (s, r = document) => r.querySelector(s);
export const $$ = (s, r = document) => [...r.querySelectorAll(s)];
export function clear(el) { while (el.firstChild) el.removeChild(el.firstChild); return el; }
export function debounce(fn, ms = 250) { let t; const d = (...a) => { clearTimeout(t); t = setTimeout(() => fn(...a), ms); }; d.flush = (...a) => { clearTimeout(t); fn(...a); }; d.cancel = () => clearTimeout(t); return d; }
export const esc = s => String(s ?? '').replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));

// ---------- icons ----------
const P = {
  home: 'M3 11l9-8 9 8v9a1 1 0 0 1-1 1h-5v-6H9v6H4a1 1 0 0 1-1-1z', check: 'M5 13l4 4L19 7', tasks: 'M9 6h11M9 12h11M9 18h11M4 6l1 1 2-2M4 12l1 1 2-2M4 18l1 1 2-2',
  folder: 'M3 6a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z', star: 'M12 3l2.7 5.6 6.1.9-4.4 4.3 1 6.1L12 17l-5.4 2.9 1-6.1L3.2 9.5l6.1-.9z',
  calendar: 'M4 6h16v14H4zM4 10h16M8 3v4M16 3v4', bell: 'M6 16V11a6 6 0 0 1 12 0v5l2 2H4zM10 21h4', search: 'M11 4a7 7 0 1 0 0 14 7 7 0 0 0 0-14zM20 20l-4-4',
  plus: 'M12 5v14M5 12h14', x: 'M6 6l12 12M18 6L6 18', down: 'M6 9l6 6 6-6', right: 'M9 6l6 6-6 6', left: 'M15 6l-6 6 6 6', up: 'M6 15l6-6 6 6',
  user: 'M12 12a4 4 0 1 0 0-8 4 4 0 0 0 0 8zM4 21a8 8 0 0 1 16 0', users: 'M9 11a3.5 3.5 0 1 0 0-7 3.5 3.5 0 0 0 0 7zM2 20a7 7 0 0 1 14 0M16 4a3.5 3.5 0 0 1 0 7M18 14a7 7 0 0 1 4 6',
  settings: 'M12 15a3 3 0 1 0 0-6 3 3 0 0 0 0 6zM19 12l2-1-2-4-2 .8-1.6-1L15 4H9l-.4 2.8-1.6 1L5 7l-2 4 2 1v2l-2 1 2 4 2-.8 1.6 1L9 20h6l.4-2.8 1.6-1 2 .8 2-4-2-1z',
  trash: 'M4 7h16M10 11v6M14 11v6M6 7l1 13h10l1-13M9 7V4h6v3', link: 'M10 14a4 4 0 0 0 5.7 0l3-3a4 4 0 0 0-5.7-5.7l-1 1M14 10a4 4 0 0 0-5.7 0l-3 3a4 4 0 0 0 5.7 5.7l1-1',
  mail: 'M3 6h18v12H3zM3 7l9 7 9-7', clip: 'M20 11l-8 8a5 5 0 0 1-7-7l9-9a3.5 3.5 0 0 1 5 5l-9 9a2 2 0 0 1-3-3l8-8', bolt: 'M13 3L5 14h6l-1 7 8-11h-6z',
  board: 'M4 4h5v16H4zM10 4h5v10h-5zM16 4h4v13h-4z', list: 'M4 6h16M4 12h16M4 18h16', gantt: 'M4 6h8M8 12h10M6 18h9', more: 'M5 12h.01M12 12h.01M19 12h.01',
  menu: 'M4 6h16M4 12h16M4 18h16', drag: 'M9 6h.01M9 12h.01M9 18h.01M15 6h.01M15 12h.01M15 18h.01', flag: 'M5 21V4h11l-1 4 1 4H5', clock: 'M12 7v5l3 2M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18z',
  undo: 'M9 14l-5-5 5-5M4 9h10a6 6 0 0 1 0 12h-3', copy: 'M8 8h12v12H8zM4 16V4h12', lock: 'M6 11h12v10H6zM8 11V7a4 4 0 0 1 8 0v4', globe: 'M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18zM3 12h18M12 3c3 3 3 15 0 18M12 3c-3 3-3 15 0 18',
  edit: 'M4 20h4L19 9l-4-4L4 16zM14 6l4 4', repeat: 'M17 2l3 3-3 3M20 5H8a4 4 0 0 0-4 4v1M7 22l-3-3 3-3M4 19h12a4 4 0 0 0 4-4v-1', diamond: 'M12 3l8 9-8 9-8-9z', grip: 'M9 5h.01M9 12h.01M9 19h.01M15 5h.01M15 12h.01M15 19h.01',
  alert: 'M12 3l10 18H2zM12 10v5M12 18h.01', info: 'M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18zM12 11v6M12 8h.01', dl: 'M12 4v11M7 11l5 5 5-5M5 20h14', ext: 'M14 4h6v6M20 4l-9 9M18 14v6H4V6h6',
  sidebar: 'M4 4h16v16H4zM9 4v16', shield: 'M12 3l8 3v6c0 5-3.5 8-8 9-4.5-1-8-4-8-9V6z', cal: 'M4 6h16v14H4zM4 10h16M8 3v4M16 3v4', folderplus: 'M3 6a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2zM12 10v6M9 13h6',
  play: 'M7 4l13 8-13 8z', archive: 'M3 5h18v4H3zM5 9v11h14V9M10 13h4', file: 'M6 3h8l5 5v13H6zM14 3v5h5', filter: 'M3 5h18l-7 8v6l-4 2v-8z',
};
export function icon(name, size = 16) {
  return h('svg.ico', { viewBox: '0 0 24 24', width: size, height: size, fill: 'none', stroke: 'currentColor', 'stroke-width': 2, 'stroke-linecap': 'round', 'stroke-linejoin': 'round', 'aria-hidden': 'true' },
    h('path', { d: P[name] || P.info }));
}

// ---------- dates (Brisbane, Monday weeks) ----------
const TZ = 'Australia/Brisbane';
const pad = n => String(n).padStart(2, '0');
export function today() {
  const p = new Intl.DateTimeFormat('en-CA', { timeZone: TZ, year: 'numeric', month: '2-digit', day: '2-digit' }).format(new Date());
  return p;
}
export const parseD = s => { const [y, m, d] = s.split('-').map(Number); return new Date(Date.UTC(y, m - 1, d)); };
export const fmtISO = d => `${d.getUTCFullYear()}-${pad(d.getUTCMonth() + 1)}-${pad(d.getUTCDate())}`;
export const addDays = (s, n) => { const d = parseD(s); d.setUTCDate(d.getUTCDate() + n); return fmtISO(d); };
export const diffDays = (a, b) => Math.round((parseD(a) - parseD(b)) / 864e5);
export const dow = s => (parseD(s).getUTCDay() + 6) % 7; // Mon=0
export const startOfWeek = s => addDays(s, -dow(s));
const DN = ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'], MN = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];
export const MONTHS = ['January', 'February', 'March', 'April', 'May', 'June', 'July', 'August', 'September', 'October', 'November', 'December'];
export const DAYS = DN;
export function fmtDate(s, rel = true) {
  if (!s) return '';
  const t = today(), d = diffDays(s, t);
  if (rel) { if (d === 0) return 'Today'; if (d === 1) return 'Tomorrow'; if (d === -1) return 'Yesterday'; }
  const dt = parseD(s); const y = dt.getUTCFullYear() !== parseD(t).getUTCFullYear() ? ' ' + dt.getUTCFullYear() : '';
  return `${DN[dow(s)]} ${dt.getUTCDate()} ${MN[dt.getUTCMonth()]}${y}`;
}
export function ago(iso) {
  if (!iso) return '';
  const s = (Date.now() - new Date(iso).getTime()) / 1000;
  if (s < 45) return 'just now'; if (s < 3600) return Math.round(s / 60) + ' min ago'; if (s < 86400) return Math.round(s / 3600) + ' h ago';
  if (s < 604800) return Math.round(s / 86400) + ' d ago';
  return new Date(iso).toLocaleDateString('en-AU', { timeZone: TZ, day: 'numeric', month: 'short', year: 'numeric' });
}
export function fmtTime(iso) { return iso ? new Date(iso).toLocaleString('en-AU', { timeZone: TZ, weekday: 'short', day: 'numeric', month: 'short', hour: 'numeric', minute: '2-digit' }) : ''; }
export function fmtSize(n) { n = +n || 0; return n < 1024 ? n + ' B' : n < 1048576 ? (n / 1024).toFixed(1) + ' KB' : (n / 1048576).toFixed(1) + ' MB'; }
export function dueClass(due, done) { if (!due || done) return ''; const d = diffDays(due, today()); return d < 0 ? 'overdue' : d <= 2 ? 'soon' : ''; }

// ---------- people ----------
const HUES = ['#6fbf73', '#6aa7e0', '#e0a84a', '#a78be0', '#e0605a', '#5fc4c4', '#d98bb0', '#9bb35a'];
export function initials(name) { const p = String(name || '?').trim().split(/\s+/); return (p[0][0] + (p.length > 1 ? p[p.length - 1][0] : '')).toUpperCase(); }
export function avatar(user, size = 24) {
  const name = user ? user.name : 'Unassigned';
  let hsh = 0; for (const c of String((user && user.id) || '')) hsh = (hsh * 31 + c.charCodeAt(0)) >>> 0;
  return h('span.avatar', { title: name, style: { width: size + 'px', height: size + 'px', fontSize: Math.round(size * .42) + 'px', background: user ? HUES[hsh % HUES.length] : 'transparent' }, class: user ? '' : 'noone' }, user ? initials(name) : icon('user', Math.round(size * .6)));
}

// ---------- layers: Esc closes the top one; focus returns to the opener ----------
const stack = [];
export function pushLayer(l) { l.opener = document.activeElement; stack.push(l); return l; }
export function popLayer(l) { const i = stack.indexOf(l); if (i >= 0) stack.splice(i, 1); if (l.opener && l.opener.focus && document.contains(l.opener)) try { l.opener.focus({ preventScroll: true }); } catch { } }
export function closeTop() { const l = stack[stack.length - 1]; if (l) { l.close(); return true; } return false; }
export const layerCount = () => stack.length;
document.addEventListener('keydown', e => { if (e.key === 'Escape' && stack.length) { e.preventDefault(); e.stopPropagation(); closeTop(); } }, true);

// ---------- popover / menu / select ----------
export function popover(anchor, content, opts = {}) {
  const pop = h('div.popover', { role: opts.role || 'dialog', style: { minWidth: opts.minWidth || '', width: opts.width || '' } }, content);
  document.body.append(pop);
  const place = () => {
    pop.style.left = '0px'; pop.style.top = '0px'; // measure at full available width, then move
    const r = anchor.getBoundingClientRect(), pr = pop.getBoundingClientRect(), vw = innerWidth, vh = innerHeight;
    let x = opts.align === 'right' ? r.right - pr.width : r.left; x = Math.max(8, Math.min(x, vw - pr.width - 8));
    let y = r.bottom + 6; if (y + pr.height > vh - 8) y = Math.max(8, r.top - pr.height - 6);
    pop.style.left = x + 'px'; pop.style.top = y + 'px';
  };
  const layer = pushLayer({ close() { pop.classList.add('out'); setTimeout(() => pop.remove(), 120); document.removeEventListener('pointerdown', away, true); popLayer(layer); opts.onClose && opts.onClose(); } });
  const away = e => { if (!pop.contains(e.target) && !anchor.contains(e.target)) layer.close(); };
  setTimeout(() => document.addEventListener('pointerdown', away, true), 0);
  place(); requestAnimationFrame(() => { place(); pop.classList.add('in'); });
  return { el: pop, close: () => layer.close(), place };
}
export function menu(anchor, items, opts = {}) {
  const list = h('div.menu', { role: 'menu' });
  let p;
  items.filter(Boolean).forEach(it => {
    if (it.sep) return list.append(h('div.sep'));
    if (it.heading) return list.append(h('div.mh', it.heading));
    list.append(h('button.mi', { role: 'menuitem', class: it.danger ? 'danger' : '', disabled: it.disabled, on: { click: () => { p.close(); it.onClick && it.onClick(); } } },
      it.icon ? icon(it.icon, 15) : h('span.ico-sp'), h('span.ml', it.label), it.hint ? h('span.hint', it.hint) : null, it.check ? icon('check', 14) : null));
  });
  p = popover(anchor, list, { ...opts, role: 'menu', minWidth: opts.minWidth || '180px' });
  list.addEventListener('keydown', e => {
    const bs = $$('button:not([disabled])', list), i = bs.indexOf(document.activeElement);
    if (e.key === 'ArrowDown') { e.preventDefault(); (bs[i + 1] || bs[0]).focus(); } else if (e.key === 'ArrowUp') { e.preventDefault(); (bs[i - 1] || bs[bs.length - 1]).focus(); }
  });
  setTimeout(() => { const b = $('button:not([disabled])', list); b && b.focus(); }, 30);
  return p;
}
// Searchable single/multi picker. options: [{value,label,sub,colour,node}]
export function selectPop(anchor, options, current, onPick, opts = {}) {
  const input = h('input.in', { placeholder: opts.placeholder || 'Search', 'aria-label': 'Search' });
  const list = h('div.menu.scroll');
  let active = 0, shown = [];
  const sel = new Set([].concat(current ?? []).map(String));
  const render = () => {
    const q = input.value.trim().toLowerCase();
    shown = options.filter(o => !q || String(o.label).toLowerCase().includes(q) || String(o.sub || '').toLowerCase().includes(q));
    if (active >= shown.length) active = Math.max(0, shown.length - 1);
    clear(list);
    shown.forEach((o, i) => list.append(h('button.mi', { class: i === active ? 'act' : '', on: { click: () => pick(o), mousemove: () => { active = i; hi(); } } },
      o.node || (o.colour ? h('span.dot', { style: { background: o.colour } }) : h('span.ico-sp')), h('span.ml', o.label), o.sub ? h('span.hint', o.sub) : null, sel.has(String(o.value)) ? icon('check', 14) : null)));
    if (!shown.length) list.append(h('div.mh', 'Nothing found'));
  };
  const hi = () => $$('.mi', list).forEach((b, i) => b.classList.toggle('act', i === active));
  const pick = o => { onPick(o.value, o); if (!opts.multi) p.close(); else { sel.has(String(o.value)) ? sel.delete(String(o.value)) : sel.add(String(o.value)); render(); } };
  const wrap = h('div', opts.search === false ? null : h('div.pad', input), list);
  const p = popover(anchor, wrap, { minWidth: opts.minWidth || '240px', width: opts.width || '300px' });
  input.addEventListener('input', () => { active = 0; render(); });
  input.addEventListener('keydown', e => {
    if (e.key === 'ArrowDown') { e.preventDefault(); active = Math.min(shown.length - 1, active + 1); hi(); } else if (e.key === 'ArrowUp') { e.preventDefault(); active = Math.max(0, active - 1); hi(); }
    else if (e.key === 'Enter') { e.preventDefault(); shown[active] && pick(shown[active]); }
  });
  render(); setTimeout(() => input.focus(), 30);
  return p;
}

// ---------- date picker ----------
export function datePop(anchor, value, onPick, opts = {}) {
  let view = value || today(); view = view.slice(0, 7) + '-01';
  const box = h('div.dp');
  const free = dateField({ value: null, clearable: false, onChange: v => { if (v) { p.close(); onPick(v); } } });
  const draw = () => {
    clear(box); box.append(h('div.dp-free', free));
    const first = view, d0 = startOfWeek(first), t = today();
    const dt = parseD(first);
    box.append(h('div.dp-h', h('button.ib', { 'aria-label': 'Previous month', on: { click: () => { const x = parseD(first); x.setUTCMonth(x.getUTCMonth() - 1); view = fmtISO(x); draw(); } } }, icon('left')),
      h('span', MONTHS[dt.getUTCMonth()] + ' ' + dt.getUTCFullYear()),
      h('button.ib', { 'aria-label': 'Next month', on: { click: () => { const x = parseD(first); x.setUTCMonth(x.getUTCMonth() + 1); view = fmtISO(x); draw(); } } }, icon('right'))));
    const g = h('div.dp-g'); DN.forEach(n => g.append(h('span.dn', n[0])));
    for (let i = 0; i < 42; i++) {
      const d = addDays(d0, i);
      g.append(h('button.dd', { class: [d.slice(0, 7) !== first.slice(0, 7) ? 'out' : '', d === t ? 'today' : '', d === value ? 'sel' : ''].join(' '), 'aria-label': fmtDate(d, false), on: { click: () => { p.close(); onPick(d); } } }, String(+d.slice(8))));
    }
    box.append(g, h('div.dp-f', h('button.btn.ghost.sm', { on: { click: () => { p.close(); onPick(t); } } }, 'Today'),
      opts.clearable !== false ? h('button.btn.ghost.sm', { on: { click: () => { p.close(); onPick(null); } } }, 'Clear') : null));
  };
  const p = popover(anchor, box); draw(); p.place(); return p;
}

// ---------- free-hand date entry: forgiving parser, suggestions, calendar button ----------
const WDN = ['monday', 'tuesday', 'wednesday', 'thursday', 'friday', 'saturday', 'sunday'];
const MNN = ['january', 'february', 'march', 'april', 'may', 'june', 'july', 'august', 'september', 'october', 'november', 'december'];
function lev(a, b) { const m = a.length, n = b.length, d = Array.from({ length: m + 1 }, (_, i) => [i, ...Array(n).fill(0)]); for (let j = 1; j <= n; j++) d[0][j] = j; for (let i = 1; i <= m; i++) for (let j = 1; j <= n; j++) d[i][j] = Math.min(d[i - 1][j] + 1, d[i][j - 1] + 1, d[i - 1][j - 1] + (a[i - 1] === b[j - 1] ? 0 : 1)); return d[m][n]; }
// Which of `names` does `w` mean? Prefixes ("tue", "dec") match; otherwise allow a small spelling slip. Returns [index, exact].
function nameIdx(w, names) {
  w = w.toLowerCase(); if (w.length < 2) return [-1, false];
  let i = names.findIndex(n => n === w || (w.length >= 3 && n.startsWith(w)) || (w.length === 2 && n.startsWith(w) && names === WDN)); if (i >= 0) return [i, true];
  let best = -1, bd = 99; names.forEach((n, k) => { const d = Math.min(lev(w, n), n.length > 3 ? lev(w, n.slice(0, 3)) + 1 : 99); if (d < bd) { bd = d; best = k; } });
  return bd <= (w.length > 5 ? 2 : 1) ? [best, false] : [-1, false];
}
const validYMD = (y, m, d) => { const t = new Date(Date.UTC(y, m - 1, d)); return t.getUTCFullYear() === y && t.getUTCMonth() === m - 1 && t.getUTCDate() === d; };
const mkISO = (y, m, d) => y + '-' + pad(m) + '-' + pad(d);
// Returns suggestions [{ date, exact }] best first. Dates are day/month (Australian), weeks start Monday.
export function parseDateText(text, base) {
  const t0 = base || today(), s = String(text || '').trim().toLowerCase().replace(/\s+/g, ' '); if (!s) return [];
  const out = []; const add = (date, exact) => { if (date && !out.some(o => o.date === date)) out.push({ date, exact }); };
  const [Y, M0, D0] = t0.split('-').map(Number);
  const futureYear = (m, d) => { let y = Y; if (mkISO(y, m, d) < t0) y++; return validYMD(y, m, d) ? mkISO(y, m, d) : null; };
  let m;
  if ((m = s.match(/^(\d{4})-(\d{1,2})-(\d{1,2})$/))) { if (validYMD(+m[1], +m[2], +m[3])) add(mkISO(+m[1], +m[2], +m[3]), true); return out; }
  if ((m = s.match(/^(\d{1,2})[\/.-](\d{1,2})(?:[\/.-](\d{2}|\d{4}))?$/))) { const dd = +m[1], mm = +m[2]; if (m[3]) { const y = m[3].length === 2 ? 2000 + +m[3] : +m[3]; if (validYMD(y, mm, dd)) add(mkISO(y, mm, dd), true); } else add(futureYear(mm, dd), true); return out; }
  let dm = s.match(/^(\d{1,2})(?:st|nd|rd|th)?\s*(?:of\s+)?([a-z]{2,})(?:,?\s+(\d{4}))?$/), mon = null, dy = null, yr = null;
  if (dm) { dy = +dm[1]; mon = dm[2]; yr = dm[3]; } else if ((dm = s.match(/^([a-z]{2,})\s+(\d{1,2})(?:st|nd|rd|th)?(?:,?\s+(\d{4}))?$/))) { mon = dm[1]; dy = +dm[2]; yr = dm[3]; }
  if (mon) { const [mi, ex] = nameIdx(mon, MNN); if (mi >= 0) { if (yr) { if (validYMD(+yr, mi + 1, dy)) add(mkISO(+yr, mi + 1, dy), ex); } else add(futureYear(mi + 1, dy), ex); } return out; }
  if ((m = s.match(/^(?:in\s+)?(\d{1,3})\s*([a-z]+)(?:\s+(?:from now|time))?$/))) { const n = +m[1], [ui, ex] = nameIdx(m[2].replace(/s$/, ''), ['day', 'week', 'month']); if (ui >= 0) { const d = parseD(t0); if (ui === 0) d.setUTCDate(d.getUTCDate() + n); else if (ui === 1) d.setUTCDate(d.getUTCDate() + 7 * n); else d.setUTCMonth(d.getUTCMonth() + n); add(fmtISO(d), ex && /^in /.test(s)); return out; } }
  const words = s.split(' '); const next = words[0] === 'next' || words[0] === 'nxt', thisw = words[0] === 'this'; const w1 = (next || thisw) ? words.slice(1).join(' ') : s;
  const kw = [['today', () => t0], ['tomorrow', () => addDays(t0, 1)], ['yesterday', () => addDays(t0, -1)], ['tonight', () => t0]];
  if (!next && !thisw) { const w = words[0]; if (words.length === 1) { const [i, ex] = nameIdx(w, kw.map(k => k[0])); if (i >= 0) add(kw[i][1](), ex); } }
  if (/^(wk|week)$/.test(w1) || (w1.length >= 3 && lev(w1, 'week') <= 1)) { if (next) add(addDays(startOfWeek(t0), 7), true); }
  if (/^(mth|month)$/.test(w1) || (w1.length >= 4 && lev(w1, 'month') <= 1)) { if (next) { const d = parseD(t0); d.setUTCMonth(d.getUTCMonth() + 1, 1); add(fmtISO(d), true); } }
  if (/^(eom|end of (the )?month)$/.test(s)) add(fmtISO(new Date(Date.UTC(Y, M0, 0))), true);
  if (/^(eow|end of (the )?week)$/.test(s)) add(addDays(startOfWeek(t0), 4), true);
  if (words.length <= 2) { const [wi, ex] = nameIdx(w1, WDN); if (wi >= 0) { let d = addDays(startOfWeek(t0), wi); if (next) d = addDays(d, 7); else if (d < t0) d = addDays(d, 7); add(d, ex); if (!next && !thisw) add(addDays(d, 7), false); } }
  return out.slice(0, 4);
}
export function dateField({ value = null, onChange, placeholder = 'e.g. tomorrow, fri, 15 dec, 2026-12-01', clearable = true } = {}) {
  let cur = value || null, sug = [], act = 0;
  const inp = h('input.in', { type: 'text', autocomplete: 'off', placeholder, value: cur ? fmtDate(cur, false) : '', 'aria-label': 'Date', title: 'Type a date such as "tomorrow", "fri", "15 dec" or 2026-12-01, or use the calendar button' });
  const hint = h('div.dfhint'); const list = h('div.dfsug', { role: 'listbox' });
  const cal = h('button.ib', { type: 'button', title: 'Pick a date from the calendar', 'aria-label': 'Open the calendar', on: { click: () => datePop(cal, cur, v => set(v), { clearable }) } }, icon('cal', 16));
  const wrap = h('div.datefield', h('div.row', { style: { gap: '4px' } }, inp, cal), hint, list);
  const set = v => { cur = v || null; inp.value = cur ? fmtDate(cur, false) : ''; sug = []; paint(); onChange && onChange(cur); };
  const paint = () => {
    clear(list); list.style.display = sug.length ? '' : 'none';
    sug.forEach((x, i) => list.append(h('button.dfopt', { type: 'button', class: i === act ? 'on' : '', role: 'option', title: 'Use this date', on: { pointerdown: e => { e.preventDefault(); set(x.date); } } }, h('span', fmtDate(x.date, false)), h('span.hint', x.date))));
    const v = inp.value.trim();
    hint.className = 'dfhint' + (v && !sug.length && !cur ? ' bad' : ''); hint.textContent = !v ? '' : !sug.length && !(cur && inp.value === fmtDate(cur, false)) ? 'Not sure what date that is. Try “tomorrow”, “fri”, “15 dec” or 2026-12-01.' : sug.length && !sug[0].exact ? 'Did you mean one of these?' : '';
  };
  inp.addEventListener('input', () => { cur = null; sug = parseDateText(inp.value); act = 0; if (!inp.value.trim()) { sug = []; onChange && clearable && onChange(null); } paint(); });
  inp.addEventListener('keydown', e => {
    if (e.key === 'ArrowDown' && sug.length) { e.preventDefault(); act = (act + 1) % sug.length; paint(); }
    else if (e.key === 'ArrowUp' && sug.length) { e.preventDefault(); act = (act - 1 + sug.length) % sug.length; paint(); }
    else if (e.key === 'Enter' && sug.length) { e.preventDefault(); e.stopPropagation(); set(sug[act].date); }
    else if (e.key === 'Escape' && sug.length) { e.stopPropagation(); sug = []; paint(); }
  });
  inp.addEventListener('blur', () => setTimeout(() => { if (cur) return; if (sug.length && sug[0].exact) set(sug[0].date); else { sug = sug.length && !inp.value.trim() ? [] : sug; paint(); } }, 120));
  // What would be saved right now: the chosen date, or the best reading of what was typed. undefined = typed but not understood.
  wrap.getValue = () => { if (cur) return cur; const v = inp.value.trim(); if (!v) return null; const g = parseDateText(v); return g.length ? g[0].date : undefined; };
  wrap.setValue = v => { cur = v || null; inp.value = cur ? fmtDate(cur, false) : ''; sug = []; paint(); };
  paint(); return wrap;
}

// ---------- modal / confirm / prompt ----------
export function openModal({ title, body, actions = [], wide = false, onClose, dirty }) {
  const back = h('div.backdrop');
  const dlg = h('div.modal', { role: 'dialog', 'aria-modal': 'true', 'aria-label': title, class: wide ? 'wide' : '', tabindex: -1 },
    h('div.mh2', h('h2', title), h('button.ib', { 'aria-label': 'Close', on: { click: () => layer.close() } }, icon('x'))), h('div.mb', body),
    actions.length ? h('div.mf', actions.map(a => h('button.btn', { class: a.kind || 'secondary', on: { click: async () => { const r = a.onClick ? await a.onClick(layer) : undefined; if (r !== false && !a.stay) layer.close(); } } }, a.label))) : null);
  back.append(dlg); document.body.append(back);
  let done = false;
  const layer = pushLayer({
    el: dlg, close() { if (done) return; done = true; back.classList.add('out'); setTimeout(() => back.remove(), 150); popLayer(layer); onClose && onClose(); }
  });
  back.addEventListener('pointerdown', e => { if (e.target === back && !(dirty && dirty())) layer.close(); });
  requestAnimationFrame(() => { back.classList.add('in'); const f = $('input,textarea,select', dlg) || dlg; f.focus({ preventScroll: true }); });
  dlg.addEventListener('keydown', e => { // focus trap
    if (e.key !== 'Tab') return; const f = $$('button,input,textarea,select,[tabindex]:not([tabindex="-1"])', dlg).filter(x => !x.disabled && x.offsetParent !== null); if (!f.length) return;
    const first = f[0], last = f[f.length - 1]; if (e.shiftKey && document.activeElement === first) { e.preventDefault(); last.focus(); } else if (!e.shiftKey && document.activeElement === last) { e.preventDefault(); first.focus(); }
  });
  return layer;
}
export function confirmBox({ title, body, confirmLabel = 'Confirm', danger = false, cancelLabel = 'Cancel' }) {
  return new Promise(res => {
    let ok = false;
    openModal({ title, body: h('p.sub', body), onClose: () => res(ok), actions: [{ label: cancelLabel, kind: 'secondary' }, { label: confirmLabel, kind: danger ? 'danger' : 'primary', onClick: () => { ok = true; } }] });
  });
}
export function promptBox({ title, label, value = '', placeholder = '', confirmLabel = 'Save', multiline = false }) {
  return new Promise(res => {
    let out = null;
    const inp = multiline ? h('textarea.in', { rows: 4, value, placeholder }) : h('input.in', { value, placeholder, 'aria-label': label || title });
    const submit = l => { out = inp.value.trim(); l.close(); };
    const L = openModal({ title, body: h('label.fld', label ? h('span', label) : null, inp), onClose: () => res(out), actions: [{ label: 'Cancel' }, { label: confirmLabel, kind: 'primary', onClick: () => { out = inp.value.trim(); } }] });
    inp.addEventListener('keydown', e => { if (e.key === 'Enter' && !multiline) { e.preventDefault(); submit(L); } });
    setTimeout(() => { inp.focus(); inp.select && inp.select(); }, 40);
  });
}

// ---------- toast / banner ----------
let toastBox;
export function toast(msg, { kind = 'info', undo, ms, action } = {}) {
  if (!toastBox) toastBox = h('div.toasts', { 'aria-live': 'polite' }), document.body.append(toastBox);
  const t = h('div.toast', { class: kind }, h('span', msg), undo ? h('button.btn.ghost.sm', { on: { click: () => { undo(); kill(); } } }, 'Undo') : null,
    action ? h('button.btn.ghost.sm', { title: action.title || action.label, on: { click: () => { action.onClick(); kill(); } } }, action.label) : null);
  while (toastBox.children.length >= 3) toastBox.firstChild.remove(); // never let toasts pile up over the screen
  toastBox.append(t); requestAnimationFrame(() => t.classList.add('in'));
  const kill = () => { t.classList.remove('in'); setTimeout(() => t.remove(), 200); };
  setTimeout(kill, ms || (undo ? 5000 : action || kind === 'error' ? 6000 : 3200));
  return kill;
}
export function pill(text, colour) { return h('span.pill', h('span.dot', { style: { background: colour || 'var(--faint)' } }), text); }
export function emptyState(msg, action) { return h('div.empty', icon('check', 28), h('p', msg), action || null); }
export function btn(label, kind, onClick, ic) { return h('button.btn', { class: kind || 'secondary', on: { click: onClick } }, ic ? icon(ic, 15) : null, label); }
export function field(label, el, hint) { return h('label.fld', h('span', label), el, hint ? h('small.hint', hint) : null); }
export const COLOURS = { grey: '#8a857c', amber: '#e0a84a', red: '#e0605a', green: '#6fbf73', blue: '#6aa7e0', violet: '#a78be0', teal: '#5fc4c4', pink: '#d98bb0' };
export const colourOf = c => COLOURS[c] || (/^#[0-9a-f]{3,8}$/i.test(c || '') ? c : '#8a857c');
// tiny markdown subset for comments and descriptions (escape first, then format)
export function md(text, nameOf) {
  let s = esc(text);
  s = s.replace(/`([^`\n]+)`/g, '<code>$1</code>').replace(/\*\*([^*\n]+)\*\*/g, '<b>$1</b>').replace(/(^|[\s(])_([^_\n]+)_(?=[\s).,!?]|$)/g, '$1<i>$2</i>');
  s = s.replace(/\bhttps?:\/\/[^\s<]+/g, u => `<a href="${u}" target="_blank" rel="noopener noreferrer">${u}</a>`);
  s = s.replace(/@\[user:([^\]\s]+)\]/g, (_, id) => '<span class="mention">@' + esc(nameOf ? nameOf(id) : id) + '</span>');
  s = s.replace(/^(?:[-*] .*(?:\n|$))+/gm, blk => '<ul>' + blk.trim().split('\n').map(l => '<li>' + l.replace(/^[-*] /, '') + '</li>').join('') + '</ul>');
  return s.replace(/\n/g, '<br>');
}
