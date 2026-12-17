// The coordinates (static/js/shared/coordinates.js) are read from what a person wrote and written back, and
// converted between degrees and UTM. The values of the central meridian are those of the arc of the meridian
// on the ellipsoid WGS84 (a = 6378137, f = 1/298.257223563) times the scale of the zone (0.9996), worked out
// apart from this code. Run it with `node --test internal/publicsite/jstest/*.test.mjs`.
import assert from 'node:assert/strict';
import test from 'node:test';

assert.equal(typeof window, 'undefined');
assert.equal(typeof document, 'undefined');
const c = await import('../static/js/shared/coordinates.js');

function near(actual, expected, tolerance, what) {
  assert.ok(Math.abs(actual - expected) <= tolerance, `${what}: ${actual} is not ${expected} ± ${tolerance}`);
}

test('on the central meridian of a zone the easting is 500000 and the northing is the arc of the meridian', () => {
  for (const [lat, northing, band] of [
    [0, 0, 'N'],
    [40, 4427757.219, 'T'],
    [60, 6651411.191, 'V'],
  ]) {
    const utm = c.toUtm(lat, -3);
    assert.equal(utm.zone, 30);
    assert.equal(utm.band, band);
    assert.equal(utm.south, false);
    near(utm.easting, 500000, 0.001, `easting at ${lat}`);
    near(utm.northing, northing, 0.01, `northing at ${lat}`);
  }
  // South of the equator the northing counts from 10000000 down.
  const south = c.toUtm(-33, -3);
  assert.equal(south.south, true);
  assert.equal(south.band, 'H');
  near(south.northing, 10000000 - 3651286.944, 0.01, 'northing at -33');
});

test('the zones are of six degrees from 180 west', () => {
  assert.equal(c.zoneOf(-3.7), 30);
  assert.equal(c.zoneOf(2.1), 31);
  assert.equal(c.zoneOf(-179.9), 1);
  assert.equal(c.zoneOf(179.9), 60);
});

test('going to UTM and back gives the same place, in both hemispheres and in several zones', () => {
  for (const [lat, lon] of [
    [40.4168, -3.7038],
    [43.3, -4.1],
    [28.1, -15.4],
    [41.4, 2.17],
    [-33.87, 151.21],
    [-12.05, -77.04],
    [64.1, -21.9],
    [0.5, 179.5],
  ]) {
    const back = c.fromUtm(c.toUtm(lat, lon));
    near(back.lat, lat, 1e-8, `lat of ${lat}, ${lon}`);
    near(back.lon, lon, 1e-8, `lon of ${lat}, ${lon}`);
  }
});

test('degrees are read with a point or a comma, with hemisphere letters, and written with five decimals', () => {
  assert.deepEqual(c.parseCoordinates('40.4168, -3.7038'), { lat: 40.4168, lon: -3.7038, source: 'decimal' });
  assert.deepEqual(c.parseCoordinates('40,4168 -3,7038'), { lat: 40.4168, lon: -3.7038, source: 'decimal' });
  assert.deepEqual(c.parseCoordinates('40.5 N 3.5 W'), { lat: 40.5, lon: -3.5, source: 'decimal' });
  assert.deepEqual(c.parseCoordinates('33.5 S, 70.5 W'), { lat: -33.5, lon: -70.5, source: 'decimal' });
  assert.equal(c.formatDecimal(40.4168, -3.7038), '40.41680, -3.70380');
});

test('a comma between two whole numbers is what goes between the latitude and the longitude', () => {
  const same = { lat: 48, lon: 1, source: 'decimal' };
  for (const text of ['48,1', '48, 1', '48 1', '48;1', '+48.0, +1.0', '+48,+1', ' 48,1 ']) {
    assert.deepEqual(c.parseCoordinates(text), same, text);
  }
  assert.deepEqual(c.parseCoordinates('-48,1'), { lat: -48, lon: 1, source: 'decimal' });
  assert.deepEqual(c.parseCoordinates('48,-1'), { lat: 48, lon: -1, source: 'decimal' });
  // With a decimal part, the comma still is a decimal separator.
  assert.deepEqual(c.parseCoordinates('40,4168 -3,7038'), { lat: 40.4168, lon: -3.7038, source: 'decimal' });
  for (const text of ['48.5', '48']) assert.equal(c.parseCoordinates(text), null, text);
});

test('UTM is read with its zone, and with none the zone 30 is assumed and said', () => {
  const withZone = c.parseCoordinates('30T 440290 4474260');
  assert.equal(withZone.source, 'utm');
  assert.equal(withZone.assumedZone, false);
  near(withZone.lat, 40.4168, 1e-3, 'lat');
  near(withZone.lon, -3.7038, 1e-3, 'lon');
  for (const text of ['UTM 30 T 440290 4474260', 'huso 30 T 440290,0 4474260,0', '30T, 440290, 4474260']) {
    const same = c.parseCoordinates(text);
    near(same.lat, withZone.lat, 1e-6, text);
    near(same.lon, withZone.lon, 1e-6, text);
  }
  const assumed = c.parseCoordinates('440290 4474260');
  assert.equal(assumed.assumedZone, true);
  near(assumed.lat, withZone.lat, 1e-9, 'lat');
  assert.equal(c.formatUtm(40, -3), '30T 500000 4427757');
  assert.equal(c.formatUtm(89, 0), '', 'UTM does not reach the poles');
});

test('what is not coordinates, or is out of range, is not read', () => {
  for (const text of ['', '   ', 'hola', '91 0', '40 181', '40.4', '30T 440290', '99T 440290 4474260', null, undefined]) {
    assert.equal(c.parseCoordinates(text), null, String(text));
  }
});

