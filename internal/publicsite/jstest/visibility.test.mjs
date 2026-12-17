// The logic of the panel of visibility (static/js/app/visibility.js). Run it with `node --test internal/publicsite/jstest/*.test.mjs`.
import assert from 'node:assert/strict';
import test from 'node:test';

assert.equal(typeof window, 'undefined');
assert.equal(typeof document, 'undefined');
const v = await import('../static/js/app/visibility.js');

test('what the API gives is filled in, and a place that says nothing is closed', () => {
  assert.deepEqual(v.valuesOf(undefined), { place: 'private', location: 'private', content: 'private', edit: 'private', protected: false });
  assert.deepEqual(
    v.valuesOf({ place: 'public', location: 'registered', content: 'public', edit: 'registered', protected: false }),
    { place: 'public', location: 'registered', content: 'public', edit: 'registered', protected: false },
  );
});

test('closing the place closes what cannot be more open than it', () => {
  const open = v.valuesOf({ place: 'public', location: 'public', content: 'public', edit: 'registered' });
  assert.deepEqual(v.change(open, 'place', 'registered'), { place: 'registered', location: 'registered', content: 'registered', edit: 'registered', protected: false });
  const closed = v.change(open, 'place', 'private');
  assert.deepEqual([closed.location, closed.content, closed.edit], ['private', 'private', 'private']);
});

test('what is below the place is left as it is, and opening the place opens nothing else', () => {
  const v1 = v.valuesOf({ place: 'private', location: 'private', content: 'private', edit: 'private' });
  assert.deepEqual(v.change(v1, 'place', 'public'), { ...v1, place: 'public' });
  assert.equal(v.change(v.valuesOf({ place: 'public' }), 'location', 'registered').location, 'registered');
});

test('the editors are nobody or the registered, never everybody', () => {
  assert.deepEqual(v.EDITORS.map((a) => a.value), ['private', 'registered']);
  assert.equal(v.change(v.valuesOf({ place: 'public' }), 'edit', 'public').edit, 'registered');
});

test('protecting a place closes everything, and unprotecting leaves it closed', () => {
  const open = v.valuesOf({ place: 'public', location: 'public', content: 'public', edit: 'registered' });
  const protectedValues = v.change(open, 'protected', true);
  assert.deepEqual(protectedValues, { place: 'private', location: 'private', content: 'private', edit: 'private', protected: true });
  assert.deepEqual(v.change(protectedValues, 'protected', false), { place: 'private', location: 'private', content: 'private', edit: 'private', protected: false });
});

test('the body is the values and the description says what they mean', () => {
  const values = v.valuesOf({ place: 'public', location: 'registered', content: 'public', edit: 'registered' });
  assert.deepEqual(v.body(values), values);
  assert.match(v.describe(values), /cualquiera/);
  assert.match(v.describe(values), /cualquier persona registrada/);
  assert.match(v.describe(v.change(values, 'protected', true)), /Protegido/);
});
