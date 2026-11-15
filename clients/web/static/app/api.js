// The daemon API: the token, JSON requests and the event stream. The token
// lives in sessionStorage (this tab, until it closes), or in localStorage when
// the user asks to be remembered; it is sent only in the Authorization header.

const TOKEN = 'matrixclaw.token';
const CLIENT_KEY = 'matrixclaw.client';

export const CLIENT = 'web';

function storage(kind) {
  try {
    return window[kind];
  } catch {
    return null;
  }
}

export function loadToken() {
  return storage('sessionStorage')?.getItem(TOKEN) ?? storage('localStorage')?.getItem(TOKEN) ?? null;
}

export function saveToken(token, remember) {
  clearToken();
  storage(remember ? 'localStorage' : 'sessionStorage')?.setItem(TOKEN, token);
}

export function clearToken() {
  storage('sessionStorage')?.removeItem(TOKEN);
  storage('localStorage')?.removeItem(TOKEN);
}

// externalKey names this browser's binding: the session it shows.
export function externalKey() {
  const local = storage('localStorage');
  let key = local?.getItem(CLIENT_KEY);
  if (!key) {
    const bytes = crypto.getRandomValues(new Uint8Array(8));
    key = `browser-${Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('')}`;
    local?.setItem(CLIENT_KEY, key);
  }
  return key;
}

class APIError extends Error {
  constructor(status, message) {
    super(message);
    this.status = status;
  }
}

let token = null;
let onUnauthorized = () => {};

export function useToken(value, unauthorized) {
  token = value;
  onUnauthorized = unauthorized;
}

function headers(extra) {
  const out = { Accept: 'application/json', ...extra };
  if (token) out.Authorization = `Bearer ${token}`;
  return out;
}

export async function request(method, path, body, { signal } = {}) {
  const init = { method, headers: headers(), signal, credentials: 'omit', cache: 'no-store' };
  if (body !== undefined) {
    init.headers['Content-Type'] = 'application/json';
    init.body = JSON.stringify(body);
  }
  const response = await fetch(path, init);
  if (response.status === 401) onUnauthorized();
  const text = await response.text();
  let data = null;
  if (text) {
    try {
      data = JSON.parse(text);
    } catch {
      data = null;
    }
  }
  if (!response.ok) throw new APIError(response.status, data?.error || `${response.status} ${response.statusText}`);
  return data;
}

// checkToken reports whether the daemon takes value as its API token.
export async function checkToken(value) {
  const response = await fetch('/v1/sessions', { headers: { Accept: 'application/json', Authorization: `Bearer ${value}` }, credentials: 'omit', cache: 'no-store' });
  if (response.status === 401) return false;
  if (!response.ok) throw new APIError(response.status, `${response.status} ${response.statusText}`);
  return true;
}

// openEvents opens GET /v1/events with fetch, since EventSource cannot send
// the Authorization header. It returns once the stream is open; onEvent gets
// each event ({type, id, data}), and closed resolves when the stream ends.
export async function openEvents(path, onEvent, signal) {
  const response = await fetch(path, { headers: headers({ Accept: 'text/event-stream' }), signal, credentials: 'omit', cache: 'no-store' });
  if (response.status === 401) onUnauthorized();
  if (!response.ok || !response.body) throw new APIError(response.status, `event stream: ${response.status}`);
  const reader = response.body.pipeThrough(new TextDecoderStream()).getReader();
  const parser = new SSEParser(onEvent);
  const closed = (async () => {
    try {
      for (;;) {
        const { value, done } = await reader.read();
        if (done) break;
        parser.push(value);
      }
    } catch (err) {
      if (err.name !== 'AbortError') throw err;
    }
  })();
  return { closed };
}

// SSEParser splits a text/event-stream into events as the EventSource spec
// does: fields up to a blank line, comments skipped, data lines joined.
class SSEParser {
  constructor(onEvent) {
    this.onEvent = onEvent;
    this.buffer = '';
    this.reset();
  }

  reset() {
    this.type = '';
    this.id = '';
    this.data = [];
  }

  push(chunk) {
    this.buffer += chunk;
    for (;;) {
      const match = /\r\n|\r|\n/.exec(this.buffer);
      if (!match) return;
      // A lone \r at the end may be the first half of \r\n.
      if (match[0] === '\r' && match.index === this.buffer.length - 1) return;
      const line = this.buffer.slice(0, match.index);
      this.buffer = this.buffer.slice(match.index + match[0].length);
      this.line(line);
    }
  }

  line(line) {
    if (line === '') {
      if (this.data.length) this.onEvent({ type: this.type || 'message', id: this.id, data: this.data.join('\n') });
      this.reset();
      return;
    }
    if (line.startsWith(':')) return;
    const colon = line.indexOf(':');
    const field = colon < 0 ? line : line.slice(0, colon);
    let value = colon < 0 ? '' : line.slice(colon + 1);
    if (value.startsWith(' ')) value = value.slice(1);
    if (field === 'event') this.type = value;
    else if (field === 'data') this.data.push(value);
    else if (field === 'id') this.id = value;
  }
}
