// The signed-in client: sessions, the transcript of the bound session, its
// approvals, composer, panels and the controlplane screens.

import { CLIENT, externalKey, openEvents, request } from './api.js';
import { renderApprovals } from './approvals.js';
import { Transcript } from './chat.js';
import { append, clear, formatCost, formatTokens, h, icon, iconButton } from './dom.js';
import { Model } from './model.js';
import { renderTasks, renderTodo } from './panels.js';
import { Screens } from './screens.js';
import { currentTheme, cycleTheme } from './theme.js';
import { onToolViews } from './toolview.js';

const KEY = externalKey();
const BINDING = `client=${CLIENT}&external_key=${encodeURIComponent(KEY)}`;
const MAX_ATTACHMENT = 25 << 20;
const MODES = { default: 'Ask first', accept_edits: 'Edits only', full_auto: 'Full auto', plan: 'Plan' };
const RUN_LABEL = { accepted: 'Starting', running: 'Working', waiting_approval: 'Needs approval', waiting_events: 'Waiting for tasks', failed: 'Failed', canceled: 'Canceled', completed: 'Done' };
const THEME_ICON = { auto: 'auto', dark: 'moon', light: 'sun' };
const NARROW = matchMedia('(max-width: 1100px)');

export class App {
  constructor(root, signOut) {
    this.root = root;
    this.signOut = signOut;
    this.model = null;
    this.sessions = [];
    this.commands = [];
    this.generation = 0;
    this.retry = 0;
    this.attachments = [];
    this.busyMode = 'steer';
    this.frame = 0;
    this.screens = new Screens((line, options) => this.command(line, options), (submit, answer) => this.answer(submit, answer));
    this.build();
    onToolViews(() => this.schedule());
    this.onKey = (e) => this.key(e);
    this.onVisible = () => document.visibilityState === 'visible' && this.loadSessions();
  }

  start() {
    document.addEventListener('keydown', this.onKey);
    document.addEventListener('visibilitychange', this.onVisible);
    request('GET', '/v1/commands').then((data) => (this.commands = data.commands || []), () => {});
    this.connect();
  }

  stop() {
    this.stopped = true;
    this.abort?.abort();
    clearTimeout(this.retryTimer);
    document.removeEventListener('keydown', this.onKey);
    document.removeEventListener('visibilitychange', this.onVisible);
    this.screens.dialog.remove();
    this.toasts.remove();
  }

