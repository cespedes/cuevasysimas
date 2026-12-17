// The logic of the list of places (static/js/app/places-list.js). Run it with
// `node --test internal/publicsite/jstest/*.test.mjs`.
import assert from 'node:assert/strict';
import test from 'node:test';

assert.equal(typeof window, 'undefined');
assert.equal(typeof document, 'undefined');
const f = await import('../static/js/app/places-list.js');

const places = [
  { id: 1, name: 'Cueva del Águila', alt_names: ['La Aguilera'], type_id: 7, type_name: 'Cavidad', subtype_id: 2, subtype: 'Cueva', state: 'open', where: 'Valdemanco, Madrid, España', area_names: 'Valdemanco, Madrid, Comunidad de Madrid, España', geology: 'Caliza', depth_m: 30, horizontal_length_m: 400 },
  { id: 2, name: 'Sima Honda', alt_names: [], type_id: 7, type_name: 'Cavidad', subtype_id: 3, subtype: 'Sima', state: 'permit_required', where: 'Cuenca, España', area_names: 'Cuenca, Castilla-La Mancha, España', depth_m: 120 },
  { id: 3, name: 'Refugio Norte', alt_names: [], type_id: 8, type_name: 'Refugio', where: 'Madrid, España', area_names: 'Madrid, España', withheld: ['coordinates'] },
  { id: 4, name: 'Árbol', alt_names: [], type_id: 8, type_name: 'Refugio', where: 'Ávila, España', area_names: 'Ávila, España' },
];
const ids = (list) => list.map((p) => p.id);

test('text is searched without accents or case', () => {
  assert.equal(f.normalize('  CUEVA   del Águila '), 'cueva del aguila');
  assert.equal(f.normalize(undefined), '');
});

test('a search looks in the name, the other names, the type, the geology, the state and the zones', () => {
  const q = (text) => ids(f.filterPlaces(places, { q: text }));
  assert.deepEqual(q('aguila'), [1]);
  assert.deepEqual(q('aguilera'), [1]);
  assert.deepEqual(q('sima'), [2]);
  assert.deepEqual(q('caliza'), [1]);
  assert.deepEqual(q('permiso'), [2]);
  assert.deepEqual(q('castilla'), [2]);
  assert.deepEqual(q('españa madrid'), [1, 3]);
  assert.deepEqual(q('zzz'), []);
  assert.deepEqual(q('  '), [1, 2, 3, 4]);
});

test('the filters narrow the places, and an empty one is not a filter', () => {
  assert.deepEqual(ids(f.filterPlaces(places, { typeId: '8' })), [3, 4]);
  assert.deepEqual(ids(f.filterPlaces(places, { typeId: 7, subtypeId: '3' })), [2]);
  assert.deepEqual(ids(f.filterPlaces(places, { state: 'open' })), [1]);
  assert.deepEqual(ids(f.filterPlaces(places, { typeId: '7', state: 'open', q: 'valdemanco' })), [1]);
  assert.deepEqual(ids(f.filterPlaces(places, {})), [1, 2, 3, 4]);
});

test('a place with its location withheld is not located', () => {
  assert.deepEqual(places.map(f.isLocated), [true, true, false, true]);
});

test('the list is sorted by a column, as people read it, with what is missing last', () => {
  assert.deepEqual(ids(f.sortPlaces(places, 'name')), [4, 1, 3, 2]);
  assert.deepEqual(ids(f.sortPlaces(places, 'name', true)), [2, 3, 1, 4]);
  assert.deepEqual(ids(f.sortPlaces(places, 'depth')), [1, 2, 4, 3]);
  assert.deepEqual(ids(f.sortPlaces(places, 'depth', true)), [2, 1, 4, 3]);
  assert.deepEqual(ids(f.sortPlaces(places, 'type')), [1, 4, 3, 2]);
  assert.deepEqual(ids(f.sortPlaces(places, 'nothing')), [4, 1, 3, 2]);
  assert.deepEqual(ids(places), [1, 2, 3, 4]); // the list that was given is not changed
});

test('the filters offer what there is, and the subtypes of the type that is chosen', () => {
  const all = f.filterOptions(places);
  assert.deepEqual(all.types, [{ id: '7', name: 'Cavidad' }, { id: '8', name: 'Refugio' }]);
  assert.deepEqual(all.subtypes, [{ id: '2', name: 'Cueva' }, { id: '3', name: 'Sima' }]);
  assert.deepEqual(all.states, ['open', 'permit_required']);
  assert.deepEqual(f.filterOptions(places, { typeId: '8' }).subtypes, []);
});

test('the count says how many, and how many cannot be placed', () => {
  assert.equal(f.countLine(0, 0, 0), 'Todavía no hay lugares.');
  assert.equal(f.countLine(0, 5, 0), 'Ningún lugar coincide con la búsqueda.');
  assert.equal(f.countLine(5, 5, 5), '5 lugares');
  assert.equal(f.countLine(2, 5, 2), '2 de 5 lugares');
  assert.equal(f.countLine(4, 4, 3), '4 lugares (1 sin ubicación para ti)');
});

// The distance from where the person is: only with a position, and a place whose location is not known to the person is last.
const here = { lat: 40.5, lon: -3.5 };
const located = [
  { id: 1, name: 'Lejos', lat: 41.5, lon: -3.5 },
  { id: 2, name: 'Cerca', lat: 40.51, lon: -3.5 },
  { id: 3, name: 'Cerrado', lat: 0, lon: 0, withheld: ['coordinates'] },
  { id: 4, name: 'Medio', lat: 40.9, lon: -3.5 },
];

test('the distance is in the list only when the position is known', () => {
  assert.deepEqual(f.columnKeys(null), ['name', 'type', 'where', 'state', 'depth', 'length']);
  assert.deepEqual(f.columnKeys(here), ['name', 'type', 'where', 'distance', 'state', 'depth', 'length']);
});

test('the nearest come first, and what has no location for the person goes last', () => {
  assert.deepEqual(ids(f.sortPlaces(located, 'distance', false, here)), [2, 4, 1, 3]);
  assert.deepEqual(ids(f.sortPlaces(located, 'distance', true, here)), [1, 4, 2, 3]);
  assert.equal(f.distanceOf(located[2], here), null);
  assert.equal(f.distanceOf(located[1], null), null);
  assert.ok(Math.abs(f.distanceOf(located[0], here) - 111195) < 100);
});

test('with no position, ordering by distance is ordering by name', () => {
  assert.deepEqual(ids(f.sortPlaces(located, 'distance')), ids(f.sortPlaces(located, 'name')));
});
