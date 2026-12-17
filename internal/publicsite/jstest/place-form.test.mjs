// The logic of the form that edits a place (static/js/app/place-form.js): the values of a place, the body of the API
// that they make, and what is done with an edit made on a place that somebody else has changed. Run it with
// `node --test internal/publicsite/jstest/*.test.mjs`.
import assert from 'node:assert/strict';
import test from 'node:test';

assert.equal(typeof window, 'undefined');
assert.equal(typeof document, 'undefined');
const f = await import('../static/js/app/place-form.js');

const types = [
  { id: 7, name: 'Cavidad', kind: 'cave', has_state: true },
  { id: 8, name: 'Refugio', kind: 'general', has_state: false },
  { id: 9, name: 'Cañón', kind: 'canyon', has_state: true },
];

const place = {
  id: 5,
  revision: 3,
  type_id: 7,
  subtype_id: 2,
  name: 'Cueva del Agua',
  alt_names: ['La del Agua'],
  state: 'open',
  area_id: 4707,
  lat: 40.5,
  lon: -3.7,
  altitude_m: 1200,
  depth_m: 30,
  geology_id: 1,
  description: 'Una cueva',
  points: [{ id: 1, kind: 'parking', name: 'Aparcamiento', lat: 40.6, lon: -3.6 }],
};
const all = ['place', 'measures', 'coordinates', 'points', 'access', 'sheet'];
const make = (values, editable = all, on = place) => f.bodyOf(values, { place: on, types, editable });

test('a place makes the values of the form, all as text', () => {
  const v = f.valuesOf(place);
  assert.equal(v.name, 'Cueva del Agua');
  assert.equal(v.alt_names, 'La del Agua');
  assert.equal(v.lat, '40.5');
  assert.equal(v.altitude, '1200');
  assert.equal(v.length, '');
  assert.equal(v.summary, '');
  assert.deepEqual(v.points, [
    { kind: 'parking', name: 'Aparcamiento', lat: '40.6', lon: '-3.6', altitude: '', note: '' },
  ]);
});

test('the values of an untouched form make the edit that changes nothing', () => {
  const { body, problems } = make(f.valuesOf(place));
  assert.deepEqual(problems, []);
  assert.equal(body.base_revision, 3);
  assert.equal(body.area_id, 4707);
  assert.equal(body.name, 'Cueva del Agua');
  assert.deepEqual(body.alt_names, ['La del Agua']);
  assert.equal(body.lat, 40.5);
  assert.equal(body.altitude_m, 1200);
  assert.equal(body.depth_m, 30);
  assert.equal(body.state, 'open');
  assert.equal('horizontal_length_m' in body, false);
  assert.equal(body.points.length, 1);
  assert.equal('summary' in body, false);
});

test('what a person types is read: a comma is a decimal point, blanks are trimmed', () => {
  const v = f.valuesOf(place);
  Object.assign(v, { name: '  Nueva  ', lat: '48,1', lon: '+1', altitude: ' 900 ', summary: ' arreglo ' });
  const { body, problems } = make(v);
  assert.deepEqual(problems, []);
  assert.equal(body.name, 'Nueva');
  assert.equal(body.lat, 48.1);
  assert.equal(body.lon, 1);
  assert.equal(body.altitude_m, 900);
  assert.equal(body.summary, 'arreglo');
});

test('the latitude may hold both, in any of the formats that are read', () => {
  const v = f.valuesOf(place);
  Object.assign(v, { lat: `40°25'00.5"N 3°42'12.6"W`, lon: '' });
  const { body, problems } = make(v);
  assert.deepEqual(problems, []);
  assert.ok(Math.abs(body.lat - 40.41681) < 1e-4);
  assert.ok(Math.abs(body.lon + 3.70350) < 1e-4);
});

test('what is wrong is said, and nothing is sent', () => {
  const v = f.valuesOf(place);
  Object.assign(v, { name: ' ', lat: 'abc', lon: '', altitude: '12.5', depth: 'x' });
  v.points[0].lat = 'nope';
  const { problems } = make(v);
  assert.equal(problems.length, 5);
  assert.match(problems.join('|'), /nombre/);
  assert.match(problems.join('|'), /coordenadas/);
  assert.match(problems.join('|'), /altitud/);
  assert.match(problems.join('|'), /profundidad/);
  assert.match(problems.join('|'), /punto 1/);
});