  build() {
    this.sessionList = h('nav', { class: 'session-list', 'aria-label': 'Sessions' });
    this.themeButton = iconButton(THEME_ICON[currentTheme()], `Theme: ${currentTheme()}`, () => this.toggleTheme());
    this.sidebar = h(
      'aside',
      { class: 'sidebar', id: 'sidebar' },
      h('div', { class: 'sidebar-head' }, h('div', { class: 'brand' }, h('span', { class: 'brand-mark' }), 'MatrixClaw'), iconButton('plus', 'New session', () => this.command('/new'))),
      this.sessionList,
      h('div', { class: 'sidebar-foot' }, this.themeButton, iconButton('logout', 'Sign out', () => this.signOut())),
    );
    this.title = h('h1', null, 'MatrixClaw');
    this.subtitle = h('div', { class: 'subtitle' });
    this.runStatus = h('span', { class: 'run-status', role: 'status' });
    this.contextButton = h('button', { type: 'button', class: 'meter', title: 'Context (/context)', onclick: () => this.command('/context') });
    this.costButton = h('button', { type: 'button', class: 'cost', title: 'Usage and cost (/usage)', hidden: true, onclick: () => this.command('/usage') });
    const top = h(
      'header',
      { class: 'topbar' },
      iconButton('menu', 'Sessions', () => this.toggleSidebar(), 'only-narrow'),
      h('div', { class: 'heading' }, this.title, this.subtitle),
      this.runStatus,
      this.contextButton,
      this.costButton,
      iconButton('slash', 'Commands (Ctrl+K)', () => this.command('/help')),
      iconButton('list', 'Todo and tasks', () => this.togglePanel()),
    );
    this.transcriptEl = h('div', { class: 'transcript', role: 'log', 'aria-live': 'polite' });
    this.transcript = new Transcript(this.transcriptEl);
    this.approvalsEl = h('div', { class: 'approvals', hidden: true });
    this.activityEl = h('div', { class: 'activity', hidden: true });
    this.queuedEl = h('div', { class: 'queued', hidden: true });
    this.suggestEl = h('div', { class: 'suggest', role: 'listbox', hidden: true });
    this.attachEl = h('div', { class: 'attachments pending', hidden: true });
    this.input = h('textarea', { rows: 1, placeholder: 'Message, or / for commands', 'aria-label': 'Message', spellcheck: 'true', oninput: () => this.inputChanged(), onkeydown: (e) => this.inputKey(e), onpaste: (e) => this.paste(e) });
    this.fileInput = h('input', { type: 'file', multiple: true, hidden: true, onchange: () => this.addFiles([...this.fileInput.files]) });
    this.modeSelect = h(
      'select',
      { class: 'busy-mode', 'aria-label': 'While a run works', hidden: true, onchange: () => (this.busyMode = this.modeSelect.value) },
      h('option', { value: 'steer' }, 'Steer'),
      h('option', { value: 'queue' }, 'Queue'),
      h('option', { value: 'interrupt' }, 'Interrupt'),
    );
    this.sendButton = iconButton('send', 'Send (Enter)', () => this.send(), 'send');
    this.stopButton = iconButton('stop', 'Stop the run (Esc)', () => this.cancelRun(), 'stop');
    this.stopButton.hidden = true;
    const composer = h(
      'div',
      { class: 'composer', ondragover: (e) => e.preventDefault(), ondrop: (e) => this.drop(e) },
      this.suggestEl,
      this.attachEl,
      h('div', { class: 'composer-row' }, iconButton('clip', 'Attach files', () => this.fileInput.click()), this.input, this.modeSelect, this.stopButton, this.sendButton),
      this.fileInput,
    );
    const main = h('main', { class: 'main' }, top, this.transcriptEl, h('div', { class: 'dock' }, this.approvalsEl, this.activityEl, this.queuedEl, composer));
    this.todoEl = h('div', { class: 'panel-body' });
    this.tasksEl = h('div', { class: 'panel-body', hidden: true });
    this.todoTab = h('button', { type: 'button', class: 'tab active', onclick: () => this.tab('todo') }, 'Todo');
    this.tasksTab = h('button', { type: 'button', class: 'tab', onclick: () => this.tab('tasks') }, 'Tasks');
    const panel = h('aside', { class: 'panel', 'aria-label': 'Todo and tasks' }, h('div', { class: 'tabs' }, this.todoTab, this.tasksTab, iconButton('close', 'Close panel', () => this.togglePanel(), 'only-narrow')), this.todoEl, this.tasksEl);
    const scrim = h('div', { class: 'scrim', onclick: () => this.shell.classList.remove('sidebar-open', 'panel-open') });
    this.shell = h('div', { class: 'shell' }, this.sidebar, main, panel, scrim);
    this.toasts = h('div', { class: 'toasts', 'aria-live': 'assertive' });
    this.root.append(this.shell);
    document.body.append(this.toasts);
  }

  // connect follows the documented read model: subscribe to the session's
  // events, load the snapshot, drop events it already holds, and start over
  // whenever the stream ends.
  async connect() {
    const generation = ++this.generation;
    this.abort?.abort();
    const abort = new AbortController();
    this.abort = abort;
    clearTimeout(this.retryTimer);
    try {
      await this.loadSessions();
      let sessionId = await this.boundSession();
      if (!sessionId && this.sessions.length) sessionId = await this.use(this.sessions[0].id);
      if (generation !== this.generation) return;
      if (!sessionId) {
        this.show(null);
        return;
      }
      let model = null;
      const early = [];
      const stream = await openEvents(
        `/v1/events?session_id=${encodeURIComponent(sessionId)}`,
        (raw) => {
          if (raw.type === 'ready' || generation !== this.generation) return;
          const event = JSON.parse(raw.data);
          if (!model) early.push(event);
          else if (event.id > model.eventId) this.event(model, event);
        },
        abort.signal,
      );
      const { snapshot } = await request('GET', `/v1/snapshot?${BINDING}`, undefined, { signal: abort.signal });
      if (generation !== this.generation) return;
      if (snapshot.session_id !== sessionId) {
        this.connect();
        return;
      }
      model = new Model(snapshot);
      for (const event of early) if (event.id > model.eventId) model.apply(event);
      const { tasks } = await request('GET', `/v1/sessions/${encodeURIComponent(sessionId)}/tasks`, undefined, { signal: abort.signal });
      for (const task of tasks || []) if (!model.tasks.has(task.id)) model.tasks.set(task.id, task);
      this.retry = 0;
      this.show(model);
      stream.closed.then(
        () => this.reconnect(generation),
        () => this.reconnect(generation),
      );
    } catch (err) {
      if (abort.signal.aborted || generation !== this.generation) return;
      this.toast(`Connection: ${err.message}`, 'error');
      this.reconnect(generation);
    }
  }

