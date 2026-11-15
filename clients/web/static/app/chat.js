// The transcript: messages, reasoning, tool cards with their results and file
// diffs. Model and tool output is untrusted and only ever set as text.

import { request } from './api.js';
import { clear, formatDuration, h, icon, prettyName } from './dom.js';
import { renderMarkdown } from './markdown.js';
import { finishShown, messageText, toolCalls } from './model.js';
import { toolView } from './toolview.js';

const OUTPUT_PREVIEW = 20000;

// Transcript keeps one node per message, rebuilt only when the message, a
// result or a view it shows changes, so open cards stay open.
export class Transcript {
  constructor(container) {
    this.container = container;
    this.nodes = new Map();
    this.open = new Set();
    // follow keeps the newest message in view until the user scrolls up.
    this.follow = true;
    container.addEventListener('scroll', () => {
      this.follow = container.scrollHeight - container.scrollTop - container.clientHeight < 80;
    });
  }

  reset() {
    this.nodes.clear();
    this.open.clear();
    this.follow = true;
    clear(this.container);
  }

  render(model) {
    const stick = this.follow;
    const entries = model.visibleMessages();
    const seen = new Set();
    let previous = null;
    for (const entry of entries) {
      const id = entry.message.id;
      seen.add(id);
      const key = this.keyOf(entry, model);
      let cached = this.nodes.get(id);
      if (!cached || cached.key !== key) {
        const node = this.messageNode(entry.message, model);
        if (cached) cached.node.replaceWith(node);
        cached = { key, node };
        this.nodes.set(id, cached);
      }
      const want = previous ? previous.nextSibling : this.container.firstChild;
      if (want !== cached.node) this.container.insertBefore(cached.node, want);
      previous = cached.node;
    }
    for (const [id, cached] of this.nodes) {
      if (!seen.has(id)) {
        cached.node.remove();
        this.nodes.delete(id);
      }
    }
    if (!entries.length) this.container.replaceChildren(h('div', { class: 'empty' }, 'No messages yet. Write below, or type / for commands.'));
    else this.container.querySelector(':scope > .empty')?.remove();
    if (stick) this.container.scrollTop = this.container.scrollHeight;
  }

  keyOf(entry, model) {
    const calls = toolCalls(entry.message).map((call) => {
      const result = model.results.get(call.id);
      const update = model.toolUpdates.get(call.id);
      const task = call.name === 'agent' ? model.taskForCall(call.id) : null;
      const view = viewOf(call, result?.result);
      return [result?.rev || 0, update?.state || '', view ? 1 : 0, task?.status || ''].join(':');
    });
    return `${entry.rev}|${calls.join(',')}`;
  }

  messageNode(message, model) {
    if (message.compaction) return boundaryNode(message.compaction);
    const text = messageText(message);
    if (message.origin === 'engine' || message.role === 'system') {
      return h('div', { class: 'note' }, icon('spark'), renderMarkdown(text));
    }
    if (message.role === 'user') {
      return h('div', { class: 'msg user' }, h('div', { class: 'bubble' }, text.trim() ? h('div', { class: 'plain' }, text) : null, attachments(message)));
    }
    const body = h('div', { class: 'msg assistant' });
    for (const part of message.parts || []) {
      if (part.reasoning?.text?.trim()) body.append(this.details(`think:${message.id}`, h('span', { class: 'muted' }, 'Thinking'), h('div', { class: 'reasoning' }, part.reasoning.text), 'thinking'));
      else if (part.text?.text?.trim()) body.append(renderMarkdown(part.text.text));
      else if (part.tool_call && part.tool_call.name !== 'todo_write') body.append(this.toolCard(part.tool_call, model));
      else if (finishShown(part.finish)) body.append(h('div', { class: `finish ${part.finish.reason}` }, finishText(part.finish)));
    }
    if (!(message.parts || []).some((p) => p.text) && message.content?.trim()) body.prepend(renderMarkdown(message.content));
    if (message.model) body.append(h('div', { class: 'msg-meta' }, message.model));
    return body;
  }

  details(id, summary, content, cls = '') {
    const el = h('details', { class: cls, ontoggle: () => (el.open ? this.open.add(id) : this.open.delete(id)) }, h('summary', null, summary), content);
    el.open = this.open.has(id);
    return el;
  }

