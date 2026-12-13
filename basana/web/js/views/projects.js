// Projects list (docs/08 section 8) and the New project modal.
import { h, icon, avatar, openModal, field, toast, fmtDate, today, COLOURS } from '../core.js';
import * as St from '../store.js';
import { S, all, cmd } from '../store.js';
import * as T from '../tasks.js';

let mode = localStorage.getItem('basana.projects.mode') || 'cards', filt = 'all';
export const title = () => 'Projects';
export function stats(p) {
  const px = St.projectTasks(p.id).map(x => x.t), open = px.filter(t => !St.isDone(t)), t0 = today();
  const od = open.filter(t => t.due_date && t.due_date < t0).length, next = open.map(t => t.due_date).filter(d => d && d >= t0).sort()[0];
  return { total: px.length, open: open.length, done: px.length - open.length, od, next };
}
export function newProjectModal() {
  const name = h('input.in', { placeholder: 'Project name' }), desc = h('textarea.in', { rows: 2, placeholder: 'What is it for? (optional)' });
  const vis = h('select.in', h('option', { value: 'team' }, 'Team: everyone can see it'), h('option', { value: 'private' }, 'Private: only you and people you add'));
  const tpls = all('templates'); const tpl = h('select.in', h('option', { value: '' }, 'Blank project'), tpls.map(t => h('option', { value: t.id }, t.name)));
  const L = openModal({ title: 'New project', body: h('div', field('Name', name), field('Description', desc), field('Visibility', vis), tpls.length ? field('Start from', tpl) : null),
    actions: [{ label: 'Cancel' }, { label: 'Create project', kind: 'primary', onClick: async () => { if (!name.value.trim()) { toast('Give the project a name', { kind: 'error' }); return false; } const colour = Object.values(COLOURS)[Math.floor(Math.random() * 8)]; const r = await cmd('project.create', { name: name.value.trim(), description: desc.value.trim(), visibility: vis.value, colour, template_id: tpl.value ? +tpl.value : undefined }); if (r.ok) window.basanaGo('/p/' + r.result.id); else return false; } }] });
  name.addEventListener('keydown', e => { if (e.key === 'Enter') { e.preventDefault(); [...document.querySelectorAll('.mf .btn.primary')].pop().click(); } });
}
export function render() {
  let ps = all('projects'); const stars = new Set(all('stars').map(s => String(s.project_id)));
  ps = ps.filter(p => filt === 'archived' ? p.archived : !p.archived).filter(p => ({ all: true, mine: p.role !== 'none', team: p.visibility === 'team', private: p.visibility === 'private', starred: stars.has(String(p.id)), archived: true })[filt]).sort((a, b) => a.name.localeCompare(b.name));
  const redraw = () => window.dispatchEvent(new Event('basana:sel'));
  return h('div.pad-v', h('div.ph', h('h1', 'Projects'), h('span.grow'), h('div.seg', [['cards', 'board'], ['table', 'list']].map(([k, ic]) => h('button', { class: mode === k ? 'on' : '', 'aria-label': k, on: { click: () => { mode = k; localStorage.setItem('basana.projects.mode', k); redraw(); } } }, icon(ic, 14)))), St.editor() ? h('button.btn.primary', { on: { click: newProjectModal } }, icon('plus', 14), 'New project') : null),
    h('div.row.wrap', { style: { marginBottom: '14px' } }, ['all', 'mine', 'team', 'private', 'starred', 'archived'].map(k => h('button.chip', { class: filt === k ? 'on' : '', on: { click: () => { filt = k; redraw(); } } }, k[0].toUpperCase() + k.slice(1)))),
    !ps.length ? h('div.empty', icon('folder', 28), h('p', filt === 'all' ? 'No projects yet.' : 'No projects match.'), St.editor() && filt === 'all' ? h('button.btn.primary', { on: { click: newProjectModal } }, 'Create your first project') : null)
      : mode === 'cards' ? h('div.pgrid', ps.map(p => { const s = stats(p), pct = s.total ? Math.round(s.done * 100 / s.total) : 0; return h('a.card.crd', { href: '/p/' + p.id, style: { textDecoration: 'none', color: 'inherit' } }, h('div.row', h('span.pdot', { style: { background: p.colour || '#6fbf73', width: '12px', height: '12px', borderRadius: '4px' } }), h('strong.grow', p.name), p.visibility === 'private' ? icon('lock', 13) : null, stars.has(String(p.id)) ? h('span', { style: { color: 'var(--amber)' } }, icon('star', 14)) : null),
        h('div.hint', { style: { margin: '6px 0 10px', minHeight: '18px' } }, p.description || ''), h('div.pbar', h('i', { style: { width: pct + '%' } })), h('div.row', { style: { marginTop: '8px' } }, h('span.hint.grow', `${s.open} open` + (s.od ? ` · ${s.od} overdue` : '')), h('span.stack', [p.owner_id, ...(p.collab || [])].slice(0, 4).map(u => avatar(St.user(u), 22))))); }))
        : h('table.t', h('thead', h('tr', ['Name', 'Owner', 'Visibility', 'People', 'Open', 'Overdue', 'Next due'].map(c => h('th', c)))), h('tbody', ps.map(p => { const s = stats(p); return h('tr', { style: { cursor: 'pointer' }, on: { click: () => window.basanaGo('/p/' + p.id) } }, h('td', h('span.dot', { style: { background: p.colour || '#6fbf73' } }), ' ', p.name), h('td', St.uname(p.owner_id)), h('td', p.visibility), h('td', (p.collab || []).length + 1), h('td', s.open), h('td', s.od || ''), h('td', s.next ? fmtDate(s.next) : '')); }))));
}
