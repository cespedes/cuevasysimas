// The logic of what the application knows of OpenStreetMap (static/js/app/osm.js). Run it with `node --test internal/publicsite/jstest/*.test.mjs`.
import assert from 'node:assert/strict';
import test from 'node:test';

assert.equal(typeof window, 'undefined');
assert.equal(typeof document, 'undefined');
const o = await import('../static/js/app/osm.js');

const place = { id: 7, revision: 3, name: 'Cueva Honda', alt_names: ['La Honda'], lat: 40.5, lon: -3.5, altitude_m: 1200, kind: 'cave', editable: ['place', 'coordinates', 'sheet'] };
const element = { type: 'node', id: 42, lat: 40.5, lon: -3.5, tags: { name: 'Cova Fonda', alt_name: 'La Honda; La Fonda', ele: '1300', description: 'Una cueva.', access: 'permit', website: 'https://example.org' } };

test('what a place may be depends on its kind', () => {
  assert.equal(o.categoriesOf({ kind: 'cave' }), 'cave,mine');
  assert.equal(o.categoriesOf({ kind: 'canyon' }), 'canyon');
  assert.equal(o.categoriesOf({ kind: 'shelter' }), 'hut,via_ferrata');
});

test('a candidate and a distance are said as people read them', () => {
  assert.equal(o.distanceText(340), 'a 340 m');
  assert.equal(o.distanceText(1250), 'a 1,3 km');
  assert.deepEqual(o.candidateLine({ name: 'Sima', category: 'cave', where: 'Ávila', type: 'way', id: 9, distance_m: 120, name_match: 'exact' }), {
    name: 'Sima',
    details: 'Cueva · Ávila · vía 9 · a 120 m · mismo nombre',
  });
  assert.equal(o.candidateLine({ category: 'hut', type: 'node', id: 1, distance_m: 5 }).name, '');
  assert.equal(o.elementUrl('node', 42), 'https://www.openstreetmap.org/node/42');
  assert.equal(o.nameOf({}), 'Sin nombre');
  assert.equal(o.nameOf({ 'name:es': ' Hola ' }), 'Hola');
});

test('the data of the element says where it differs from the place, and what may be copied', () => {
  const rows = Object.fromEntries(o.compare(place, element).map((r) => [r.label, r]));
  assert.equal(rows.Nombre.differs, true);
  assert.equal(rows.Nombre.copy, 'name');
  assert.equal(rows['Otros nombres'].copy, 'alt_names');
  assert.equal(rows.Coordenadas.differs, false);
  assert.equal(rows.Coordenadas.copy, null);
  assert.equal(rows.Altitud.differs, true);
  assert.equal(rows.Altitud.copy, 'ele');
  assert.equal(rows.Descripción.copy, 'description');
  assert.equal(rows.Acceso.text, 'Con permiso');
  assert.equal(rows.Web.href, 'https://example.org');
});

test('a description of the element never replaces one that the place has', () => {
  const rows = Object.fromEntries(o.compare({ ...place, description: 'Ya hay' }, element).map((r) => [r.label, r]));
  assert.equal(rows.Descripción.copy, null);
});

test('a value is copied only by who may change that part of the place', () => {
  const reader = o.compare({ ...place, editable: [] }, element);
  assert.deepEqual(reader.map((r) => r.copy), reader.map(() => null));
  const sheet = o.compare({ ...place, editable: ['sheet'] }, element);
  assert.deepEqual(sheet.filter((r) => r.copy).map((r) => r.copy), ['description']);
});

test('a point that is far apart is told, and can be copied', () => {
  const far = { ...element, lat: 40.501 };
  const rows = Object.fromEntries(o.compare(place, far).map((r) => [r.label, r]));
  assert.equal(rows.Coordenadas.differs, true);
  assert.equal(rows.Coordenadas.copy, 'position');
  assert.match(rows.Coordenadas.text, /a 111 m del punto del lugar/);
});

test('copying the name keeps the old one among the other names', () => {
  assert.deepEqual(o.copyBody(place, element, 'name'), { base_revision: 3, name: 'Cova Fonda', alt_names: ['La Honda', 'Cueva Honda'] });
  // If the element has a name that the place had among its other names, it is not left there twice.
  const swapped = { ...element, tags: { name: 'La Honda' } };
  assert.deepEqual(o.copyBody(place, swapped, 'name'), { base_revision: 3, name: 'La Honda', alt_names: ['Cueva Honda'] });
});

test('copying the other names adds only the new ones', () => {
  assert.deepEqual(o.copyBody(place, element, 'alt_names'), { base_revision: 3, alt_names: ['La Honda', 'La Fonda'] });
  assert.equal(o.copyBody(place, { ...element, tags: { alt_name: 'la honda' } }, 'alt_names'), null);
});