  reconnect(generation) {
    if (this.stopped || generation !== this.generation) return;
    const delay = Math.min(10000, 500 * 2 ** this.retry++);
    this.runStatus.textContent = 'Reconnecting';
    this.runStatus.className = 'run-status offline';
    this.retryTimer = setTimeout(() => this.connect(), delay);
  }

  async boundSession() {
    try {
      const { binding } = await request('GET', `/v1/bindings/current?${BINDING}`);
      return binding.session_id || '';
    } catch (err) {
      if (err.status === 404) return '';
      throw err;
    }
  }

  async use(sessionId) {
    const { binding } = await request('POST', '/v1/bindings/use', { client: CLIENT, external_key: KEY, session_id: sessionId });
    return binding.session_id;
  }

  async switchTo(sessionId) {
    this.shell.classList.remove('sidebar-open');
    if (sessionId === this.model?.sessionId) return;
    try {
      await this.use(sessionId);
      this.connect();
    } catch (err) {
      this.toast(err.message, 'error');
    }
  }

  async loadSessions() {
    try {
      const { sessions } = await request('GET', '/v1/sessions');
      this.sessions = (sessions || []).filter((s) => !s.hidden).sort((a, b) => String(b.updated_at).localeCompare(String(a.updated_at)));
    } catch (err) {
      if (err.status !== 401) this.toast(err.message, 'error');
    }
    this.renderSessions();
    if (this.model) this.schedule();
  }

  event(model, event) {
    model.apply(event);
    if (event.type === 'run.updated' && !model.busy) this.loadSessions();
    this.schedule();
  }

  show(model) {
    const changed = model?.sessionId !== this.model?.sessionId;
    this.model = model;
    if (changed) {
      this.transcript.reset();
      this.attachments = [];
    }
    this.renderSessions();
    this.render();
  }

  schedule() {
    if (this.frame) return;
    this.frame = requestAnimationFrame(() => {
      this.frame = 0;
      this.render();
    });
  }

  render() {
    const model = this.model;
    if (!model) {
      this.title.textContent = 'No session';
      this.subtitle.textContent = 'Create one with New session or /new.';
      this.runStatus.textContent = '';
      this.contextButton.hidden = this.costButton.hidden = true;
      this.transcriptEl.replaceChildren(h('div', { class: 'empty' }, h('button', { type: 'button', class: 'primary', onclick: () => this.command('/new') }, icon('plus'), 'New session')));
      renderApprovals(this.approvalsEl, [], this.toast.bind(this));
      return;
    }
    // The session list is newer than the snapshot after a run renamed it.
    const session = { ...model.session, ...this.sessions.find((s) => s.id === model.sessionId) };
    this.title.textContent = session.title || 'Untitled session';
    append(clear(this.subtitle), [
      h('button', { type: 'button', class: 'link', title: 'Provider and model (/provider)', onclick: () => this.command('/provider') }, session.external_agent_name || [session.provider_id, session.model_id].filter(Boolean).join(' / ') || 'default model'),
      session.external_agent_id ? null : h('button', { type: 'button', class: `link mode ${session.permission_mode || 'default'}`, title: 'Permission mode (/permissions)', onclick: () => this.command('/permissions') }, MODES[session.permission_mode || 'default'] || session.permission_mode),
      session.working_dir ? h('span', { class: 'muted path' }, session.working_dir) : null,
    ]);
    const run = model.run;
    this.runStatus.textContent = run ? RUN_LABEL[run.status] || run.status : '';
    this.runStatus.className = `run-status ${run?.status || ''}`;
    this.runStatus.title = run?.error || '';
    const context = model.context;
    this.contextButton.hidden = !context?.window_tokens;
    if (context?.window_tokens) {
      const percent = Math.min(100, Math.round((100 * context.token_estimate) / context.window_tokens));
      clear(this.contextButton).append(h('span', { class: 'bar' }, h('span', { class: `fill ${percent >= 80 ? 'hot' : ''}`, dataset: { percent } })), `${formatTokens(context.token_estimate)} / ${formatTokens(context.window_tokens)}`);
      this.contextButton.querySelector('.fill').style.width = `${percent}%`;
    }
    const cost = formatCost(context?.cost_usd);
    this.costButton.hidden = !cost;
    this.costButton.textContent = cost;
    this.transcript.render(model);
    renderApprovals(this.approvalsEl, model.pendingApprovals(), this.toast.bind(this));
    this.renderActivity(model);
    this.renderQueued(model);
    this.modeSelect.hidden = !model.busy;
    this.stopButton.hidden = !model.busy;
    renderTodo(this.todoEl, model);
    renderTasks(this.tasksEl, model, this.toast.bind(this));
    const open = (model.todo?.items || []).filter((i) => i.status !== 'completed').length;
    this.todoTab.textContent = open ? `Todo (${open})` : 'Todo';
    const running = [...model.tasks.values()].filter((t) => ['pending', 'running', 'waiting_approval'].includes(t.status)).length;
    this.tasksTab.textContent = running ? `Tasks (${running})` : 'Tasks';
  }

