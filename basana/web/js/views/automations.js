// Automations editor (docs/09): When / If / Do built from the server's registry. Project > Automations tab.
import { h, clear, icon, avatar, menu, selectPop, openModal, confirmBox, promptBox, toast, ago, fmtTime, field, DAYS } from '../core.js';
import * as St from '../store.js';
import { S, all, get, cmd, getJSON } from '../store.js';

let selId = null, draft = null, dirty = false, runs = null, personal = false; // personal: editing My automations (no project), where "section" means a My Tasks section
const reg = () => St.settings().registry || { triggers: [], conditions: [], actions: [], user_refs: [], tokens: [], limits: {} };
const defOf = (kind, type) => (reg()[kind] || []).find(d => d.type === type);
const clone = o => JSON.parse(JSON.stringify(o));
const redraw = () => window.dispatchEvent(new Event('basana:sel'));
const lbl = d => (personal && d.personal_label) || d.label, snt = d => (personal && d.personal_sentence) || d.sentence;
const mySecs = () => all('my_sections').filter(x => x.user_id == null || x.user_id === S.me.uid).sort((a, b) => a.pos - b.pos);
const emptyDraft = () => ({ id: 0, name: 'New automation', enabled: true, triggers: [], conditions: { op: 'and', items: [] }, actions: [] });

export function render(p, member) {
  personal = +p.id === 0;
  const autos = all('automations').filter(a => +a.project_id === +p.id).sort((a, b) => a.name.localeCompare(b.name));
  if (selId && selId !== 'new' && !autos.some(a => a.id === selId)) { selId = null; draft = null; }
  if (selId && selId !== 'new' && (!draft || draft.id !== selId)) { const a = autos.find(x => x.id === selId); draft = clone({ id: a.id, name: a.name, enabled: a.enabled, triggers: a.triggers || [], conditions: a.conditions && a.conditions.op ? a.conditions : { op: 'and', items: [] }, actions: a.actions || [] }); dirty = false; runs = null; loadRuns(a.id); }
  const list = h('div', h('div.row', { style: { marginBottom: '10px' } }, h('strong.grow', 'Automations'), member ? h('button.btn.primary.sm', { on: { click: () => { selId = 'new'; draft = emptyDraft(); dirty = true; redraw(); } } }, icon('plus', 13), 'New') : null),
    autos.map(a => h('div.li', { class: selId === a.id ? 'on' : '', tabindex: 0, role: 'button', on: { click: () => { if (selId === a.id) return; selId = a.id; draft = null; redraw(); }, keydown: e => e.key === 'Enter' && e.currentTarget.click() } },
      h('div.row', h('strong.grow', a.name), h('button.sw', { class: a.enabled ? 'on' : '', 'aria-label': 'Enabled', on: { click: e => { e.stopPropagation(); if (member) cmd('automation.set_enabled', { id: a.id, enabled: !a.enabled }); } } })),
      a.paused_reason ? h('div.hint', { style: { color: 'var(--amber)' } }, 'Paused: ' + a.paused_reason) : a.last_run ? h('div.hint', `Last run ${ago(a.last_run.at)}: ${a.last_run.result}`) : h('div.hint', 'Never run'))),
    !autos.length ? h('div.hint', 'No automations yet.') : null,
    member ? h('button.btn.secondary.sm', { style: { marginTop: '8px' }, on: { click: () => libraryModal(p) } }, icon('bolt', 13), 'Browse library') : null);
  return h('div.pad-v', h('div.auto', list, selId && draft ? editor(p, member) : h('div.empty', icon('bolt', 28), h('p', autos.length ? 'Pick an automation, or make a new one.' : 'Automations do routine work for you, like assigning or notifying.'))));
}
async function loadRuns(id) { runs = await getJSON('/api/runs?automation=' + id); redraw(); }

