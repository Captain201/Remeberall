// The person's Trash as its own page (docs/08 section 14).
import { h, icon } from '../core.js';
import { trashCard } from './settings.js';

export const title = () => 'Trash';
export function render() {
  return h('div.pad-v', h('div.ph', h('h1', 'Trash')), h('div', { style: { maxWidth: '820px' } }, trashCard()));
}
