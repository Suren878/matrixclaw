// Markdown for model replies, built as DOM nodes: every piece of text is a
// text node, links keep only http(s) and mailto targets, and no HTML in the
// source is ever interpreted.

import { h } from './dom.js';

const FENCE = /^(\s{0,3})(`{3,}|~{3,})\s*([\w+#.-]*)/;
const HEADING = /^\s{0,3}(#{1,6})\s+(.*?)\s*#*\s*$/;
const RULE = /^\s{0,3}([-*_])(\s*\1){2,}\s*$/;
const BULLET = /^(\s*)([-*+])\s+(.*)$/;
const ORDERED = /^(\s*)(\d{1,9})[.)]\s+(.*)$/;
const QUOTE = /^\s{0,3}>\s?(.*)$/;
const TABLE_RULE = /^\s*\|?\s*:?-{2,}:?\s*(\|\s*:?-{2,}:?\s*)*\|?\s*$/;

export function renderMarkdown(source) {
  const root = h('div', { class: 'markdown' });
  blocks(String(source || '').replace(/\r\n?/g, '\n').split('\n'), root);
  return root;
}

function blocks(lines, parent) {
  let i = 0;
  while (i < lines.length) {
    const line = lines[i];
    if (!line.trim()) {
      i++;
      continue;
    }
    const fence = FENCE.exec(line);
    if (fence) {
      const marker = fence[2];
      const body = [];
      i++;
      while (i < lines.length && !lines[i].trimStart().startsWith(marker)) body.push(lines[i++]);
      i++;
      parent.append(codeBlock(body.join('\n'), fence[3]));
      continue;
    }
    const heading = HEADING.exec(line);
    if (heading) {
      parent.append(h(`h${Math.min(6, heading[1].length + 2)}`, null, inline(heading[2])));
      i++;
      continue;
    }
    if (RULE.test(line)) {
      parent.append(h('hr'));
      i++;
      continue;
    }
    if (QUOTE.test(line)) {
      const body = [];
      while (i < lines.length && QUOTE.test(lines[i])) body.push(QUOTE.exec(lines[i++])[1]);
      const quote = h('blockquote');
      blocks(body, quote);
      parent.append(quote);
      continue;
    }
    if (BULLET.test(line) || ORDERED.test(line)) {
      i = list(lines, i, parent);
      continue;
    }
    if (line.includes('|') && i + 1 < lines.length && TABLE_RULE.test(lines[i + 1]) && lines[i + 1].includes('-')) {
      i = table(lines, i, parent);
      continue;
    }
    const para = [];
    while (i < lines.length && lines[i].trim() && !startsBlock(lines, i)) para.push(lines[i++]);
    if (!para.length) para.push(lines[i++]);
    const p = h('p');
    para.forEach((text, n) => {
      if (n) p.append(h('br'));
      p.append(inline(text.trim()));
    });
    parent.append(p);
  }
}

function startsBlock(lines, i) {
  const line = lines[i];
  return FENCE.test(line) || HEADING.test(line) || RULE.test(line) || QUOTE.test(line) || BULLET.test(line) || ORDERED.test(line);
}

function list(lines, i, parent) {
  const ordered = !BULLET.test(lines[i]);
  const pattern = ordered ? ORDERED : BULLET;
  const indent = leading(lines[i]);
  const el = h(ordered ? 'ol' : 'ul');
  const first = pattern.exec(lines[i])[2];
  if (ordered && first !== '1') el.start = Number(first);
  while (i < lines.length) {
    const match = pattern.exec(lines[i]);
    if (!match || leading(lines[i]) !== indent) break;
    const body = [match[3]];
    i++;
    while (i < lines.length) {
      const line = lines[i];
      if (!line.trim()) {
        // A blank line stays in the item only before a line indented under it.
        if (i + 1 < lines.length && lines[i + 1].trim() && leading(lines[i + 1]) > indent) {
          body.push('');
          i++;
          continue;
        }
        break;
      }
      if (leading(line) > indent) body.push(line.slice(Math.min(leading(line), indent + 2)));
      else if (startsBlock(lines, i)) break;
      else body.push(line.trim());
      i++;
    }
    const item = h('li');
    if (body.length === 1) item.append(inline(body[0]));
    else blocks(body, item);
    el.append(item);
    if (i + 1 < lines.length && !lines[i].trim() && pattern.test(lines[i + 1]) && leading(lines[i + 1]) === indent) i++;
  }
  parent.append(el);
  return i;
}

function leading(line) {
  return line.length - line.trimStart().length;
}

function table(lines, i, parent) {
  const cells = (line) => line.trim().replace(/^\|/, '').replace(/\|$/, '').split('|').map((c) => c.trim());
  const head = cells(lines[i]);
  const el = h('table', null, h('thead', null, h('tr', null, head.map((c) => h('th', null, inline(c))))));
  const body = h('tbody');
  i += 2;
  while (i < lines.length && lines[i].includes('|') && lines[i].trim()) body.append(h('tr', null, cells(lines[i++]).map((c) => h('td', null, inline(c)))));
  el.append(body);
  parent.append(h('div', { class: 'table-wrap' }, el));
  return i;
}

function codeBlock(text, lang) {
  const code = h('code', null, text);
  if (lang) code.dataset.lang = lang;
  return h('pre', { class: 'code' }, code);
}

const INLINE = new RegExp(
  [
    '(`+)([^`]|[^`][\\s\\S]*?[^`])\\1(?!`)', // 1,2 code span
    '\\*\\*(?=\\S)([\\s\\S]*?\\S)\\*\\*', // 3 bold
    '(?<![\\w])__(?=\\S)([\\s\\S]*?\\S)__(?![\\w])', // 4 bold
    '~~(?=\\S)([\\s\\S]*?\\S)~~', // 5 strike
    '\\*(?=[^\\s*])([\\s\\S]*?[^\\s*])\\*', // 6 italic
    '(?<![\\w])_(?=[^\\s_])([\\s\\S]*?[^\\s_])_(?![\\w])', // 7 italic
    '\\[([^\\]]+)\\]\\(\\s*<?([^\\s)>]+)>?(?:\\s+"[^"]*")?\\s*\\)', // 8,9 link
    '<((?:https?|mailto):[^\\s>]+)>', // 10 autolink
    '((?:https?:\\/\\/)[^\\s<]*[^\\s<.,:;"\')\\]!?])', // 11 bare URL
  ].join('|'),
  'g',
);