function editor(p, member) {
  const d = draft, R = reg(), ro = !member;
  const touch = () => { dirty = true; redraw(); };
  const name = h('input.in', { value: d.name, readonly: ro, 'aria-label': 'Automation name', on: { input: e => { d.name = e.target.value; dirty = true; } } });
  const trigs = blockList('triggers', d.triggers, touch, ro, p, 'When…');
  const conds = groupEditor(d.conditions, touch, ro, p, 0);
  const acts = blockList('actions', d.actions, touch, ro, p, 'Do…');
  const sentence = 'When ' + (d.triggers.map(b => sent('triggers', b)).join(' or ') || '…') + (d.conditions.items.length ? ', and the conditions hold' : '') + ', ' + (d.actions.map(b => sent('actions', b)).join(', then ') || '…') + '.';
  return h('div', h('div.row', { style: { marginBottom: '10px' } }, name, !ro ? h('button.btn.primary', { disabled: !dirty, on: { click: save } }, 'Save') : null,
    d.id && !ro ? [h('button.btn.secondary', { on: { click: () => testModal(p) } }, icon('play', 13), 'Test'), h('button.btn.ghost', { on: { click: () => publishModal() } }, 'Add to library'), h('button.btn.danger', { on: { click: async () => { if (await confirmBox({ title: 'Delete “' + d.name + '”?', body: 'Its run history goes too.', confirmLabel: 'Delete', danger: true })) { await cmd('automation.delete', { id: d.id }); selId = null; draft = null; } } } }, icon('trash', 13))] : null),
    h('p.hint', { style: { marginBottom: '12px' } }, sentence),
    h('div.card', h('h3', 'When'), trigs), h('div.card', { style: { marginTop: '10px' } }, h('h3', 'If (optional)'), conds), h('div.card', { style: { marginTop: '10px' } }, h('h3', 'Do'), acts),
    d.id ? h('div.card', { style: { marginTop: '10px' } }, h('h3', 'Recent runs'), runs ? (runs.length ? runs.slice(0, 15).map(r => h('div.drow', { style: { cursor: 'default' } }, h('span.chip', { style: { cursor: 'default', color: r.result === 'ok' ? 'var(--green)' : r.result === 'failed' ? 'var(--red)' : 'var(--amber)' } }, r.result), h('span.tt', r.detail || ''), h('span.hint', ago(r.at)))) : h('div.hint', 'No runs yet.')) : h('div.hint', 'Loading…')) : null);
  async function save() {
    if (!d.name.trim()) return toast('Give it a name', { kind: 'error' });
    const body = { name: d.name.trim(), triggers: d.triggers, conditions: d.conditions.items.length ? d.conditions : null, actions: d.actions };
    const r = d.id ? await cmd('automation.update', { id: d.id, patch: body }) : await cmd('automation.create', { project_id: p.id, ...body, enabled: true });
    if (r.ok) { dirty = false; if (!d.id) { selId = r.result.id; draft = null; } toast('Saved'); const att = r.result && r.result.attention; if (att && att.length) toast('Saved but not enabled: ' + att[0], { kind: 'error' }); redraw(); }
  }
}
const sent = (kind, b) => { const d = defOf(kind, b.type); if (!d) return b.type; return snt(d).replace(/\{(\w+)\}/g, (_, k) => { const v = (b.params || {})[k]; return v == null || v === '' ? '…' : paramText(d, k, v); }); };
function paramText(d, k, v) { const pr = d.params.find(x => x.name === k); if (!pr) return String(v); const K = pr.kind;
  if (K === 'status') return (St.status(v) || {}).name || '…'; if (K === 'section') return (get(personal && d.type !== 'task.add_to_project' ? 'my_sections' : 'sections', v) || {}).name || '…'; if (K === 'project') return (St.project(v) || {}).name || '…'; if (K === 'field') return (get('fields', v) || {}).name || '…';
  if (K === 'user' || K === 'user_or_ref') return refName(v); if (K === 'users') return [].concat(v).map(refName).join(', '); if (K === 'weekdays') return [].concat(v).map(x => DAYS[(x + 6) % 7]).join(', ');
  if (K === 'enum') return ((pr.options || []).find(o => o.value === v) || {}).label || String(v); return String(typeof v === 'object' ? JSON.stringify(v) : v); }
const refName = v => { const r = (reg().user_refs || []).find(x => x.value === v); return r ? r.label : St.uname(v); };

