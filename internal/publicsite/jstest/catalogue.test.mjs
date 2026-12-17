// The logic of the pages of the reference data and the zones (static/js/app/catalogue.js). Run it with `node --test internal/publicsite/jstest/*.test.mjs`.
import assert from 'node:assert/strict';
import test from 'node:test';

assert.equal(typeof window, 'undefined');
const c = await import('../static/js/app/catalogue.js');

test('a name has to be there and not too long', () => {
  assert.match(c.checkName('  '), /Escribe/);
  assert.match(c.checkName('x'.repeat(201)), /largo/);
  assert.equal(c.checkName(' Caliza '), '');
  assert.match(c.checkKind(''), /clase/);
  assert.match(c.checkKind('x'.repeat(61)), /larga/);
  assert.equal(c.checkKind('Valle'), '');
});

test('the fixed types and the ones with places cannot be deleted, and the reason is said', () => {
  assert.equal(c.whyNotDelete({ kind: 'cave', place_count: 0 }), 'Es un tipo fijo');
  assert.equal(c.whyNotDelete({ kind: 'general', place_count: 1 }), 'Tiene un lugar');
  assert.equal(c.whyNotDelete({ kind: 'general', place_count: 3 }), 'Tiene 3 lugares');
  assert.equal(c.whyNotDelete({ id: 1, place_count: 0 }), '');
  assert.equal(c.isFixed({ kind: 'canyon' }), true);
  assert.equal(c.isFixed({}), false);
});

test('only a type says whether its places have a state', () => {
  assert.deepEqual(c.addBody('types', ' Refugio ', true), { name: 'Refugio', has_state: true });
  assert.deepEqual(c.addBody('types', 'x', false), { name: 'x', has_state: false });
  assert.deepEqual(c.addBody('geologies', ' Sal ', true), { name: 'Sal' });
});

test('a zone is said with what it is, where it is and what is in it', () => {
  const zone = { kind: 'Municipio', child_count: 0, place_count: 2, ancestors: [{ name: 'España' }, { name: 'Madrid' }] };
  assert.equal(c.zoneLine(zone), 'Municipio · Madrid, España · 0 zonas dentro · 2 lugares');
  assert.equal(c.zoneLine({ kind: 'País', child_count: 1, place_count: 1 }), 'País · sin zona encima · 1 zona dentro · 1 lugar');
  assert.equal(c.whyNotDeleteZone({ child_count: 1, place_count: 0 }), 'Tiene otras zonas dentro');
  assert.equal(c.whyNotDeleteZone({ child_count: 0, place_count: 2 }), 'Tiene lugares');
  assert.equal(c.whyNotDeleteZone({ child_count: 0, place_count: 0 }), '');
});

test('the bodies of a rename and of a move say what is kept', () => {
  assert.deepEqual(c.renameZoneBody(' Valle ', ' Comarca '), { name: 'Valle', kind: 'Comarca' });
  const zone = { name: 'Valle', kind: 'Comarca' };
  assert.deepEqual(c.moveZoneBody(zone, '7'), { name: 'Valle', kind: 'Comarca', parent_id: 7 });
  assert.deepEqual(c.moveZoneBody(zone, ''), { name: 'Valle', kind: 'Comarca', parent_id: null });
});
