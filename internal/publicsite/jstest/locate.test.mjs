import assert from 'node:assert/strict';
import { test } from 'node:test';
import { degrees } from '../static/js/app/locate.js';
import { createSiteHost } from '../static/js/app/site-host.js';

test('degrees are written with up to six decimals and no trailing zeros', () => {
  assert.equal(degrees(40.123456789), '40.123457');
  assert.equal(degrees(-3.5), '-3.5');
  assert.equal(degrees(40), '40');
});

test('a new place can start at a point of a map', () => {
  globalThis.window = { location: { origin: 'https://x.example' } };
  globalThis.document = { cookie: '' };
  const host = createSiteHost();
  assert.equal(host.link('new', { lat: 40.5, lon: -3.25 }), '/app/lugares/nuevo?lat=40.500000&lon=-3.250000');
  assert.equal(host.link('new', { osm: 'node/42' }), '/app/lugares/nuevo?osm=node%2F42');
  assert.equal(host.link('new'), '/app/lugares/nuevo');
});
