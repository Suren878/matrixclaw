// Side panel: the session goal and todo list, and its background tasks.

import { request } from './api.js';
import { clear, h, icon } from './dom.js';

const RUNNING = new Set(['pending', 'running', 'waiting_approval']);

export function renderTodo(container, model) {
  clear(container);
  const goal = model.goal;
  if (goal?.objective) {
    container.append(
      h('div', { class: 'goal' }, h('div', { class: 'panel-label' }, `Goal: ${goal.status}`), h('div', { class: 'plain' }, goal.objective), goal.runs_used ? h('div', { class: 'muted' }, `${goal.runs_used}${goal.max_runs ? ` of ${goal.max_runs}` : ''} runs`) : null),
    );
  }
  const items = model.todo?.items || [];
  if (!items.length) {
    container.append(h('div', { class: 'muted' }, 'No todo items.'));
    return;
  }
  const done = items.filter((i) => i.status === 'completed').length;
  container.append(h('div', { class: 'panel-label' }, `Todo ${done}/${items.length}`));
  container.append(
    h(
      'ul',
      { class: 'todo' },
      items.map((item) => h('li', { class: item.status }, h('span', { class: 'mark' }, item.status === 'completed' ? icon('check') : item.status === 'in_progress' ? h('span', { class: 'spinner' }) : null), h('span', null, item.status === 'in_progress' && item.active_form ? item.active_form : item.content))),
    ),
  );
}

export function renderTasks(container, model, notify) {
  clear(container);
  const tasks = [...model.tasks.values()].sort((a, b) => String(b.started_at).localeCompare(String(a.started_at)));
  if (!tasks.length) {
    container.append(h('div', { class: 'muted' }, 'No background tasks.'));
    return;
  }
  for (const task of tasks) {
    const running = RUNNING.has(task.status);
    const title = task.kind === 'subagent' ? `${task.agent_name || 'subagent'}: ${task.description || ''}` : task.description || task.command;
    container.append(
      h(
        'div',
        { class: `task ${task.status}` },
        h('div', { class: 'task-head' }, h('span', { class: 'badge' }, task.kind), h('span', { class: 'badge status-badge' }, task.status), running ? h('button', { type: 'button', class: 'ghost small', onclick: () => cancelTask(task, notify) }, 'Stop') : null),
        h('div', { class: 'task-title' }, title),
        task.kind === 'shell' && task.command && task.command !== title ? h('pre', { class: 'command' }, task.command) : null,
      ),
    );
  }
}

async function cancelTask(task, notify) {
  try {
    await request('POST', `/v1/tasks/${encodeURIComponent(task.id)}/cancel`);
  } catch (err) {
    notify(err.message, 'error');
  }
}
