// The read model of one session, as the terminal keeps it
// (clients/terminal/chat/readmodel): built from GET /v1/snapshot and changed
// only by live events after the snapshot's event id.

const ACTIVE = new Set(['accepted', 'running', 'waiting_approval', 'waiting_events']);
const TODO_TOOL = 'todo_write';

let revisions = 0;

export class Model {
  constructor(snapshot) {
    this.eventId = snapshot.event_id || 0;
    this.sessionId = snapshot.session_id || '';
    this.session = snapshot.session || null;
    this.context = snapshot.context || null;
    this.todo = snapshot.todo || null;
    this.goal = snapshot.goal || null;
    this.run = snapshot.run || null;
    this.activity = null;
    this.messages = new Map();
    this.results = new Map();
    this.toolUpdates = new Map();
    this.approvals = new Map();
    this.notifications = new Map();
    this.tasks = new Map();
    this.inputs = new Map();
    for (const message of snapshot.messages || []) this.putMessage(message);
    for (const update of snapshot.tool_updates || []) if (update.tool_call_id) this.toolUpdates.set(update.tool_call_id, update);
    for (const approval of snapshot.approvals || []) this.approvals.set(approval.id, approval);
    for (const n of snapshot.approval_notifications || []) if (n.tool_call_id) this.notifications.set(n.tool_call_id, n);
    for (const task of snapshot.subagents || []) this.tasks.set(task.id, task);
    for (const input of snapshot.pending_inputs || []) this.putInput(input);
  }

  get busy() {
    return Boolean(this.run && ACTIVE.has(this.run.status));
  }

  // apply folds an event ({type, id, session_id, payload}) into the model.
  apply(event) {
    if (event.session_id && event.session_id !== this.sessionId) return;
    const payload = event.payload;
    switch (event.type) {
      case 'message.created':
      case 'message.updated':
        this.putMessage(payload);
        break;
      case 'approval.requested':
        this.approvals.set(payload.id, payload);
        this.notifications.delete(payload.tool_call_id);
        break;
      case 'approval.resolved':
        this.approvals.delete(payload.approval_id);
        for (const [id, approval] of this.approvals) if (approval.tool_call_id === payload.tool_call_id) this.approvals.delete(id);
        if (payload.tool_call_id) this.notifications.set(payload.tool_call_id, payload);
        break;
      case 'tool.updated':
        if (payload.tool_call_id) this.toolUpdates.set(payload.tool_call_id, payload);
        break;
      case 'run.updated':
        this.run = payload;
        if (this.activity && (this.activity.run_id !== payload.id || !ACTIVE.has(payload.status))) this.activity = null;
        break;
      case 'run.activity':
        this.activity = payload.activity ? payload : null;
        break;
      case 'todo.updated':
        this.todo = payload;
        break;
      case 'goal.updated':
        this.goal = payload.goal || null;
        break;
      case 'context.updated':
        this.context = { ...(this.context || {}), token_estimate: payload.token_estimate, window_tokens: payload.window_tokens, cost_usd: payload.cost_usd };
        break;
      case 'task.updated':
        this.tasks.set(payload.id, payload);
        break;
      case 'input.updated':
        this.putInput(payload);
        break;
    }
  }

  putMessage(message) {
    if (!message?.id || message.origin === 'engine_model') return;
    const rev = ++revisions;
    const order = this.messages.get(message.id)?.order ?? rev;
    this.messages.set(message.id, { message, rev, order });
    for (const part of message.parts || []) {
      if (part.tool_result?.tool_call_id) this.results.set(part.tool_result.tool_call_id, { result: part.tool_result, rev });
    }
  }

  putInput(input) {
    if (!input?.id) return;
    if (input.status === 'pending') this.inputs.set(input.id, input);
    else this.inputs.delete(input.id);
  }

  // visibleMessages are the messages the transcript shows, in the order they
  // were first seen: the snapshot's, then as events created them.
  visibleMessages() {
    const out = [];
    for (const entry of this.messages.values()) if (shown(entry.message)) out.push(entry);
    return out.sort((a, b) => a.order - b.order);
  }

  // taskForCall is the subagent task an agent tool call started.
  taskForCall(callId) {
    for (const task of this.tasks.values()) if (task.parent_tool_call_id === callId) return task;
    return null;
  }

  pendingApprovals() {
    return [...this.approvals.values()].sort((a, b) => (a.path || '').localeCompare(b.path || '') || a.id.localeCompare(b.id));
  }

  pendingInputs() {
    return [...this.inputs.values()].sort((a, b) => String(a.created_at).localeCompare(String(b.created_at)));
  }
}

export function toolCalls(message) {
  return (message.parts || []).filter((p) => p.tool_call && p.tool_call.name !== TODO_TOOL).map((p) => p.tool_call);
}

export function messageText(message) {
  const text = (message.parts || []).filter((p) => p.text).map((p) => p.text.text).join('\n\n');
  return text.trim() ? text : message.content || '';
}

function shown(message) {
  if (message.role === 'tool') return false;
  if (message.compaction) return true;
  if (messageText(message).trim()) return true;
  return (message.parts || []).some((p) => p.reasoning?.text?.trim() || (p.tool_call && p.tool_call.name !== TODO_TOOL) || p.image || p.file || finishShown(p.finish));
}

// finishShown reports whether a reply's finish part says how it went wrong.
export function finishShown(finish) {
  return ['canceled', 'error', 'max_tokens', 'daemon_restart'].includes(finish?.reason);
}
