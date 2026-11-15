// Boot: theme, sign-in with the API token, then the app.

import { checkToken, clearToken, loadToken, saveToken, useToken } from './api.js';
import { App } from './app.js';
import { h } from './dom.js';
import { applyTheme } from './theme.js';

applyTheme();
const root = document.getElementById('app');
let app = null;

function signOut(message) {
  clearToken();
  useToken(null, () => {});
  app?.stop();
  app = null;
  showSignIn(message);
}

function showSignIn(message) {
  const token = h('input', { type: 'password', id: 'token', name: 'token', autocomplete: 'current-password', required: true, autofocus: true, spellcheck: 'false' });
  const remember = h('input', { type: 'checkbox', id: 'remember' });
  const error = h('div', { class: 'screen-error', role: 'alert', hidden: !message }, message || '');
  const submit = h('button', { type: 'submit', class: 'primary' }, 'Sign in');
  const form = h(
    'form',
    {
      class: 'signin',
      onsubmit: async (e) => {
        e.preventDefault();
        const value = token.value.trim();
        if (!value) return;
        submit.disabled = true;
        error.hidden = true;
        try {
          if (!(await checkToken(value))) throw new Error('The daemon refused this token.');
          saveToken(value, remember.checked);
          token.value = '';
          start(value);
        } catch (err) {
          error.textContent = err.message;
          error.hidden = false;
        } finally {
          submit.disabled = false;
        }
      },
    },
    h('div', { class: 'brand' }, h('span', { class: 'brand-mark' }), 'MatrixClaw'),
    h('label', { for: 'token' }, 'API token'),
    token,
    h('div', { class: 'muted hint' }, 'The daemon’s token: daemon.api_token in setup.json, or MATRIXCLAW_API_TOKEN.'),
    h('label', { class: 'check' }, remember, 'Remember on this browser'),
    error,
    submit,
  );
  root.replaceChildren(h('div', { class: 'signin-page' }, form));
  token.focus();
}

function start(token) {
  useToken(token, () => signOut('Signed out: the daemon refused the token.'));
  root.replaceChildren();
  app = new App(root, () => signOut());
  app.start();
}

const token = loadToken();
if (token) start(token);
else showSignIn();