test('a link to a map has the coordinates', () => {
  assert.equal(c.googleMapsUrl(40.5, -3.5), 'https://www.google.com/maps/search/?api=1&query=40.5,-3.5');
});

test('degrees with minutes, and with seconds, are read with their letters before or after, and as typed', () => {
  const dms = { lat: 40 + 25 / 60 + 0.5 / 3600, lon: -(3 + 42 / 60 + 12.6 / 3600) };
  for (const text of [
    `40°25'00.5"N 3°42'12.6"W`,
    `40° 25' 0.5" N, 3° 42' 12.6" W`,
    `N 40° 25' 0.5" W 3° 42' 12.6"`,
    `40º25′00.5″N 3º42′12.6″O`,
    `40°25'00,5"N; 3°42'12,6"W`,
    `3°42'12.6"W 40°25'00.5"N`,
  ]) {
    const found = c.parseCoordinates(text);
    assert.equal(found?.source, 'dms', text);
    near(found.lat, dms.lat, 1e-12, `lat of ${text}`);
    near(found.lon, dms.lon, 1e-12, `lon of ${text}`);
  }
  const minutes = c.parseCoordinates(`40°25.008'N 3°42.21'W`);
  assert.equal(minutes.source, 'dm');
  near(minutes.lat, 40.4168, 1e-12, 'lat');
  near(minutes.lon, -3.7035, 1e-12, 'lon');
  assert.deepEqual(c.parseCoordinates(`S 33° 52' E 151° 12'`).lat < 0, true);
  // Degrees alone, with their sign, are decimals.
  assert.deepEqual(c.parseCoordinates('40.5° N 3.5° W'), { lat: 40.5, lon: -3.5, source: 'decimal' });
});

test('degrees with minutes that make no sense are not read', () => {
  for (const text of [
    `40°60'N 3°42'W`,
    `40°25'60"N 3°42'W`,
    `40.5°25'N 3°42'W`,
    `40°25.5'30"N 3°42'W`,
    `40°25'N 3°42'N`,
    `Calle 40°25'N 3°42'W`,
    `91°25'N 3°42'W`,
    `40°25'N`,
  ]) {
    assert.equal(c.parseCoordinates(text), null, text);
  }
});

test('degrees with minutes are written with the carry done, and what is written is read back', () => {
  assert.equal(c.formatDegreesMinutes(40.4168, -3.7038), `40° 25.008' N, 3° 42.228' W`);
  assert.equal(c.formatDegreesMinutesSeconds(40.4168, -3.7038), `40° 25' 0.48" N, 3° 42' 13.68" W`);
  assert.equal(c.formatDegreesMinutes(39.99999999, 59.99999999), `40° 0.000' N, 60° 0.000' E`);
  assert.equal(c.formatDegreesMinutesSeconds(-0.0000001, 0), `0° 0' 0.00" N, 0° 0' 0.00" E`);
  for (const [lat, lon] of [
    [40.4168, -3.7038],
    [-33.87, 151.21],
    [0.5, -0.5],
    [64.1, -21.9],
  ]) {
    for (const write of [c.formatDegreesMinutes, c.formatDegreesMinutesSeconds]) {
      const back = c.parseCoordinates(write(lat, lon));
      near(back.lat, lat, 1e-4, `lat of ${write(lat, lon)}`);
      near(back.lon, lon, 1e-4, `lon of ${write(lat, lon)}`);
    }
  }
});

test('the two formats of geocaching.com are read, and they are the same place', () => {
  const utm = c.parseCoordinates('30T E 434621 N 4464780');
  const minutes = c.parseCoordinates('N 40° 19.860 W 003° 46.179');
  assert.equal(utm.source, 'utm');
  assert.equal(utm.zone, 30);
  assert.equal(utm.band, 'T');
  assert.equal(minutes.source, 'dm');
  near(minutes.lat, 40 + 19.86 / 60, 1e-12, 'lat');
  near(minutes.lon, -(3 + 46.179 / 60), 1e-12, 'lon');
  // Metres of difference at most: the minutes have three decimals, which is about two metres.
  near(utm.lat, minutes.lat, 2e-5, 'lat of both');
  near(utm.lon, minutes.lon, 2e-5, 'lon of both');
});

test('UTM with its labels is read with or without zone, and the E is not taken for a band', () => {
  const plain = c.parseCoordinates('30T 434621 4464780');
  for (const text of ['30T E 434621 N 4464780', 'UTM 30T E 434621, N 4464780', '30 E 434621 N 4464780', '30t e 434621 n 4464780']) {
    const found = c.parseCoordinates(text);
    near(found.lat, plain.lat, 1e-9, `lat of ${text}`);
    near(found.lon, plain.lon, 1e-9, `lon of ${text}`);
  }
  assert.equal(c.parseCoordinates('30 E 434621 N 4464780').band, null, 'the E is a label');
  const assumed = c.parseCoordinates('E 434621 N 4464780');
  assert.equal(assumed.assumedZone, true);
  near(assumed.lat, plain.lat, 1e-9, 'lat');
  assert.equal(c.parseCoordinates('E 434621'), null);
});

test('the mark of the minutes may be left out, with the letters before or after', () => {
  for (const text of ["N 40° 19.860 W 003° 46.179", "40° 19.860 N 003° 46.179 W", "40°19.860N 3°46.179W"]) {
    const found = c.parseCoordinates(text);
    near(found.lat, 40.331, 1e-9, `lat of ${text}`);
    near(found.lon, -3.76965, 1e-9, `lon of ${text}`);
  }
  assert.equal(c.parseCoordinates('N 40° 19.860 W 003° 46.179 and more'), null);
});
