// Controlplane screens (internal/controlplane: text, picker, form, prompt,
// confirm, info) in one dialog. Every action is a command the daemon runs;
// a prompt's answer goes back with its submit command, never in a line.

import { h, icon, iconButton } from './dom.js';

export class Screens {
  // run(line) and answer(submit, value) send to POST /v1/commands.
  constructor(run, answer) {
    this.run = run;
    this.answer = answer;
    this.dialog = h('dialog', { class: 'screen', 'aria-modal': 'true', oncancel: (e) => this.dismiss(e) });
    document.body.append(this.dialog);
    this.closeCommand = '';
  }

  get isOpen() {
    return this.dialog.open;
  }

  close() {
    this.closeCommand = '';
    if (this.dialog.open) this.dialog.close();
  }

  // dismiss closes the screen, running its close command when it has one.
  dismiss(event) {
    event?.preventDefault();
    const command = this.closeCommand;
    this.close();
    if (command) this.run(command, { quiet: true });
  }

  show(screen) {
    const kind = screen.kind;
    const data = screen[kind];
    const view = { text: textView, picker: pickerView, form: formView, prompt: promptView, confirm: confirmView, info: infoView }[kind];
    if (!view) return;
    this.closeCommand = '';
    const content = view.call(this, data);
    this.dialog.replaceChildren(content);
    if (!this.dialog.open) this.dialog.showModal();
    (content.querySelector('[autofocus]') || content.querySelector('input, textarea, button.item:not([disabled]), button.primary'))?.focus();
  }

  error(message) {
    if (!this.dialog.open) return false;
    let line = this.dialog.querySelector('.screen-error');
    if (!line) {
      line = h('div', { class: 'screen-error', role: 'alert' });
      this.dialog.querySelector('.screen-body')?.prepend(line);
    }
    line.textContent = message;
    return true;
  }

  frame(title, body, footer, back) {
    return h(
      'div',
      { class: 'screen-frame' },
      h('header', null, back ? iconButton('back', 'Back', () => this.run(back)) : null, h('h2', null, title || 'MatrixClaw'), iconButton('close', 'Close', () => this.dismiss())),
      h('div', { class: 'screen-body' }, body),
      footer ? h('footer', null, footer) : null,
    );
  }
}

function textView(data) {
  return this.frame('', h('div', { class: 'plain' }, data.text), h('button', { type: 'button', class: 'primary', onclick: () => this.close() }, 'Close'));
}

function infoView(data) {
  this.closeCommand = data.close_command || '';
  const rows = (data.rows || []).map((row) => h('div', { class: 'info-row' }, h('span', { class: 'label' }, row.label), h('span', { class: 'value' }, row.value)));
  return this.frame(data.title, [data.text ? h('div', { class: 'plain' }, data.text) : null, rows.length ? h('div', { class: 'info-rows' }, rows) : null], h('button', { type: 'button', class: 'primary', onclick: () => this.dismiss() }, 'Close'));
}

