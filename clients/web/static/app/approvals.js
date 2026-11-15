// Pending approvals of the session, its subagents' included: what the call
// would do (command, diff or arguments) and the answers the daemon takes.

import { request } from './api.js';
import { diffView } from './chat.js';
import { append, clear, h, icon, prettyName } from './dom.js';
import { toolView } from './toolview.js';

export function renderApprovals(container, approvals, notify) {
  clear(container);
  container.hidden = approvals.length === 0;
  for (const approval of approvals) container.append(approvalCard(approval, notify));
}

function approvalCard(approval, notify) {
  const params = approval.params ?? null;
  const view = toolView(approval.tool_name, params ? JSON.stringify(params) : '', params);
  const preview = h('div', { class: 'approval-preview' });
  if (approval.tool_name === 'bash' && params?.command) {
    preview.append(h('pre', { class: 'command' }, params.command));
    if (params.working_dir) preview.append(h('div', { class: 'muted' }, `in ${params.working_dir}`));
  } else if (view?.file_change?.files?.length) {
    for (const file of view.file_change.files) preview.append(diffView(file));
  } else if (approval.tool_name === 'exit_plan_mode' && params?.plan) {
    preview.append(h('pre', { class: 'output' }, params.plan));
  } else if (params && Object.keys(params).length) {
    preview.append(h('pre', { class: 'output' }, JSON.stringify(params, null, 2)));
  }

  const reason = h('textarea', { class: 'reason', rows: 2, placeholder: 'Reason the agent reads (optional)', hidden: true });
  const buttons = h('div', { class: 'approval-actions' });
  const resolve = async (body) => {
    for (const button of buttons.querySelectorAll('button')) button.disabled = true;
    try {
      await request('POST', `/v1/approvals/${encodeURIComponent(approval.id)}/resolve`, body);
    } catch (err) {
      notify(err.message, 'error');
      for (const button of buttons.querySelectorAll('button')) button.disabled = false;
    }
  };
  const suggestion = approval.suggestion ? approval.suggestion.tool + (approval.suggestion.pattern && approval.suggestion.pattern !== '*' ? `: ${approval.suggestion.pattern}` : '') : '';
  append(buttons, [
    h('button', { type: 'button', class: 'primary', onclick: () => resolve({ approved: true }) }, icon('check'), 'Allow'),
    suggestion ? h('button', { type: 'button', class: 'ghost', title: `Always allow ${suggestion} in this session`, onclick: () => resolve({ approved: true, always: 'session' }) }, 'Always: session') : null,
    suggestion ? h('button', { type: 'button', class: 'ghost', title: `Always allow ${suggestion} in every session`, onclick: () => resolve({ approved: true, always: 'global' }) }, 'Always: global') : null,
    h('button', { type: 'button', class: 'danger', onclick: () => resolve({ approved: false, reason: reason.value.trim() }) }, icon('cross'), 'Deny'),
    h('button', {
      type: 'button',
      class: 'ghost',
      onclick: () => {
        reason.hidden = false;
        reason.focus();
      },
    }, 'Deny with reason'),
  ]);
  reason.addEventListener('keydown', (e) => {
    if (e.key === 'Enter' && !e.shiftKey) {
      e.preventDefault();
      resolve({ approved: false, reason: reason.value.trim() });
    } else if (e.key === 'Escape') {
      reason.hidden = true;
    }
  });

  const title = view?.title || prettyName(approval.tool_name);
  return h(
    'section',
    { class: 'approval', 'aria-label': `Approval for ${title}` },
    h(
      'header',
      null,
      icon('shield'),
      h('strong', null, title),
      view?.detail ? h('span', { class: 'tool-detail' }, view.detail) : null,
      approval.agent_name ? h('span', { class: 'badge' }, `subagent ${approval.agent_name}`) : null,
    ),
    approval.description ? h('div', { class: 'plain' }, approval.description) : null,
    approval.path ? h('div', { class: 'muted' }, approval.path) : null,
    suggestion ? h('div', { class: 'muted' }, `Always allow would keep: ${suggestion}`) : null,
    preview,
    reason,
    buttons,
  );
}