test('copying a position, an altitude or a description changes only that', () => {
  assert.deepEqual(o.copyBody(place, { ...element, lat: 40.6, lon: -3.6 }, 'position'), { base_revision: 3, lat: 40.6, lon: -3.6 });
  assert.deepEqual(o.copyBody(place, element, 'ele'), { base_revision: 3, altitude_m: 1300 });
  assert.deepEqual(o.copyBody(place, element, 'description'), { base_revision: 3, description: 'Una cueva.' });
  assert.equal(o.copyBody(place, { ...element, tags: {} }, 'ele'), null);
  assert.equal(o.copyBody(place, { ...element, tags: {} }, 'description'), null);
  assert.equal(o.copyBody(place, element, 'nothing'), null);
});

test('what changed in the element is told in sentences', () => {
  const changed = { osm_changes: [{ key: 'name', before: 'A', after: 'B' }, { key: 'ele', after: '1300' }, { key: 'foo', before: 'x' }, { key: 'removed' }] };
  assert.deepEqual(o.changeLines(changed), [
    'Nombre: antes «A», ahora «B»',
    'Altitud (m): antes nada, ahora «1300»',
    'Etiqueta foo: antes «x», ahora nada',
    'El elemento ya no está en OpenStreetMap.',
  ]);
  assert.deepEqual(o.changeLines({}), []);
});

test('the facts of an element are the ones worth a line', () => {
  assert.deepEqual(o.facts({ ele: '900', fee: 'no', access: 'permit', rating: '3a' }), [['Altitud', '900 m'], ['Dificultad', '3a'], ['Tarifa', 'Gratuito'], ['Acceso', 'Con permiso']]);
  assert.deepEqual(o.facts({}), []);
});

test('a place made from an element starts with what the element says', () => {
  const types = [{ id: 1, kind: 'cave', name: 'Cavidad' }, { id: 2, kind: 'canyon', name: 'Cañón' }, { id: 3, kind: 'other', name: 'Refugio' }];
  const subtypes = [{ id: 9, name: 'Mina' }, { id: 10, name: 'Sima' }];
  const tags = { name: 'Cova Fonda', alt_name: 'La Honda; Cova Fonda', 'name:es': 'Cueva Honda', ele: '1300.4', depth: '35', length: 'x', description: 'Una cueva.', website: 'https://example.org' };
  const base = { type: 'node', id: 42, lat: 40.5, lon: -3.5, area_id: 77, where: 'Ávila, Ávila', tags };
  const cave = o.defaultsFromElement({ ...base, category: 'cave' }, types, subtypes);
  assert.equal(cave.name, 'Cova Fonda');
  assert.equal(cave.alt_names, 'La Honda\nCueva Honda');
  assert.equal(cave.type_id, '1');
  assert.equal(cave.subtype_id, '');
  assert.equal(cave.altitude, '1300');
  assert.equal(cave.depth, '35');
  assert.equal(cave.length, '');
  assert.equal(cave.description, 'Una cueva.\n\nWeb: https://example.org');
  assert.equal(cave.area_id, '77');
  assert.equal(cave.where, 'Ávila, Ávila');
  assert.equal(o.defaultsFromElement({ ...base, category: 'mine' }, types, subtypes).subtype_id, '9');
  const hut = o.defaultsFromElement({ ...base, category: 'hut' }, types, subtypes);
  assert.equal(hut.type_id, '3');
  assert.equal(hut.depth, '');
  assert.equal(o.defaultsFromElement({ ...base, category: 'canyon' }, types, subtypes).type_id, '2');
  assert.equal(o.defaultsFromElement({ type: 'way', id: 1, lat: 1, lon: 2, category: 'via_ferrata' }, types, subtypes).type_id, '');
});

test('copying into the form of the editor changes only what is in the form', () => {
  const values = { name: 'Cueva Honda', alt_names: 'La Honda', lat: '40.5', lon: '-3.5', altitude: '1200', description: '' };
  const element = { lat: 40.6123456789, lon: -3.6, tags: { name: 'Cova Fonda', alt_name: 'La Honda; La Fonda', ele: '1300.4', description: 'Una cueva.' } };
  assert.deepEqual(o.copyIntoValues(values, element, 'name'), { name: 'Cova Fonda', alt_names: 'La Honda\nCueva Honda' });
  assert.deepEqual(o.copyIntoValues(values, element, 'alt_names'), { alt_names: 'La Honda\nLa Fonda' });
  assert.deepEqual(o.copyIntoValues(values, element, 'position'), { lat: '40.612346', lon: '-3.6' });
  assert.deepEqual(o.copyIntoValues(values, element, 'ele'), { altitude: '1300' });
  assert.deepEqual(o.copyIntoValues(values, element, 'description'), { description: 'Una cueva.' });
  assert.equal(o.copyIntoValues({ ...values, description: 'Ya hay' }, element, 'description'), null);
  assert.equal(o.copyIntoValues(values, { tags: {} }, 'name'), null);
  assert.equal(o.copyIntoValues(values, { tags: { alt_name: 'la honda' } }, 'alt_names'), null);
  assert.equal(o.copyIntoValues(values, element, 'nothing'), null);
});
