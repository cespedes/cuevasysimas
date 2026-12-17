// The logic of the change of one text of a place (static/js/app/text-edit.js). Run it with `node --test internal/publicsite/jstest/*.test.mjs`.
import assert from 'node:assert/strict';
import test from 'node:test';

assert.equal(typeof window, 'undefined');
assert.equal(typeof document, 'undefined');
const t = await import('../static/js/app/text-edit.js');

const place = { id: 7, revision: 4, access: 'Por la pista', description: null };

test('only what changes is sent, with the revision it was made on', () => {
  assert.deepEqual(t.patchBody(place, 'access', 'Por el camino'), { access: 'Por el camino', base_revision: 4 });
  assert.deepEqual(t.patchBody(place, 'description', '  Una cueva.  '), { description: 'Una cueva.', base_revision: 4 });
});

test('the same text, with other spaces around it, is no change', () => {
  assert.equal(t.patchBody(place, 'access', ' Por la pista\n'), null);
  assert.equal(t.patchBody(place, 'description', ''), null);
  assert.equal(t.patchBody(place, 'description', '   '), null);
  assert.equal(t.patchBody(place, 'technical_sheet', ''), null);
});

test('an empty text takes the text away', () => {
  assert.deepEqual(t.patchBody(place, 'access', ''), { access: null, base_revision: 4 });
});
