// The pieces that a host plugs into the application (static/js/app/pieces.js). Run it with `node --test internal/publicsite/jstest/*.test.mjs`.
import assert from 'node:assert/strict';
import test from 'node:test';
import { pieceOf, runPiece } from '../static/js/app/pieces.js';

test('a host brings a piece or it does not', () => {
  const activities = () => {};
  assert.equal(pieceOf({ pieces: { activities } }, 'activities'), activities);
  assert.equal(pieceOf({}, 'activities'), null);
  assert.equal(pieceOf({ pieces: {} }, 'activities'), null);
  assert.equal(pieceOf({ pieces: { activities: 'no' } }, 'activities'), null);
});

test('a piece is given its box and the place', async () => {
  const seen = [];
  const box = {};
  const place = { id: 5 };
  await runPiece((b, p) => seen.push(b, p), box, place, () => assert.fail('it did not fail'));
  assert.deepEqual(seen, [box, place]);
});

test('a piece that fails, at once or later, does not break the page', async () => {
  const errors = [];
  const keep = (e) => errors.push(e.message);
  await runPiece(
    () => {
      throw new Error('now');
    },
    {},
    {},
    keep,
  );
  await runPiece(async () => Promise.reject(new Error('later')), {}, {}, keep);
  assert.deepEqual(errors, ['now', 'later']);
});
