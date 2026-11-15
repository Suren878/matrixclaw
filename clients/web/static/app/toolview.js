// Tool call presentation from POST /v1/toolview (internal/toolview): title,
// main parameter, secondary ones and a file change as diff hunks. Views are
// cached by call; asks are batched.

import { request } from './api.js';

const views = new Map();
const waiting = new Map();
let timer = 0;
let onReady = () => {};

export function onToolViews(callback) {
  onReady = callback;
}

function key(name, input, metadata) {
  return `${name}\u0000${input}\u0000${metadata ? JSON.stringify(metadata) : ''}`;
}

// toolView is the view of a call, or null until it arrives; asking again for
// a missing one is free.
export function toolView(name, input, metadata) {
  const k = key(name, input, metadata);
  if (views.has(k)) return views.get(k);
  if (!waiting.has(k)) {
    waiting.set(k, { name, input: input || '', metadata: metadata ?? undefined });
    if (!timer) timer = setTimeout(flush, 30);
  }
  return null;
}

async function flush() {
  timer = 0;
  const batch = [...waiting.entries()].slice(0, 64);
  if (!batch.length) return;
  try {
    const response = await request('POST', '/v1/toolview', { calls: batch.map(([, call]) => call) });
    batch.forEach(([k], i) => views.set(k, response.calls[i]));
  } catch {
    batch.forEach(([k]) => views.set(k, false));
  }
  batch.forEach(([k]) => waiting.delete(k));
  if (waiting.size) timer = setTimeout(flush, 0);
  onReady();
}