  renderActivity(model) {
    const activity = model.activity;
    let text = '';
    if (activity?.activity === 'thinking') text = activity.reasoning ? `Thinking: ${activity.reasoning}` : 'Thinking';
    else if (activity?.activity === 'calling_tool') text = `Preparing ${activity.tool_name || 'a tool'}`;
    else if (model.busy && model.run.status !== 'waiting_approval') text = RUN_LABEL[model.run.status];
    this.activityEl.hidden = !text;
    clear(this.activityEl).append(h('span', { class: 'spinner' }), h('span', { class: 'activity-text' }, text));
  }

  renderQueued(model) {
    const inputs = model.pendingInputs();
    this.queuedEl.hidden = !inputs.length;
    clear(this.queuedEl).append(...inputs.map((input) => h('div', { class: 'queued-item' }, h('span', { class: 'badge' }, input.mode === 'steer' ? 'steer' : 'queued'), h('span', { class: 'queued-text' }, input.text || '(attachment)'))));
  }

  renderSessions() {
    clear(this.sessionList);
    if (!this.sessions.length) this.sessionList.append(h('div', { class: 'muted' }, 'No sessions yet.'));
    for (const session of this.sessions) {
      const current = session.id === this.model?.sessionId;
      this.sessionList.append(
        h(
          'div',
          { class: `session-item ${current ? 'current' : ''}` },
          h('button', { type: 'button', class: 'session-open', 'aria-current': current ? 'true' : false, onclick: () => this.switchTo(session.id) }, h('span', { class: 'session-title' }, session.title || 'Untitled session'), h('span', { class: 'session-sub' }, relativeTime(session.updated_at))),
          iconButton('chevron', 'Session actions', () => this.command(`/session menu ${session.id}`), 'session-menu'),
        ),
      );
    }
  }

  // command runs a controlplane command line and shows what it answers.
  async command(line, { quiet = false } = {}) {
    this.shell.classList.remove('sidebar-open');
    try {
      this.showResult(await request('POST', '/v1/commands', { client: CLIENT, external_key: KEY, line }), quiet);
    } catch (err) {
      if (!this.screens.error(err.message)) this.toast(err.message, 'error');
    }
  }

  async answer(submit, answer) {
    try {
      this.showResult(await request('POST', '/v1/commands', { client: CLIENT, external_key: KEY, submit, answer }), false);
    } catch (err) {
      if (!this.screens.error(err.message)) this.toast(err.message, 'error');
    }
  }

  showResult(result, quiet) {
    const screen = result.screen;
    if (screen?.kind === 'text') {
      // A short answer to an action that changed the session closes the
      // screen; other text stays readable in it.
      const text = screen.text.text;
      const long = text.length > 160 || text.includes('\n');
      if (long || (this.screens.isOpen && !result.reload_snapshot)) this.screens.show(screen);
      else {
        this.screens.close();
        if (!quiet) this.toast(text);
      }
    } else if (screen) {
      this.screens.show(screen);
    } else {
      this.screens.close();
    }
    if (result.reload_snapshot) this.connect();
  }