function inline(text) {
  const out = document.createDocumentFragment();
  let last = 0;
  // matchAll works on a copy of the pattern, so the nested calls below
  // cannot move this loop's position.
  for (const m of text.matchAll(INLINE)) {
    if (m.index > last) out.append(text.slice(last, m.index));
    last = m.index + m[0].length;
    if (m[2] !== undefined) out.append(h('code', null, m[2].replace(/^ (.*) $/, '$1')));
    else if (m[3] !== undefined || m[4] !== undefined) out.append(h('strong', null, inline(m[3] ?? m[4])));
    else if (m[5] !== undefined) out.append(h('del', null, inline(m[5])));
    else if (m[6] !== undefined || m[7] !== undefined) out.append(h('em', null, inline(m[6] ?? m[7])));
    else if (m[8] !== undefined) out.append(link(m[9], inline(m[8]), m[0]));
    else out.append(link(m[10] ?? m[11], m[10] ?? m[11], m[0]));
  }
  if (last < text.length) out.append(text.slice(last));
  return out;
}

// link is an anchor to href when it is a safe absolute URL, else the source text.
function link(href, content, source) {
  let url;
  try {
    url = new URL(href);
  } catch {
    return source;
  }
  if (!['http:', 'https:', 'mailto:'].includes(url.protocol)) return source;
  return h('a', { href: url.href, target: '_blank', rel: 'noopener noreferrer nofollow' }, content);
}
