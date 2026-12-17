// The logic of the history, restore and report pages (static/js/app/place-history.js). Run it with
// `node --test internal/publicsite/jstest/*.test.mjs`.
import assert from 'node:assert/strict';
import test from 'node:test';

assert.equal(typeof window, 'undefined');
assert.equal(typeof document, 'undefined');
const f = await import('../static/js/app/place-history.js');
const { messageFor } = await import('../static/js/app/messages.js');

test('the time of a revision is day/month/year and the hour', () => {
  assert.equal(f.formatWhen('2006-01-02T15:04:05Z', 'UTC'), '02/01/2006 15:04');
  assert.equal(f.formatWhen('2006-01-02T15:04:05Z', 'Europe/Madrid'), '02/01/2006 16:04');
  assert.equal(f.formatWhen('nonsense'), '');
});

test('a revision is described with its badge, its author and the changes that have a name', () => {
  const d = f.describe(
    {
      number: 4,
      kind: 'revert',
      reverts: 2,
      summary: 'Deshago',
      created_at: '2006-01-02T15:04:05Z',
      author: 'Ana',
      changes: [
        { field: 'altitude', old: '1200', new: '5000' },
        { field: 'something_new', old: 'a', new: 'b' },
        { field: 'description', new: 'Una cueva' },
      ],
    },
    'UTC',
  );
  assert.equal(d.title, 'Versión 4');
  assert.equal(d.badge, 'restauró la versión 2');
  assert.equal(d.author, 'Ana');
  assert.equal(d.summary, 'Deshago');
  assert.deepEqual(d.changes, [
    { label: 'Altitud', old: '1200', new: '5000' },
    { label: 'Descripción', old: '', new: 'Una cueva' },
  ]);
  assert.equal(f.describe({ number: 1, kind: 'create' }).badge, 'creó el lugar');
  assert.equal(f.describe({ number: 2, kind: 'edit' }).badge, '');
  assert.equal(f.describe({ number: 1, kind: 'baseline' }).badge, 'estado al empezar el historial');
});

test('only whoever may edit restores, and never the latest version', () => {
  assert.equal(f.canRestore(0, true), false);
  assert.equal(f.canRestore(1, true), true);
  assert.equal(f.canRestore(1, false), false);
  assert.deepEqual(f.restoreBody(2, 5), { revision: 2, base_revision: 5 });
});

test('a report needs a few words and not too many', () => {
  assert.equal(f.checkReason('  ab ').problem !== undefined, true);
  assert.equal(f.checkReason(undefined).problem !== undefined, true);
  assert.deepEqual(f.checkReason('  Es publicidad  '), { reason: 'Es publicidad' });
  assert.equal(f.checkReason('x'.repeat(1000)).reason.length, 1000);
  assert.ok(f.checkReason('x'.repeat(1001)).problem);
  assert.equal(f.checkReason('ñ'.repeat(1000)).problem, undefined);
});

test('a refusal of the API is told by its code, or as the API says it', () => {
  assert.match(messageFor({ code: 'too_many_reports' }), /avisos/);
  assert.equal(messageFor({ code: 'other', message: 'Dicho así' }), 'Dicho así');
  assert.equal(messageFor(undefined), 'Ha habido un problema.');
});

test('filling a page leaves out what is nothing, and flattens the lists', async () => {
  const { fill } = await import('../static/js/app/dom.js');
  let got;
  fill({ replaceChildren: (...children) => { got = children; } }, null, ['a', null, 'b'], false, undefined, 'c');
  assert.deepEqual(got, ['a', 'b', 'c']);
});