  async send() {
    const text = this.input.value.trim();
    if (!text && !this.attachments.length) return;
    if (!this.attachments.length && text.startsWith('/')) {
      const busy = /^\/(queue|steer)(\s+([\s\S]*))?$/i.exec(text);
      const mode = /^\/busy\s+(queue|steer|interrupt)\s*$/i.exec(text);
      if (mode) {
        this.busyMode = this.modeSelect.value = mode[1].toLowerCase();
        this.toast(`While a run works: ${this.busyMode}`);
      } else if (busy) {
        if (busy[3]?.trim()) await this.post(busy[3].trim(), [], busy[1].toLowerCase());
      } else {
        this.command(text);
      }
      this.clearInput();
      return;
    }
    if (!this.model) {
      this.toast('Pick or create a session first.', 'error');
      return;
    }
    this.sendButton.disabled = true;
    try {
      const parts = await this.uploadAttachments(text);
      await this.post(text, parts, this.model.busy ? this.busyMode : undefined);
      this.transcript.follow = true;
      this.clearInput();
      this.attachments = [];
      this.renderAttachments();
    } catch (err) {
      this.toast(err.message, 'error');
    } finally {
      this.sendButton.disabled = false;
    }
  }

  async post(text, parts, busyMode) {
    const body = { client: CLIENT, external_key: KEY, session_id: this.model.sessionId, text };
    if (parts.length) body.parts = parts;
    if (busyMode) body.busy_mode = busyMode;
    const result = await request('POST', '/v1/messages', body);
    if (result.status === 'queued') this.toast('Queued for the next turn');
    else if (result.status === 'steered') this.toast('Steer sent to the run');
    else if (result.status === 'interrupting') this.toast('Interrupting the run');
  }

  async uploadAttachments(text) {
    if (!this.attachments.length) return [];
    const parts = text ? [{ kind: 'text', text: { text } }] : [];
    for (const file of this.attachments) {
      const image = /^image\/(png|jpeg|gif|webp)$/.test(file.type);
      const kind = image ? 'images' : 'files';
      const name = file.name.replace(/[^\w.-]+/g, '_').slice(-120) || 'file';
      const { file: entry } = await request('POST', '/v1/modules/storage/temp', {
        path: `web/${kind}/${Date.now()}-${name}`,
        content_base64: await base64(file),
        title: file.name,
        tags: ['web', 'temporary', image ? 'image' : 'file'],
        mime_type: file.type || 'application/octet-stream',
      });
      const ref = { mime_type: entry.mime_type, name: entry.title || file.name, storage_path: entry.path, temporary: true, size: entry.size };
      parts.push(image ? { kind: 'image', image: ref } : { kind: 'file', file: ref });
    }
    return parts;
  }

  addFiles(files) {
    for (const file of files) {
      if (file.size > MAX_ATTACHMENT) this.toast(`${file.name} is over 25 MB.`, 'error');
      else this.attachments.push(file);
    }
    this.fileInput.value = '';
    this.renderAttachments();
  }

  renderAttachments() {
    this.attachEl.hidden = !this.attachments.length;
    clear(this.attachEl).append(
      ...this.attachments.map((file, i) =>
        h('span', { class: 'chip' }, icon(file.type.startsWith('image/') ? 'image' : 'file'), file.name, iconButton('close', `Remove ${file.name}`, () => {
          this.attachments.splice(i, 1);
          this.renderAttachments();
        }, 'small')),
      ),
    );
  }

  paste(e) {
    const files = [...(e.clipboardData?.files || [])];
    if (files.length) {
      e.preventDefault();
      this.addFiles(files);
    }
  }

  drop(e) {
    e.preventDefault();
    this.addFiles([...(e.dataTransfer?.files || [])]);
  }

  async cancelRun() {
    const run = this.model?.run;
    if (!run || !this.model.busy) return;
    try {
      await request('POST', `/v1/runs/${encodeURIComponent(run.id)}/cancel`);
    } catch (err) {
      this.toast(err.message, 'error');
    }
  }

  clearInput() {
    this.input.value = '';
    this.inputChanged();
  }