function blockList(kind, items, touch, ro, p, ph) {
  const wrap = h('div'); const defs = reg()[kind];
  items.forEach((b, i) => wrap.append(blockCard(kind, b, touch, ro, p, { up: i > 0 ? () => { [items[i - 1], items[i]] = [items[i], items[i - 1]]; touch(); } : null, down: i < items.length - 1 ? () => { [items[i + 1], items[i]] = [items[i], items[i + 1]]; touch(); } : null, remove: () => { items.splice(i, 1); touch(); } })));
  if (!ro) wrap.append(h('div.row.wrap', h('button.btn.secondary.sm', { on: { click: e => pickDef(e.currentTarget, kind, d => { items.push({ type: d.type, params: defaults(d) }); touch(); }, p) } }, icon('plus', 13), kind === 'triggers' ? 'Add trigger' : 'Add action'), snippetBtn(kind === 'actions' ? 'action' : 'trigger', items, touch)));
  return wrap;
}
function snippetBtn(kind, items, touch) {
  const snips = all('snippets').filter(s => s.kind === kind); if (!snips.length) return null;
  return h('button.btn.ghost.sm', { on: { click: e => menu(e.currentTarget, snips.map(s => ({ label: s.name, icon: 'bolt', onClick: () => { items.push(clone(s.body)); touch(); } }))) } }, 'Insert snippet');
}
const defaults = d => { const o = {}; (d.params || []).forEach(pr => { if (pr.default !== undefined) o[pr.name] = pr.default; }); return o; };
function pickDef(anchor, kind, onPick, p) {
  const defs = reg()[kind].filter(d => !(p && +p.id === 0 && d.no_personal)); const opts = defs.map(d => ({ value: d.type, label: lbl(d), sub: d.category }));
  selectPop(anchor, opts, '', v => onPick(defOf(kind, v)), { placeholder: 'Find a block', minWidth: '300px' });
}
function blockCard(kind, b, touch, ro, p, act) {
  const d = defOf(kind, b.type);
  const card = h('div.blk', h('div.row', h('strong.grow', d ? lbl(d) : b.type + ' (unknown)'),
    !ro ? [act.up ? h('button.ib', { 'aria-label': 'Move up', on: { click: act.up } }, icon('up', 14)) : null, act.down ? h('button.ib', { 'aria-label': 'Move down', on: { click: act.down } }, icon('down', 14)) : null,
      h('button.ib', { 'aria-label': 'Save as snippet', title: 'Save as snippet', on: { click: async () => { const n = await promptBox({ title: 'Save as snippet', label: 'Name' }); if (n) { const r = await cmd('snippet.save', { kind: kind === 'triggers' ? 'trigger' : kind === 'conditions' ? 'condition' : 'action', name: n, body: b }); if (r.ok) toast('Snippet saved'); } } } }, icon('copy', 14)), h('button.ib', { 'aria-label': 'Remove', on: { click: act.remove } }, icon('x', 14))] : null));
  if (d) { b.params = b.params || {}; (d.params || []).filter(pr => !pr.scope || (pr.scope === 'personal') === personal).forEach(pr => card.append(paramField(pr, b.params, touch, ro, p, d))); }
  return card;
}
function paramField(pr, params, touch, ro, p, d) {
  const lib = p && +p.id === -1; // editing a Library item: references are stored by id and by name
  const nameOfRef = (K, v) => K === 'status' ? (St.status(v) || {}).name : K === 'field' ? (get('fields', v) || {}).name : (K === 'user' || K === 'user_or_ref') ? refName(v) : null;
  const set = v => { if (v === '' || v == null) { delete params[pr.name]; if (lib) delete params[pr.name + '_label']; } else { params[pr.name] = v; if (lib) { const L = nameOfRef(pr.kind, v); if (L) params[pr.name + '_label'] = L; } } touch(); };
  const v = params[pr.name]; const lab = h('span', pr.label + (pr.required ? ' *' : '')); const K = pr.kind; let ctl;
  const opts = (arr, cur, none) => h('select.in', { disabled: ro, on: { change: e => set(e.target.value === '' ? null : (e.target.dataset.num ? +e.target.value : e.target.value)) } }, none != null ? h('option', { value: '' }, none) : null, arr.map(o => h('option', { value: o.value, selected: String(o.value) === String(cur ?? '') }, o.label)));
  if (K === 'status') { ctl = opts(St.activeStatuses().map(s => ({ value: s.id, label: s.name })), v, pr.required ? 'Choose…' : 'Any status'); ctl.dataset.num = 1; }
  else if (K === 'section' && lib) ctl = h('input.in', { value: params[pr.name + '_label'] || '', placeholder: 'Section name (matched by name in the project)', title: 'Library items match sections by name when they are added to a project', on: { change: e => { delete params[pr.name]; if (e.target.value.trim()) params[pr.name + '_label'] = e.target.value.trim(); else delete params[pr.name + '_label']; touch(); } } });
  else if (K === 'section') {
    // "Also place in project": the section belongs to the project chosen in the same block. In My automations, sections are the person's My Tasks sections.
    const list = d && d.type === 'task.add_to_project' ? all('sections').filter(s => +s.project_id === +params.project_id).sort((a, b) => a.pos - b.pos) : personal ? mySecs() : all('sections').filter(s => +s.project_id === +p.id).sort((a, b) => a.pos - b.pos);
    ctl = opts(list.map(s => ({ value: s.id, label: s.name })), v, d && d.type === 'task.add_to_project' && !params.project_id ? 'Choose a project first' : pr.required ? 'Choose…' : 'Any section'); ctl.dataset.num = 1; }
  else if (K === 'project') { ctl = opts(all('projects').filter(x => !x.archived).map(x => ({ value: x.id, label: x.name })), v, 'Choose…'); ctl.dataset.num = 1; }
  else if (K === 'field') { ctl = opts(all('fields').filter(f => !f.retired).map(f => ({ value: f.id, label: f.name })), v, pr.required ? 'Choose…' : 'Any field'); ctl.dataset.num = 1; }
  else if (K === 'automation') { ctl = opts(all('automations').filter(a => +a.project_id === +p.id).map(a => ({ value: a.id, label: a.name })), v, 'Choose…'); ctl.dataset.num = 1; }
  else if (K === 'user') ctl = opts(St.editors().map(u => ({ value: u.id, label: u.name })), v, 'Nobody');
  else if (K === 'user_or_ref') ctl = opts([...(reg().user_refs || []), ...St.editors().map(u => ({ value: u.id, label: u.name }))], v, 'Nobody / anyone');
  else if (K === 'users') { const cur = [].concat(v || []); const all_ = [...(reg().user_refs || []), ...St.editors().map(u => ({ value: u.id, label: u.name }))]; ctl = h('div.row.wrap', cur.map(x => h('span.chip.on', { on: { click: () => { if (!ro) set(cur.filter(y => y !== x)); } } }, refName(x), icon('x', 11))), ro ? null : h('button.chip', { on: { click: e => selectPop(e.currentTarget, all_, cur, val => set(cur.includes(val) ? cur.filter(y => y !== val) : [...cur, val]), { multi: true }) } }, icon('plus', 11), 'Add')); }
  else if (K === 'enum') ctl = opts(pr.options || [], v, pr.required ? null : 'Any');
  else if (K === 'bool') ctl = h('button.sw', { class: v ? 'on' : '', disabled: ro, 'aria-pressed': !!v, on: { click: () => set(!v) } });
  else if (K === 'number') ctl = h('input.in', { type: 'number', value: v ?? '', readonly: ro, style: { maxWidth: '120px' }, on: { change: e => set(e.target.value === '' ? null : +e.target.value) } });
  else if (K === 'time') ctl = h('input.in', { type: 'time', value: v || '', readonly: ro, style: { maxWidth: '140px' }, on: { change: e => set(e.target.value) } });
  else if (K === 'weekdays') { const cur = new Set(v || []); ctl = h('div.row.wrap', [1, 2, 3, 4, 5, 6, 0].map(dn => h('button.chip', { class: cur.has(dn) ? 'on' : '', disabled: ro, on: { click: () => { cur.has(dn) ? cur.delete(dn) : cur.add(dn); set([...cur]); } } }, DAYS[(dn + 6) % 7]))); }
  else if (K === 'date_offset') { const m = v || { mode: 'today' }; ctl = h('div.row.wrap', h('select.in', { style: { width: 'auto' }, disabled: ro, on: { change: e => set(e.target.value === 'today' ? { mode: 'today' } : e.target.value === 'fixed' ? { mode: 'fixed', date: '' } : { mode: 'offset', days: 1, from: 'now' }) } }, [['today', 'Today'], ['offset', 'N days from…'], ['fixed', 'A fixed date']].map(([k, l]) => h('option', { value: k, selected: m.mode === k }, l))),
    m.mode === 'offset' ? [h('input.in', { type: 'number', value: m.days ?? 0, style: { width: '80px' }, readonly: ro, on: { change: e => set({ ...m, days: +e.target.value }) } }), h('select.in', { style: { width: 'auto' }, disabled: ro, on: { change: e => set({ ...m, from: e.target.value }) } }, [['now', 'today'], ['due', 'the due date'], ['start', 'the start date']].map(([k, l]) => h('option', { value: k, selected: (m.from || 'now') === k }, l)))] : null,
    m.mode === 'fixed' ? h('input.in', { type: 'date', value: m.date || '', style: { width: 'auto' }, readonly: ro, on: { change: e => set({ mode: 'fixed', date: e.target.value }) } }) : null); }
  else if (K === 'field_value') { const fid = params.field_id, f = get('fields', fid); if (!f) ctl = h('div.hint', 'Choose a field first'); else if (f.type === 'dropdown' || f.type === 'multi') ctl = opts((f.options || []).map(o => ({ value: o.id, label: o.name })), v, 'Empty'); else ctl = h('input.in', { value: v ?? '', type: f.type === 'number' ? 'number' : 'text', readonly: ro, on: { change: e => set(e.target.value === '' ? null : f.type === 'number' ? +e.target.value : e.target.value) } }); }
  else if (K === 'conditions') { const g = v && v.op ? v : { op: 'and', items: [] }; if (!v) params[pr.name] = g; ctl = groupEditor(g, touch, ro, p, 1); }
  else if (K === 'actions') { const arr = Array.isArray(v) ? v : (params[pr.name] = []); ctl = blockList('actions', arr, touch, ro, p); }
  else { // text, text_template
    ctl = h('textarea.in', { rows: K === 'text_template' ? 2 : 1, value: v ?? '', readonly: ro, on: { change: e => set(e.target.value) } }); }
  const f = h('label.fld', lab, ctl); if (K === 'text_template') f.append(h('small.hint', 'Tokens: ' + (reg().tokens || []).map(t => '{' + t + '}').join(' '))); if (pr.help) f.append(h('small.hint', pr.help)); return f;
}
function groupEditor(g, touch, ro, p, depth) {
  const wrap = h('div'); if (g.items.length > 1 || g.op === 'not') wrap.append(h('div.row', { style: { marginBottom: '6px' } }, 'Match', h('select.in', { style: { width: 'auto' }, disabled: ro, on: { change: e => { g.op = e.target.value; touch(); } } }, [['and', 'all of these'], ['or', 'any of these'], ['not', 'none of these']].map(([k, l]) => h('option', { value: k, selected: g.op === k }, l)))));
  g.items.forEach((it, i) => {
    if (it.op) { const sub = h('div.blk', h('div.row', h('strong.grow', 'Group'), ro ? null : h('button.ib', { on: { click: () => { g.items.splice(i, 1); touch(); } } }, icon('x', 14))), groupEditor(it, touch, ro, p, depth + 1)); wrap.append(sub); }
    else wrap.append(blockCard('conditions', it, touch, ro, p, { remove: () => { g.items.splice(i, 1); touch(); } }));
  });
  if (!ro) wrap.append(h('div.row.wrap', h('button.btn.secondary.sm', { on: { click: e => pickDef(e.currentTarget, 'conditions', d => { g.items.push({ type: d.type, params: defaults(d) }); touch(); }, p) } }, icon('plus', 13), 'Add condition'),
    depth < 2 ? h('button.btn.ghost.sm', { on: { click: () => { g.items.push({ op: 'or', items: [] }); touch(); } } }, 'Add group') : null));
  return wrap;
}
function testModal(p) {
  const placed = new Set(all('placements').map(pl => +pl.task_id)); const tasks = (personal ? all('tasks').filter(t => t.assignee_id === S.me.uid || (t.owner_id === S.me.uid && !t.parent_id && !placed.has(+t.id))) : St.projectTasks(p.id).map(x => x.t)).slice(0, 300); const sel = h('select.in', h('option', { value: '' }, 'No task (for schedule triggers)'), tasks.map(t => h('option', { value: t.id }, t.title)));
  const out = h('div');
  openModal({ title: 'Test automation', body: h('div', h('p.sub', 'Runs a dry run. Nothing is changed.'), h('label.fld', h('span', 'Pretend this task triggered it'), sel), out), actions: [{ label: 'Close' }, { label: 'Run test', kind: 'primary', stay: true, onClick: async () => { clear(out).append(h('p.sub', 'Running…')); const r = await cmd('automation.test', { id: draft.id, task_id: sel.value ? +sel.value : undefined }); clear(out); if (r.ok) { const x = r.result; out.append(h('p', h('strong', 'Result: '), x.result, x.detail ? ' · ' + x.detail : ''), h('ul', (x.effects || []).map(e => h('li', e)))); if (!(x.effects || []).length) out.append(h('p.hint', 'No effects.')); } return false; } }] });
}
function publishModal() {
  const d = draft; promptBox({ title: 'Add to library', label: 'Description', value: '', multiline: true, confirmLabel: 'Publish' }).then(desc => { if (desc != null) cmd('library.publish', { automation_id: d.id, name: d.name, description: desc }).then(r => r.ok && toast('Added to the library')); });
}
function libraryModal(p) {
  const lib = all('library');
  const body = h('div', lib.length ? lib.map(l => h('div.fileline', icon('bolt', 16), h('div.grow', h('strong', l.name), h('div.hint', l.description)), h('button.btn.secondary.sm', { on: { click: async e => { e.target.disabled = true; const r = await cmd('automation.import', { library_id: l.id, project_id: p.id }); if (r.ok) { toast('Imported. Check it, then switch it on.'); selId = r.result.id; draft = null; } } } }, 'Import'))) : h('div.hint', 'The library is empty.'));
  openModal({ title: 'Automation library', wide: true, body, actions: [{ label: 'Close' }] });
}

