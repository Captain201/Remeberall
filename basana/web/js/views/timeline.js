// Company Timeline (docs/08 section 13b): every dated Task in every Project on one Gantt, Milestones in a group on top.
import { h } from '../core.js';
import * as St from '../store.js';
import { all, cmd, pref } from '../store.js';
import * as T from '../tasks.js';
import * as L from '../layouts.js';
import { ganttTab } from './project.js';

const f = {}; // the filter bar's state (kept while you move around)
export const title = () => 'Timeline';

// A Task belongs on this page when it has a date and sits in at least one live Project the person can see.
// The store only holds Projects the server lets this person see (every Team project for an editor), so no role check here:
// a role of 'none' just means "not a member of this Team project".
const inLiveProject = t => T.plcOf(t.id).some(pl => { const p = St.project(pl.project_id); return p && !p.archived; });
const startOf = t => t.start_date || t.due_date;

export function render() {
  const showDone = !!pref('tl_show_done', false), repaint = () => window.dispatchEvent(new Event('basana:sel'));
  let tasks = all('tasks').filter(t => startOf(t) && inLiveProject(t) && (showDone || !St.isDone(t)));
  tasks = L.applyFilter(tasks, f);
  const byDate = (a, b) => startOf(a).localeCompare(startOf(b)) || (a.title || '').localeCompare(b.title || '');
  // Vibe Timeline: one line per live Project holding all of its Milestones, to see peaks and lulls across Projects at a glance.
  const byProject = new Map();
  tasks.filter(t => t.is_milestone).forEach(t => T.plcOf(t.id).forEach(pl => { const p = St.project(pl.project_id); if (p && !p.archived) { if (!byProject.has(p.id)) byProject.set(p.id, { p, ms: [] }); byProject.get(p.id).ms.push(t); } }));
  const first = v => v.ms.map(startOf).sort()[0];
  const vibe = [...byProject.values()].sort((a, b) => first(a).localeCompare(first(b)) || a.p.name.localeCompare(b.p.name));
  const groups = [
    { s: { name: 'Vibe Timeline' }, tasks: [], vibe },
    { s: { name: 'Milestones' }, tasks: tasks.filter(t => t.is_milestone).sort(byDate) },
    { s: { name: 'Tasks' }, tasks: tasks.filter(t => !t.is_milestone).sort(byDate) },
  ];
  const wrap = h('div', { style: { display: 'flex', flexDirection: 'column', height: '100%' } });
  // Same header as a Project (div.ph2). A Project's title is pushed in by its colour box (14px + 12px gap); this page has none, so indent the same amount.
  wrap.append(h('div.ph2', { style: { paddingBottom: '10px' } }, h('div.r1', h('h1', { style: { paddingLeft: '26px', cursor: 'default' } }, 'Company wide timeline'), h('span.grow'), h('span.hint', 'Every dated task across all projects. The Vibe Timeline and Milestones are listed first.'), L.showDoneChip(showDone, () => cmd('pref.set', { key: 'tl_show_done', value: !showDone })))));
  wrap.append(L.filterBar(f, repaint, { members: St.editors(), onApply: spec => { Object.keys(f).forEach(k => delete f[k]); Object.assign(f, spec); repaint(); } }));
  const body = h('div', { style: { flex: 1, minHeight: 0, overflow: 'hidden' } });
  body.append(ganttTab(null, f, St.editor(), groups, !showDone, { company: true }));
  wrap.append(body);
  const bb = L.bulkBar(); if (bb) wrap.append(bb);
  return wrap;
}
