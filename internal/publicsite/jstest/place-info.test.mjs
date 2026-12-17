// What the page of a place says (static/js/app/place-info.js). Run it with `node --test internal/publicsite/jstest/*.test.mjs`.
import assert from 'node:assert/strict';
import test from 'node:test';

assert.equal(typeof window, 'undefined');
assert.equal(typeof document, 'undefined');
const f = await import('../static/js/app/place-info.js');

const place = {
  id: 5,
  name: 'Cueva del Agua',
  type_name: 'Cavidad',
  subtype: 'Cueva',
  where: 'Valdemanco, Madrid, España',
  state: 'open',
  alt_names: ['La del Agua', 'El Agua'],
  area_path: [{ id: 60, name: 'España' }, { id: 4707, name: 'Valdemanco' }],
  lat: 40.851234,
  lon: -3.654321,
  altitude_m: 1200,
  depth_m: 30,
  horizontal_length_m: 400,
  geology: 'Caliza',
  access: 'Por la pista',
  description: 'Una cueva',
  technical_sheet: 'Cuerda de 30 m',
  points: [{ kind: 'parking', name: 'Junto a la ermita', lat: 40.86, lon: -3.65 }],
  editable: ['place', 'coordinates'],
};

test('the details are in the order of the page', () => {
  const rows = f.detailsOf(place);
  assert.deepEqual(rows.map((r) => r.label), ['Otros nombres', 'Zona', 'Geología', 'Profundidad', 'Desarrollo horizontal', 'Coordenadas', 'Altitud']);
  assert.equal(rows[0].text, 'La del Agua · El Agua');
  assert.deepEqual(rows[1].zones, [{ name: 'España', href: '/?zone=60' }, { name: 'Valdemanco', href: '/?zone=4707' }]);
  assert.equal(rows[3].text, '30 m');
  assert.equal(rows[5].text, '40.85123, -3.65432');
  assert.equal(rows[5].href, 'https://www.openstreetmap.org/?mlat=40.85123&mlon=-3.65432#map=16/40.85123/-3.65432');
  assert.equal(rows[6].text, '1200 m sobre el nivel del mar');
});

test('what is not there, or is withheld, gives no line', () => {
  const bare = { id: 1, name: 'X', alt_names: [], area_path: [], lat: 1, lon: 2, withheld: ['measures'], depth_m: 5 };
  assert.deepEqual(f.detailsOf(bare).map((r) => r.label), ['Coordenadas']);
  assert.deepEqual(f.detailsOf({ ...bare, system_id: 5, system: 'Sistema' }).find((r) => r.label === 'Sistema').system, { id: 5, name: 'Sistema' });
  assert.equal(f.detailsOf({ ...bare, system_id: 5 }).some((r) => r.label === 'Sistema'), false);
  assert.deepEqual(f.detailsOf({ ...bare, id: 7, name: 'Cueva', lat: 1, lon: 2 }).find((r) => r.label === 'Coordenadas').guide, { lat: 1, lon: 2, name: 'Cueva', id: 7 });
  const hidden = f.detailsOf({ ...place, withheld: ['coordinates'] });
  assert.equal(hidden.some((r) => r.label === 'Coordenadas' || r.label === 'Altitud'), false);
  assert.equal(f.detailsOf({ ...place, altitude_m: 0 }).some((r) => r.label === 'Altitud'), true);
});

test('the other points, the access and the map are for who may see where it is', () => {
  assert.deepEqual(f.pointRows(place), [{ kind: 'Aparcamiento', name: 'Junto a la ermita', coordinates: '40.86000, -3.65000', lat: 40.86, lon: -3.65, href: 'https://www.openstreetmap.org/?mlat=40.86000&mlon=-3.65000#map=16/40.86000/-3.65000' }]);
  assert.deepEqual(f.textSections(place), [{ field: 'access', title: 'Cómo llegar', text: 'Por la pista', editable: false }]);
  assert.equal(f.mapOf(place).points.length, 1);
  const closed = { ...place, withheld: ['coordinates'] };
  assert.deepEqual(f.pointRows(closed), []);
  assert.deepEqual(f.textSections(closed), []);
  assert.equal(f.mapOf(closed), null);
});

test('the description and the sheet are for who may see the content', () => {
  assert.deepEqual(f.contentSections(place).map((s) => s.title), ['Descripción', 'Ficha técnica']);
  assert.deepEqual(f.contentSections({ ...place, withheld: ['sheet'] }), []);
  assert.deepEqual(f.contentSections({ ...place, technical_sheet: '' }).map((s) => s.title), ['Descripción']);
});

test('a text that is empty is there only for who may write it', () => {
  const empty = { ...place, access: '', description: null, technical_sheet: undefined, editable: ['access', 'sheet'] };
  assert.deepEqual(f.textSections(empty).map((s) => [s.field, s.text, s.editable]), [['access', '', true]]);
  assert.deepEqual(f.contentSections(empty).map((s) => s.field), ['description', 'technical_sheet']);
  const reader = { ...empty, editable: [] };
  assert.deepEqual(f.textSections(reader), []);
  assert.deepEqual(f.contentSections(reader), []);
  // Only the part of the text may be changed: the sheet does not open the access.
  const sheetOnly = { ...empty, editable: ['sheet'] };
  assert.deepEqual(f.textSections(sheetOnly), []);
  assert.deepEqual(f.contentSections(sheetOnly).map((s) => s.editable), [true, true]);
});

test('the lead, and what the person may do', () => {
  assert.equal(f.leadOf(place), 'Cavidad · Cueva · Valdemanco, Madrid, España');
  assert.equal(f.leadOf({ type_name: 'Refugio' }), 'Refugio');
  assert.deepEqual(f.actionsOf(place), ['edit', 'history', 'report']);
  assert.deepEqual(f.actionsOf({ ...place, editable: [] }), ['history', 'report']);
  assert.deepEqual(f.actionsOf({ ...place, editable: undefined }), ['history', 'report']);
});
