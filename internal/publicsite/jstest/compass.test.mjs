// The logic of the compass page (static/js/app/compass.js). Run it with `node --test internal/publicsite/jstest/*.test.mjs`.
import assert from 'node:assert/strict';
import test from 'node:test';

assert.equal(typeof window, 'undefined');
assert.equal(typeof document, 'undefined');
const c = await import('../static/js/app/compass.js');

const target = { lat: 41, lon: -3, name: 'Cueva', placeId: 7 };
const at = (lat, lon, extra = {}) => ({ latitude: lat, longitude: lon, accuracy: 10, ...extra });

test('the point comes in the address, and a bad one is not a point', () => {
  assert.deepEqual(c.readTarget('?lat=40.5&lon=-3.25&nombre=%20Sima%20&lugar=9'), { valid: true, lat: 40.5, lon: -3.25, name: 'Sima', placeId: 9 });
  assert.equal(c.readTarget('').valid, false);
  assert.equal(c.readTarget('?lat=40').valid, false);
  assert.equal(c.readTarget('?lat=91&lon=0').valid, false);
  assert.equal(c.readTarget('?lat=0&lon=181').valid, false);
  assert.equal(c.readTarget('?lat=abc&lon=1').valid, false);
  assert.equal(c.readTarget('?lat=0&lon=0').valid, true);
  assert.equal(c.readTarget('?lat=0&lon=0&lugar=x').placeId, null);
});

test('there is nothing to say until there is a position', () => {
  assert.equal(c.describe(c.newState(), target, 0), null);
});

test('with no compass and no movement the north is up, and the point is where it is from the north', () => {
  const s = c.newState();
  c.takePosition(s, target, at(40, -3), 0);
  const v = c.describe(s, target, 100);
  assert.equal(v.northRotation, -0);
  assert.equal(v.targetRotation, 0);
  assert.equal(v.distance, '111 km');
  assert.match(v.direction, /^Cueva: está al N \(0°\)\.$/);
  assert.match(v.source, /^Sin dirección/);
  assert.deepEqual(v.letter, { x: 0, y: -52 });
});

test('the compass turns the dial, and goes stale', () => {
  const s = c.newState();
  c.takePosition(s, target, at(40, -3), 0);
  assert.equal(c.takeOrientation(s, { type: 'deviceorientation', webkitCompassHeading: 90 }, 1000), true);
  let v = c.describe(s, target, 1100);
  assert.equal(v.northRotation, -90);
  assert.equal(v.targetRotation, -90);
  assert.match(v.source, /^Dirección: la brújula/);
  // Without readings, after a moment, it is not trusted.
  v = c.describe(s, target, 1000 + c.COMPASS_FRESH_MS + 1);
  assert.match(v.source, /^Sin dirección/);
});

test('a plain orientation event, with no north, is no compass', () => {
  const s = c.newState();
  assert.equal(c.takeOrientation(s, { type: 'deviceorientation', alpha: 10, beta: 0, gamma: 0, absolute: false }, 0), false);
  assert.equal(c.takeOrientation(s, { type: 'deviceorientationabsolute', alpha: null }, 0), false);
  assert.equal(s.compass, null);
  assert.equal(c.takeOrientation(s, { type: 'deviceorientationabsolute', alpha: 0, beta: 0, gamma: 0 }, 0), true);
  assert.equal(s.compass, 0);
});

test('a reading moves the heading part of the way, round the short side', () => {
  const s = c.newState();
  c.takeOrientation(s, { webkitCompassHeading: 350 }, 0);
  c.takeOrientation(s, { webkitCompassHeading: 10 }, 1);
  assert.ok(Math.abs(s.compass - 355) < 1e-9, String(s.compass));
});

test('the movement stands in for the compass, but only a person who moves', () => {
  const s = c.newState();
  c.takePosition(s, target, at(40, -3, { heading: 180, speed: 0.2 }), 0);
  assert.match(c.describe(s, target, 10).source, /^Sin dirección/);
  c.takePosition(s, target, at(40, -3, { heading: 180, speed: 1.5 }), 1000);
  const v = c.describe(s, target, 1100);
  assert.match(v.source, /^Dirección: la de tu movimiento/);
  assert.equal(v.northRotation, -180);
  assert.equal(c.describe(s, target, 1000 + c.GPS_HEADING_FRESH_MS + 1).source.startsWith('Sin dirección'), true);
});

test('somebody who is there is told so, with no pace', () => {
  const s = c.newState();
  c.takePosition(s, target, at(41.00005, -3), 0);
  const v = c.describe(s, target, 100);
  assert.equal(v.arrived, true);
  assert.match(v.direction, /ya estás aquí/);
  assert.equal(v.pace, '');
});

test('the pace is not told at first, and then it is the average since the page opened', () => {
  const s = c.newState();
  c.takePosition(s, target, at(40, -3), 0);
  assert.match(c.describe(s, target, 5000).pace, /^Calculando/);
  // After a minute, 1 km nearer: 1000 m in 60 s is 60 km/h.
  c.takePosition(s, target, at(40.00899, -3), 60000);
  assert.match(c.describe(s, target, 60000).pace, /Te acercas a 60,\d km\/h/);
  const still = c.newState();
  c.takePosition(still, target, at(40, -3), 0);
  assert.match(c.describe(still, target, 30000).pace, /^Casi no te has acercado/);
  c.takePosition(still, target, at(39.99, -3), 40000);
  assert.match(c.describe(still, target, 40000).pace, /^Te estás alejando/);
});
