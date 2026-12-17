// The maths of finding a point (static/js/shared/bearing.js). Run it with `node --test internal/publicsite/jstest/*.test.mjs`.
import assert from 'node:assert/strict';
import test from 'node:test';

assert.equal(typeof window, 'undefined');
assert.equal(typeof document, 'undefined');
const b = await import('../static/js/shared/bearing.js');

const near = (actual, expected, tolerance) =>
  assert.ok(Math.abs(actual - expected) <= tolerance, `${actual} is not ${expected} ± ${tolerance}`);

test('the distance is the great circle', () => {
  assert.equal(b.distanceM(40, -3, 40, -3), 0);
  // One degree of latitude is about 111.2 km, and Madrid to Barcelona about 505 km.
  near(b.distanceM(40, -3, 41, -3), 111195, 50);
  near(b.distanceM(40.4168, -3.7038, 41.3874, 2.1686), 505000, 3000);
  near(b.distanceM(40, -3, 41, -4), b.distanceM(41, -4, 40, -3), 1e-6);
});

test('the bearing is clockwise from north', () => {
  near(b.bearingDeg(40, -3, 41, -3), 0, 1e-6);
  near(b.bearingDeg(0, 0, 0, 1), 90, 1e-6);
  near(b.bearingDeg(40, -3, 39, -3), 180, 1e-6);
  near(b.bearingDeg(0, 0, 0, -1), 270, 1e-6);
});

test('the turn that is needed is the short way round', () => {
  assert.equal(b.angleDiff(10, 350), 20);
  assert.equal(b.angleDiff(350, 10), -20);
  assert.equal(b.angleDiff(90, 90), 0);
  assert.equal(b.angleDiff(0, 180), -180);
});

test('a phone that lies flat points with its top edge, and upright with its back', () => {
  near(b.deviceHeading(0, 0, 0), 0, 1e-9);
  near(b.deviceHeading(90, 0, 0), 270, 1e-9);
  near(b.deviceHeading(0, 90, 0), 0, 1e-6);
  near(b.deviceHeading(90, 90, 0), 270, 1e-6);
});

test('the eight points of the compass', () => {
  assert.deepEqual([0, 44, 46, 90, 180, 225, 270, 315, 359, -45, 720].map(b.cardinal), ['N', 'NE', 'NE', 'E', 'S', 'SO', 'O', 'NO', 'N', 'NO', 'N']);
});

test('a distance and a time as people say them', () => {
  assert.equal(b.formatDistance(340.4), '340 m');
  assert.equal(b.formatDistance(2340), '2,3 km');
  assert.equal(b.formatDistance(35400), '35 km');
  assert.equal(b.formatDuration(5), '5 s');
  assert.equal(b.formatDuration(0), '1 s');
  assert.equal(b.formatDuration(12 * 60), '12 min');
  assert.equal(b.formatDuration(3900), '1 h 05 min');
  assert.equal(b.formatDuration(30 * 3600), 'más de un día');
});