test('blank point rows are ignored and a point with a name and a place is sent', () => {
  const v = f.valuesOf(place);
  v.points = [
    { kind: 'other', name: '', lat: '', lon: '', altitude: '', note: '' },
    { kind: 'access', name: ' La verja ', lat: '40,7', lon: '-3.5', altitude: '1100', note: 'cerrada' },
  ];
  const { body, problems } = make(v);
  assert.deepEqual(problems, []);
  assert.deepEqual(body.points, [
    { kind: 'access', lat: 40.7, lon: -3.5, name: 'La verja', note: 'cerrada', altitude_m: 1100 },
  ]);
});

test('the points are sent only if the person may change them, and a blank list takes them away', () => {
  const v = f.valuesOf(place);
  assert.equal('points' in make(v, ['place', 'coordinates']).body, false);
  v.points = [];
  assert.deepEqual(make(v).body.points, []);
});

test('what the type does not have is not sent', () => {
  const v = f.valuesOf({ ...place, type_id: 8 });
  v.type_id = '8';
  const { body } = make(v);
  assert.equal(body.type_id, 8);
  for (const k of ['subtype_id', 'state', 'depth_m', 'geology_id', 'technical_sheet'])
    assert.equal(k in body, false, k);
  assert.deepEqual(f.fieldsOfType(types, 9), {
    subtype: false,
    measures: false,
    sheet: true,
    state: true,
  });
  assert.deepEqual(f.fieldsOfType(types, 7), {
    subtype: true,
    measures: true,
    sheet: true,
    state: true,
  });
});

test('coordinates that are not valid are only a problem if the person may change them', () => {
  const v = f.valuesOf(place);
  v.lat = '';
  assert.equal(make(v).problems.length, 1);
  assert.deepEqual(make(v, ['place']).problems, []);
});

test('an edit on a place that changed in other fields keeps what the person wrote and takes the rest', () => {
  const base = f.valuesOf(place);
  const mine = { ...base, name: 'Cueva del Agua Fría' };
  const theirs = { ...base, altitude: '1300', description: 'Otra descripción' };
  const merged = f.merge(base, mine, theirs);
  assert.equal(merged.values.name, 'Cueva del Agua Fría');
  assert.equal(merged.values.altitude, '1300');
  assert.equal(merged.values.description, 'Otra descripción');
  assert.deepEqual(merged.taken, ['altitude', 'description']);
  assert.deepEqual(merged.conflicts, []);
});

test('a field that both changed in different ways is a conflict that keeps what the person wrote', () => {
  const base = f.valuesOf(place);
  const mine = { ...base, altitude: '1250', name: 'Mía' };
  const theirs = { ...base, altitude: '1300', name: 'Mía' };
  const merged = f.merge(base, mine, theirs);
  assert.equal(merged.values.altitude, '1250');
  assert.deepEqual(merged.conflicts, ['altitude']);
  assert.deepEqual(merged.taken, []);
});

test('a field that both changed in the same way is not a conflict, and the points go as a whole', () => {
  const base = f.valuesOf(place);
  const moved = [{ kind: 'parking', name: 'Aparcamiento', lat: '40.7', lon: '-3.6', altitude: '', note: '' }];
  const merged = f.merge(base, { ...base, altitude: '1300' }, { ...base, altitude: '1300', points: moved });
  assert.deepEqual(merged.conflicts, []);
  assert.deepEqual(merged.values.points, moved);
  assert.deepEqual(merged.taken, ['points']);
  assert.deepEqual(f.merge(base, base, base), { values: base, taken: [], conflicts: [] });
});

test('a zone is told with the ones it is in, from the most specific to the country', () => {
  assert.equal(
    f.zonePath({ name: 'Valdemanco', ancestors: [{ name: 'España' }, { name: 'Comunidad de Madrid' }, { name: 'Madrid' }] }),
    'Valdemanco, Madrid, Comunidad de Madrid, España',
  );
  assert.equal(f.zonePath({ name: 'España' }), 'España');
});