function pickerView(data) {
  this.closeCommand = data.close || '';
  const items = data.items || [];
  const list = h('div', { class: 'picker', role: 'listbox' });
  const buttons = items.map((item) => {
    const button = h(
      'button',
      {
        type: 'button',
        class: `item ${item.role || ''} ${item.selected ? 'selected' : ''}`.trim(),
        role: 'option',
        'aria-selected': item.selected ? 'true' : 'false',
        disabled: !item.command || item.disabled,
        onclick: () => this.run(item.command),
        dataset: { search: `${item.title} ${item.info || ''} ${item.search || ''}`.toLowerCase() },
      },
      h('span', { class: 'mark' }, item.selected ? icon('check') : null),
      h('span', { class: 'item-title' }, item.title),
      item.info ? h('span', { class: 'item-info' }, item.info) : null,
    );
    if (item.focused) button.autofocus = true;
    return button;
  });
  list.append(...buttons);
  const body = [];
  if (data.meta) body.push(h('div', { class: 'muted meta' }, data.meta));
  if (items.length > 7) {
    const filter = h('input', {
      type: 'search',
      class: 'filter',
      placeholder: 'Filter',
      'aria-label': 'Filter',
      autofocus: true,
      oninput: () => {
        const words = filter.value.toLowerCase().split(/\s+/).filter(Boolean);
        for (const button of buttons) button.hidden = !words.every((w) => button.dataset.search.includes(w));
      },
      onkeydown: (e) => {
        if (e.key === 'ArrowDown') {
          e.preventDefault();
          buttons.find((b) => !b.hidden && !b.disabled)?.focus();
        } else if (e.key === 'Enter') {
          e.preventDefault();
          buttons.find((b) => !b.hidden && !b.disabled)?.click();
        }
      },
    });
    body.push(filter);
  }
  list.addEventListener('keydown', (e) => {
    if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return;
    e.preventDefault();
    const enabled = buttons.filter((b) => !b.hidden && !b.disabled);
    const at = enabled.indexOf(document.activeElement);
    enabled[(at + (e.key === 'ArrowDown' ? 1 : enabled.length - 1)) % enabled.length]?.focus();
  });
  body.push(list);
  return this.frame(data.title, body, null, data.back);
}

function formView(data) {
  this.closeCommand = data.cancel_command || '';
  const fields = (data.fields || []).map((field) =>
    h(
      'div',
      { class: 'form-field' },
      h('span', { class: 'label' }, field.label || field.id),
      h('span', { class: 'value' }, field.value || '-'),
      field.edit_command ? h('button', { type: 'button', class: 'ghost', onclick: () => this.run(field.edit_command) }, 'Edit') : null,
    ),
  );
  const footer = [
    h('button', { type: 'button', class: 'ghost', onclick: () => this.dismiss() }, data.cancel_label || 'Close'),
    data.submit_command ? h('button', { type: 'button', class: 'primary', onclick: () => this.run(data.submit_command) }, data.submit_label || 'Save') : null,
  ];
  return this.frame(data.title, [data.error ? h('div', { class: 'screen-error', role: 'alert' }, data.error) : null, h('div', { class: 'form-fields' }, fields)], footer);
}

function promptView(data) {
  this.closeCommand = data.cancel_command || '';
  const input = data.multiline
    ? h('textarea', { rows: 12, value: data.value || '', placeholder: data.placeholder || '', autofocus: true, spellcheck: 'false' })
    : h('input', { type: data.sensitive ? 'password' : 'text', value: data.value || '', placeholder: data.placeholder || '', autofocus: true, autocomplete: 'off', spellcheck: 'false' });
  const submit = () => {
    const value = input.value;
    if (data.sensitive) input.value = '';
    this.answer(data.submit, value);
  };
  input.addEventListener('keydown', (e) => {
    if (e.key === 'Enter' && (!data.multiline || e.ctrlKey || e.metaKey)) {
      e.preventDefault();
      submit();
    }
  });
  const footer = [h('button', { type: 'button', class: 'ghost', onclick: () => this.dismiss() }, 'Cancel'), h('button', { type: 'button', class: 'primary', onclick: submit }, 'OK')];
  return this.frame(data.title, [input, data.multiline ? h('div', { class: 'muted hint' }, 'Ctrl+Enter to submit') : null], footer);
}

function confirmView(data) {
  this.closeCommand = data.cancel_command || '';
  const footer = [
    h('button', { type: 'button', class: data.cancel_danger ? 'danger' : 'ghost', onclick: () => this.dismiss() }, data.cancel_label || 'Cancel'),
    h('button', { type: 'button', class: data.confirm_danger ? 'danger' : 'primary', autofocus: !data.confirm_danger, onclick: () => this.run(data.confirm_command) }, data.confirm_label || 'Confirm'),
  ];
  return this.frame(data.title, h('div', { class: 'plain' }, data.message), footer);
}