  toolCard(call, model) {
    const result = model.results.get(call.id)?.result;
    const update = model.toolUpdates.get(call.id);
    const view = viewOf(call, result);
    const state = toolState(call, result, update);
    const meta = [];
    const change = view?.file_change;
    if (change?.done) meta.push(h('span', { class: 'add' }, `+${change.additions}`), ' ', h('span', { class: 'del' }, `-${change.removals}`));
    if (result?.duration_ms) meta.push(` ${formatDuration(result.duration_ms)}`);
    const summary = [
      h('span', { class: `status ${state}` }, stateIcon(state)),
      h('span', { class: 'tool-title' }, view?.title || prettyName(call.name)),
      h('span', { class: 'tool-detail', title: view?.detail || '' }, view?.detail || ''),
      h('span', { class: 'tool-meta' }, meta),
    ];
    const body = h('div', { class: 'tool-body' });
    if (view?.params?.length) body.append(h('div', { class: 'params' }, view.params.map((p) => h('span', { class: 'param' }, `${p.key}: ${p.value}`))));
    if (call.name === 'agent') {
      const task = model.taskForCall(call.id);
      if (task) body.append(h('div', { class: 'params' }, h('span', { class: 'param' }, `subagent ${task.agent_name || ''} ${task.status}`.replace(/\s+/g, ' '))));
    }
    if (update?.state === 'waiting_approval') body.append(h('div', { class: 'muted' }, 'Waiting for approval.'));
    if (change?.files?.length) for (const file of change.files) body.append(diffView(file));
    if (result?.content) {
      const text = result.content.length > OUTPUT_PREVIEW ? `${result.content.slice(0, OUTPUT_PREVIEW)}\n...` : result.content;
      body.append(h('pre', { class: `output ${result.status === 'error' ? 'error' : ''}` }, text));
      if (result.output_path) body.append(h('div', { class: 'muted' }, `Full output: ${result.output_path}`));
    } else if (update?.error) {
      body.append(h('pre', { class: 'output error' }, update.error));
    }
    return this.details(`tool:${call.id}`, summary, body, `tool ${state}`);
  }
}

// viewOf is the call's view; calls reach the transcript with their whole input.
function viewOf(call, result) {
  return toolView(call.name, call.input, result?.metadata);
}

function toolState(call, result, update) {
  if (result) return result.status === 'error' ? 'error' : result.status === 'neutral' ? 'neutral' : 'done';
  if (update?.state === 'failed') return 'error';
  if (update?.state === 'waiting_approval') return 'waiting';
  if (call.deferred) return 'waiting';
  return 'running';
}

function stateIcon(state) {
  switch (state) {
    case 'done':
    case 'neutral':
      return icon('check', 'done');
    case 'error':
      return icon('cross', 'failed');
    case 'waiting':
      return icon('clock', 'waiting');
    default:
      return h('span', { class: 'spinner', role: 'img', 'aria-label': 'running' });
  }
}

function finishText(finish) {
  const label = { canceled: 'Canceled', error: 'Failed', max_tokens: 'Reply cut at the output limit', daemon_restart: 'Interrupted' }[finish.reason];
  return finish.message ? `${label}: ${finish.message}` : label;
}

function boundaryNode(compaction) {
  const label = compaction.cleared ? 'Context cleared' : `Context summarized${compaction.tokens_before ? ` (${compaction.tokens_before} -> ${compaction.tokens_after} tokens)` : ''}`;
  if (!compaction.summary) return h('div', { class: 'boundary' }, label);
  return h('details', { class: 'boundary' }, h('summary', null, label), renderMarkdown(compaction.summary));
}

export function diffView(file) {
  const rows = h('div', { class: 'diff-lines' });
  for (const hunk of file.hunks || []) {
    rows.append(h('div', { class: 'diff-hunk' }, `@@ -${hunk.from_line} +${hunk.to_line} @@`));
    let from = hunk.from_line;
    let to = hunk.to_line;
    for (const line of hunk.lines) {
      const kind = line.kind;
      const left = kind === 'insert' ? '' : from++;
      const right = kind === 'delete' ? '' : to++;
      rows.append(h('div', { class: `diff-line ${kind}` }, h('span', { class: 'ln' }, String(left)), h('span', { class: 'ln' }, String(right)), h('span', { class: 'sign' }, kind === 'insert' ? '+' : kind === 'delete' ? '-' : ' '), h('span', { class: 'code' }, line.text)));
    }
  }
  const title = file.moved_from ? `${file.moved_from} -> ${file.path}` : file.path;
  return h('div', { class: 'diff' }, h('div', { class: 'diff-file' }, h('span', null, title), h('span', { class: 'add' }, ` +${file.additions}`), h('span', { class: 'del' }, ` -${file.removals}`)), rows);
}

function attachments(message) {
  const out = [];
  for (const part of message.parts || []) {
    if (part.image) out.push(imageNode(part.image));
    else if (part.file) out.push(h('span', { class: 'chip' }, icon('file'), part.file.name || part.file.storage_path));
  }
  return out.length ? h('div', { class: 'attachments' }, out) : null;
}

const images = new Map();

function imageNode(image) {
  const el = h('img', { class: 'thumb', alt: image.name || 'image' });
  const path = image.storage_path;
  if (!path && image.data_base64) {
    el.src = URL.createObjectURL(blobOf(image.data_base64, image.mime_type));
    return el;
  }
  if (!images.has(path)) {
    const url = image.temporary ? `/v1/modules/storage/temp/${encodeURIComponent(path)}` : `/v1/modules/storage/files/${encodeURIComponent(path)}?encoding=base64`;
    images.set(path, request('GET', url).then((data) => URL.createObjectURL(blobOf(data.content_base64, image.mime_type || data.file?.mime_type))));
  }
  images.get(path).then((src) => (el.src = src), () => el.replaceWith(h('span', { class: 'chip' }, icon('image'), image.name || path)));
  return el;
}

function blobOf(base64, type) {
  const bytes = Uint8Array.from(atob(base64), (c) => c.charCodeAt(0));
  return new Blob([bytes], { type: /^image\/(png|jpeg|gif|webp|avif)$/.test(type || '') ? type : 'application/octet-stream' });
}

