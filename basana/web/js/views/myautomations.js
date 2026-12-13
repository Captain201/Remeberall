// My automations: routine work for the tasks assigned to you and your personal tasks (project_id 0).
import { h, icon } from '../core.js';
import * as St from '../store.js';
import * as Auto from './automations.js';

export const title = () => 'My automations';
export function render() {
  const p = { id: 0, name: 'My tasks' };
  return h('div', h('div.ph', { style: { padding: '16px 20px 0' } }, h('h1', 'My automations'), h('span.hint', 'These run for tasks assigned to you and for your personal tasks. Only you can see and change them.')), Auto.render(p, St.editor()));
}