  inputChanged() {
    this.input.style.height = 'auto';
    if (this.input.value) this.input.style.height = `${Math.min(this.input.scrollHeight, 240)}px`;
    const value = this.input.value;
    const matches = /^\/\S*$/.test(value) ? this.commands.filter((c) => c.command.startsWith(value.toLowerCase())) : [];
    this.suggestions = matches;
    this.suggestAt = 0;
    this.renderSuggestions();
  }

  renderSuggestions() {
    const matches = this.suggestions || [];
    this.suggestEl.hidden = !matches.length;
    clear(this.suggestEl).append(
      ...matches.map((c, i) => h('button', { type: 'button', class: `item ${i === this.suggestAt ? 'active' : ''}`, role: 'option', onmousedown: (e) => e.preventDefault(), onclick: () => this.pickSuggestion(i) }, h('span', { class: 'item-title' }, c.command), h('span', { class: 'item-info' }, c.title))),
    );
  }

  pickSuggestion(i) {
    const command = this.suggestions[i]?.command;
    this.suggestions = [];
    this.renderSuggestions();
    if (command) {
      this.clearInput();
      this.command(command);
    }
  }

  inputKey(e) {
    const open = this.suggestions?.length;
    if (open && (e.key === 'ArrowDown' || e.key === 'ArrowUp')) {
      e.preventDefault();
      this.suggestAt = (this.suggestAt + (e.key === 'ArrowDown' ? 1 : open - 1)) % open;
      this.renderSuggestions();
    } else if (open && e.key === 'Tab') {
      e.preventDefault();
      this.input.value = `${this.suggestions[this.suggestAt].command} `;
      this.inputChanged();
    } else if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) {
      e.preventDefault();
      if (open && this.input.value !== this.suggestions[this.suggestAt].command) this.pickSuggestion(this.suggestAt);
      else this.send();
    } else if (e.key === 'Escape' && open) {
      e.preventDefault();
      this.suggestions = [];
      this.renderSuggestions();
    }
  }

  key(e) {
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') {
      e.preventDefault();
      this.command('/help');
    } else if (e.key === 'Escape' && !this.screens.isOpen && !e.defaultPrevented) {
      if (this.shell.classList.contains('sidebar-open') || this.shell.classList.contains('panel-open')) this.shell.classList.remove('sidebar-open', 'panel-open');
      else if (this.model?.busy) this.cancelRun();
    } else if (e.key === '/' && document.activeElement === document.body) {
      e.preventDefault();
      this.input.focus();
      this.input.value = '/';
      this.inputChanged();
    }
  }

  toggleSidebar() {
    this.shell.classList.remove('panel-open');
    this.shell.classList.toggle('sidebar-open');
  }

  // togglePanel opens the panel over the chat on narrow screens and shows or
  // hides the column beside it on wide ones.
  togglePanel() {
    this.shell.classList.remove('sidebar-open');
    if (NARROW.matches) this.shell.classList.toggle('panel-open');
    else this.shell.classList.toggle('panel-hidden');
  }

  tab(name) {
    this.todoEl.hidden = name !== 'todo';
    this.tasksEl.hidden = name !== 'tasks';
    this.todoTab.classList.toggle('active', name === 'todo');
    this.tasksTab.classList.toggle('active', name === 'tasks');
  }

  toggleTheme() {
    const theme = cycleTheme();
    this.themeButton.replaceWith((this.themeButton = iconButton(THEME_ICON[theme], `Theme: ${theme}`, () => this.toggleTheme())));
  }

  toast(text, kind = 'info') {
    const el = h('div', { class: `toast ${kind}`, role: kind === 'error' ? 'alert' : 'status' }, text);
    this.toasts.append(el);
    setTimeout(() => el.remove(), kind === 'error' ? 8000 : 4000);
  }
}

function base64(file) {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(String(reader.result).replace(/^data:[^,]*,/, ''));
    reader.onerror = () => reject(reader.error);
    reader.readAsDataURL(file);
  });
}

function relativeTime(value) {
  const then = Date.parse(value);
  if (!then) return '';
  const minutes = Math.round((Date.now() - then) / 60000);
  if (minutes < 1) return 'now';
  if (minutes < 60) return `${minutes} min ago`;
  const hours = Math.round(minutes / 60);
  if (hours < 24) return `${hours} h ago`;
  return new Date(then).toLocaleDateString();
}
