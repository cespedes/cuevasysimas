// The free texts of a place (its description, its technical sheet and how to get there) are written with the little
// formatting that the pages of the places use everywhere (the same rules as the server's richtext.go and the intranet's
// rich-text.js). It is not Markdown: only what is listed exists, and anything else stays as typed, with its line breaks.
//
//   # Title, ## Title, ### Title   headings
//   **bold**, *italic*             emphasis (it can contain links, but not other emphasis)
//   [text](https://…)              a link; a bare http(s) address is a link too
//   - item  or  * item             a bulleted list
//   ---                            a horizontal rule
//
// The text is parsed into a plain tree, and only the tree is turned into nodes by `renderRichText`, with `textContent`
// and `createElement`: nothing that a person typed is ever markup, and a link is made only of an address that `safeHref`
// accepts.

// In order: [text](address), a bare http(s) address, **bold**, *italic*. The emphasis may not start or end with a
// space, so "5 * 3 * 2" is arithmetic and not italics.
const INLINE =
  /\[([^\]\n]+)\]\(([^)\s]+)\)|(https?:\/\/[^\s<>]+)|\*\*([^*\s](?:[^*\n]*[^*\s])?)\*\*|\*([^*\s](?:[^*\n]*[^*\s])?)\*/g;
const HEADING = /^(#{1,3})\s+(.+)$/;
const ITEM = /^[-*]\s+(.+)$/;
const RULE = /^-{3,}$/;
const SCHEME = /^([a-z][a-z0-9+.-]*):/i;

// The address of a link as it can be put in an href, or '' if it must not be one: only http, https and mailto, and
// nothing with a space or a control character (browsers ignore tabs and line breaks inside an address, so
// "java<tab>script:" would be a javascript: one).
function safeHref(raw) {
  const href = String(raw ?? '').trim();
  if (!href) return '';
  for (const ch of href) {
    const c = ch.codePointAt(0);
    if (
      c <= 0x20 ||
      c === 0x7f ||
      c === 0xa0 ||
      (c >= 0x2000 && c <= 0x200f) ||
      c === 0x2028 ||
      c === 0x2029 ||
      c === 0x3000
    ) {
      return '';
    }
  }
  const m = SCHEME.exec(href);
  if (!m) return '';
  return ['http', 'https', 'mailto'].includes(m[1].toLowerCase()) ? href : '';
}

// The punctuation that ends a sentence, and a closing parenthesis that has no opening one in it, do not belong to a bare
// address.
function trimAddress(address) {
  let end = address.length;
  while (end > 0) {
    const last = address[end - 1];
    const part = address.slice(0, end);
    const opens = part.split('(').length - 1;
    const closes = part.split(')').length - 1;
    if (`.,;:!?'"`.includes(last) || (last === ')' && closes > opens)) end--;
    else break;
  }
  return address.slice(0, end);
}

// A line as a list of nodes: { text }, { link, href }, { strong } or { em }, the last three with children. `links` says
// whether a link may be made here (not inside the text of another one).
function parseInline(text, links = true) {
  const out = [];
  let last = 0;
  const push = (t) => {
    if (t) out.push({ text: t });
  };
  for (const m of text.matchAll(INLINE)) {
    push(text.slice(last, m.index));
    const whole = m[0];
    if (m[1] !== undefined) {
      const href = safeHref(m[2]);
      if (links && href) out.push({ link: parseInline(m[1], false), href });
      else push(whole);
    } else if (m[3] !== undefined) {
      const address = trimAddress(m[3]);
      const href = safeHref(address);
      if (links && href) out.push({ link: [{ text: address }], href });
      else push(address);
      push(m[3].slice(address.length));
    } else if (m[4] !== undefined) {
      out.push({ strong: parseInline(m[4], links) });
    } else {
      out.push({ em: parseInline(m[5], links) });
    }
    last = m.index + whole.length;
  }
  push(text.slice(last));
  return out;
}

// The text as blocks: { p: [lines] } (the lines of a stretch of plain text stay as they are, each a list of inline
// nodes), { h: level 3 to 5, inline }, { ul: [inline, …] } and { hr: true }. A blank line, a heading, a list or a
// rule ends a stretch.
function parseRichText(source) {
  const lines = String(source ?? '')
    .replace(/\r\n?/g, '\n')
    .split('\n');
  const blocks = [];
  let text = [];
  let items = null;
  const flushText = () => {
    if (text.length) blocks.push({ p: text.map((l) => parseInline(l)) });
    text = [];
  };
  const flushList = () => {
    if (items) blocks.push({ ul: items });
    items = null;
  };
  for (const raw of lines) {
    const line = raw.replace(/[ \t]+$/, '');
    const trimmed = line.trim();
    const heading = HEADING.exec(line);
    const item = ITEM.exec(line);
    if (trimmed === '') {
      flushText();
      flushList();
    } else if (RULE.test(trimmed)) {
      flushText();
      flushList();
      blocks.push({ hr: true });
    } else if (heading) {
      flushText();
      flushList();
      blocks.push({ h: heading[1].length + 2, inline: parseInline(heading[2]) });
    } else if (item) {
      flushText();
      items = items || [];
      items.push(parseInline(item[1]));
    } else {
      flushList();
      text.push(line);
    }
  }
  flushText();
  flushList();
  return blocks;
}

function inlineNodes(list) {
  return list.map((n) => {
    if (n.text !== undefined) return document.createTextNode(n.text);
    const tag = n.link ? 'a' : n.strong ? 'strong' : 'em';
    const el = document.createElement(tag);
    if (n.link) {
      el.href = n.href;
      el.target = '_blank';
      el.rel = 'noopener noreferrer nofollow ugc';
    }
    el.append(...inlineNodes(n.link || n.strong || n.em));
    return el;
  });
}

// The nodes of a text, to put in the page.
function renderRichText(source) {
  const box = document.createElement('div');
  box.className = 'rich-text';
  for (const b of parseRichText(source)) {
    let el;
    if (b.hr) {
      el = document.createElement('hr');
    } else if (b.h) {
      el = document.createElement(`h${b.h}`);
      el.append(...inlineNodes(b.inline));
    } else if (b.ul) {
      el = document.createElement('ul');
      for (const item of b.ul) {
        const li = document.createElement('li');
        li.append(...inlineNodes(item));
        el.append(li);
      }
    } else {
      el = document.createElement('p');
      el.className = 'multiline';
      b.p.forEach((line, i) => {
        if (i) el.append(document.createTextNode('\n'));
        el.append(...inlineNodes(line));
      });
    }
    box.append(el);
  }
  return box;
}

export { parseInline, parseRichText, renderRichText, safeHref, trimAddress };
