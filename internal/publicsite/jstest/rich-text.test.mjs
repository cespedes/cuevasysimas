// The rich text of the places (static/js/app/rich-text.js) has the same rules as the server's richtext.go: the cases of
// its test are the ones here, written as the HTML that the tree would make. Run it with
// `node --test internal/publicsite/jstest/*.test.mjs`.
import assert from 'node:assert/strict';
import test from 'node:test';

assert.equal(typeof window, 'undefined');
assert.equal(typeof document, 'undefined');
const rt = await import('../static/js/app/rich-text.js');

const esc = (s) => s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
function inline(list) {
  return list
    .map((n) => {
      if (n.text !== undefined) return esc(n.text);
      if (n.link) {
        return `<a href="${esc(n.href)}" target="_blank" rel="noopener noreferrer nofollow ugc">${inline(n.link)}</a>`;
      }
      return n.strong ? `<strong>${inline(n.strong)}</strong>` : `<em>${inline(n.em)}</em>`;
    })
    .join('');
}
function html(source) {
  return rt
    .parseRichText(source)
    .map((b) => {
      if (b.hr) return '<hr>';
      if (b.h) return `<h${b.h}>${inline(b.inline)}</h${b.h}>`;
      if (b.ul) return `<ul>${b.ul.map((i) => `<li>${inline(i)}</li>`).join('')}</ul>`;
      return `<p class="multiline">${b.p.map(inline).join('\n')}</p>`;
    })
    .join('');
}

test('the same cases as the server', () => {
  const a = (href, label) =>
    `<a href="${href}" target="_blank" rel="noopener noreferrer nofollow ugc">${label}</a>`;
  const cases = [
    ['uno\ndos', '<p class="multiline">uno\ndos</p>'],
    ['uno\n\ndos', '<p class="multiline">uno</p><p class="multiline">dos</p>'],
    ['# A\n## B\n### C', '<h3>A</h3><h4>B</h4><h5>C</h5>'],
    ['- uno\n* dos', '<ul><li>uno</li><li>dos</li></ul>'],
    ['---', '<hr>'],
    ['**fuerte** y *suave*', '<p class="multiline"><strong>fuerte</strong> y <em>suave</em></p>'],
    ['5 * 3 * 2', '<p class="multiline">5 * 3 * 2</p>'],
    ['[mapa](https://example.com/a?b=1&c=2)', `<p class="multiline">${a('https://example.com/a?b=1&amp;c=2', 'mapa')}</p>`],
    ['Mira https://example.com.', `<p class="multiline">Mira ${a('https://example.com', 'https://example.com')}.</p>`],
    ['[escribir](mailto:a@b.es)', `<p class="multiline">${a('mailto:a@b.es', 'escribir')}</p>`],
    ['uno\r\ndos', '<p class="multiline">uno\ndos</p>'],
    ['(ver https://example.com/a_(b))', `<p class="multiline">(ver ${a('https://example.com/a_(b)', 'https://example.com/a_(b)')})</p>`],
  ];
  for (const [source, want] of cases) assert.equal(html(source), want, source);
  assert.deepEqual(rt.parseRichText(''), []);
  assert.deepEqual(rt.parseRichText(undefined), []);
});

test('nothing that is typed becomes a tag or an address that runs code', () => {
  const hostile = [
    '<script>alert(1)</script>',
    '<img src=x onerror=alert(1)>',
    '[x](javascript:alert(1))',
    '[x](JaVaScRiPt:alert(1))',
    '[x](java\tscript:alert(1))',
    '[x](data:text/html;base64,PHNjcmlwdD4=)',
    '[x](//evil.example/x)',
    '[x](/relative/path)',
    '**<b onmouseover=alert(1)>**',
    '# <svg onload=alert(1)>',
    '- <iframe src=javascript:alert(1)>',
    '[<script>](https://example.com)',
    '[x](https://example.com" onclick="alert(1))',
    '[a](https://example.com) [b](https://example.com/ x)',
    '*[<i>x</i>](https://example.com)*',
  ];
  const made = /<\/?(?:p|strong|em|ul|li|h[345])>|<p class="multiline">|<hr>|<\/a>|<a href="[^"<>]*" target="_blank" rel="noopener noreferrer nofollow ugc">/g;
  for (const source of hostile) {
    const out = html(source);
    assert.equal(out.replace(made, '').includes('<'), false, `${source} gave ${out}`);
    for (const m of out.matchAll(/<a href="([^"]*)"/g)) {
      assert.match(m[1], /^(https?:\/\/|mailto:)/, `${source} made a link to ${m[1]}`);
    }
  }
});

test('an address is safe only if it is http, https or mailto and has nothing odd in it', () => {
  assert.equal(rt.safeHref(' https://example.com '), 'https://example.com');
  assert.equal(rt.safeHref('HTTP://example.com'), 'HTTP://example.com');
  assert.equal(rt.safeHref('ftp://example.com'), '');
  assert.equal(rt.safeHref('java script:alert(1)'), '');
  assert.equal(rt.safeHref(''), '');
  assert.equal(rt.safeHref(null), '');
  assert.equal(rt.trimAddress('https://a.es/b),.'), 'https://a.es/b');
  assert.equal(rt.trimAddress('https://a.es/(b)'), 'https://a.es/(b)');
});
