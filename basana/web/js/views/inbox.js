// Notifications page: the bell's full view.
import { h, icon } from '../core.js';
import { all, cmd } from '../store.js';
import { notifRow } from '../main.js';

let only = false;
export const title = () => 'Inbox';
export function render() {
  const l = all('notifications').sort((a, b) => b.id - a.id).filter(n => !only || !n.read_at);
  return h('div.pad-v', h('div.ph', h('h1', 'Inbox'), h('span.grow'), h('button.chip', { class: only ? 'on' : '', on: { click: () => { only = !only; window.dispatchEvent(new Event('basana:sel')); } } }, 'Unread only'), h('button.btn.secondary.sm', { on: { click: () => cmd('notification.read', { all: true }) } }, 'Mark all read')),
    h('div.card', { style: { padding: 0, overflow: 'hidden' } }, l.length ? l.map(n => notifRow(n)) : h('div.empty', icon('bell', 28), h('p', only ? 'No unread notifications.' : 'Nothing yet. Notifications about your tasks and mentions show here.'))));
}