test('a new place starts as an open cavity with nothing said, and asks what the API needs', () => {
  const v = f.blankValues(types);
  assert.equal(v.type_id, '7');
  assert.equal(v.state, 'open');
  assert.equal(v.area_id, '');
  const made = f.bodyOf(v, { place: { revision: 1, editable: [] }, types, editable: ['place', 'coordinates', 'points'], isNew: true });
  assert.ok(made.problems.some((p) => /zona/.test(p)));
  assert.ok(made.problems.some((p) => /clase/.test(p)));
  assert.ok(made.problems.some((p) => /coordenadas/.test(p)));
  assert.ok(made.problems.some((p) => /nombre/.test(p)));
  assert.equal('base_revision' in made.body, false);
  const ok = f.bodyOf(
    { ...v, name: ' Cueva Nueva ', area_id: '55', subtype_id: '2', lat: '40,5', lon: '-3,7' },
    { place: { revision: 1 }, types, editable: ['place', 'coordinates', 'points'], isNew: true },
  );
  assert.deepEqual(ok.problems, []);
  assert.equal(ok.body.area_id, 55);
  assert.equal(ok.body.name, 'Cueva Nueva');
  assert.equal(ok.body.subtype_id, 2);
  assert.equal(ok.body.lat, 40.5);
});

test('the zone of an edit is the one in the form, and a change of it is merged like the rest', () => {
  const v = f.valuesOf(place);
  assert.equal(v.area_id, String(place.area_id));
  const made = f.bodyOf({ ...v, area_id: '99' }, { place, types, editable: ['place'] });
  assert.equal(made.body.area_id, 99);
  assert.equal(made.body.base_revision, place.revision);
  const merged = f.merge(v, { ...v, name: 'Mío' }, { ...v, area_id: '99' });
  assert.equal(merged.values.area_id, '99');
  assert.equal(merged.values.name, 'Mío');
  assert.deepEqual(merged.taken, ['area_id']);
});

test('an edit says the system of the cavity, or the API would take it out of it', () => {
  const v = f.valuesOf({ ...place, system_id: 4 });
  assert.equal(v.system_id, '4');
  assert.equal(f.bodyOf(v, { place, types, editable: ['place'] }).body.system_id, 4);
  assert.equal(f.bodyOf({ ...v, system_id: '' }, { place, types, editable: ['place'] }).body.system_id, undefined);
  // What is not a cavity has no system.
  const refuge = { ...place, type_id: 8 };
  assert.equal(f.bodyOf({ ...f.valuesOf(refuge), system_id: '4' }, { place: refuge, types, editable: ['place'] }).body.system_id, undefined);
  const merged = f.merge(v, { ...v, name: 'Mío' }, { ...v, system_id: '9' });
  assert.equal(merged.values.system_id, '9');
  assert.deepEqual(merged.taken, ['system_id']);
});

test('a zone to be added is checked, and its body has the kind only if it was said', () => {
  assert.notEqual(f.checkZone('', ''), '');
  assert.notEqual(f.checkZone('x'.repeat(201), ''), '');
  assert.notEqual(f.checkZone('Algarve', 'x'.repeat(61)), '');
  assert.equal(f.checkZone('Algarve', 'Región'), '');
  assert.deepEqual(f.zoneBody('7', ' Algarve ', ''), { parent_id: 7, name: 'Algarve' });
  assert.deepEqual(f.zoneBody(7, 'Algarve', ' Región '), { parent_id: 7, name: 'Algarve', kind: 'Región' });
});

test('a zone is told with what it is in, without the community when there is a province', async () => {
  const { zoneAbove, zoneChain, zoneDetail } = await import('../static/js/app/place-form.js');
  const area = {
    name: 'Valdemanco',
    kind: 'Municipio',
    ancestors: [
      { name: 'España', kind: 'País' },
      { name: 'Comunidad de Madrid', kind: 'Comunidad autónoma' },
      { name: 'Madrid', kind: 'Provincia' },
    ],
  };
  assert.equal(zoneAbove(area), 'Madrid, España');
  assert.equal(zoneDetail(area), 'Municipio · Madrid, España');
  assert.equal(zoneChain(area), 'España › Madrid › Valdemanco');
  assert.equal(zoneDetail({ name: 'España', kind: 'País', ancestors: [] }), 'País');
});