// ---- Library editing (Admin) ----
export const LIB = { id: -1, name: 'Library' };
export function blocksEditor(d, touch) {
  return h('div', h('div.card', h('h3', 'When'), blockList('triggers', d.triggers, touch, false, LIB)),
    h('div.card', { style: { marginTop: '10px' } }, h('h3', 'If (optional)'), groupEditor(d.conditions, touch, false, LIB, 0)),
    h('div.card', { style: { marginTop: '10px' } }, h('h3', 'Do'), blockList('actions', d.actions, touch, false, LIB)));
}
// Library bodies carry names beside ids (and sometimes only names); turn names back into ids where this server has them.
export function resolveLabels(d) {
  const find = (K, label) => K === 'status' ? St.activeStatuses().find(x => x.name === label) : K === 'field' ? all('fields').find(f => !f.retired && f.name === label) : null;
  const block = (kind, b) => {
    if (!b) return; if (b.op) { (b.items || []).forEach(x => block('conditions', x)); return; }
    const def = defOf(kind, b.type); b.params = b.params || {};
    (def ? def.params || [] : []).forEach(pr => {
      if ((pr.kind === 'status' || pr.kind === 'field') && !b.params[pr.name] && b.params[pr.name + '_label']) { const f = find(pr.kind, b.params[pr.name + '_label']); if (f) b.params[pr.name] = f.id; }
      if (pr.kind === 'conditions' && b.params[pr.name]) block('conditions', b.params[pr.name]);
      if (pr.kind === 'actions' && Array.isArray(b.params[pr.name])) b.params[pr.name].forEach(x => block('actions', x));
    });
  };
  (d.triggers || []).forEach(b => block('triggers', b)); block('conditions', d.conditions); (d.actions || []).forEach(b => block('actions', b));
  return d;
}
