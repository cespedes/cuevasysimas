// The logic of the systems of cavities (static/js/app/systems.js). Run it with `node --test internal/publicsite/jstest/*.test.mjs`.
import assert from 'node:assert/strict';
import test from 'node:test';

assert.equal(typeof window, 'undefined');
assert.equal(typeof document, 'undefined');
const s = await import('../static/js/app/systems.js');

const place = (id, name, extra = {}) => ({ id, name, kind: 'cave', type_name: 'Cavidad', subtype: 'Cueva', where: 'Valdemanco, Madrid', ...extra });
const system = {
  id: 1,
  name: 'Sistema de Ávila',
  places: [place(10, 'Cueva Honda'), place(11, 'Sima del Cuervo')],
  created_by: 'Ana',
  created_at: '2026-03-01T10:00:00Z',
  updated_by: 'Moni',
  updated_at: '2026-03-02T18:30:00Z',
};
const empty = { id: 2, name: 'Vacío', places: [], created_by: 'Ana', created_at: '2026-03-01T10:00:00Z', updated_by: 'Ana', updated_at: '2026-03-01T10:00:00Z' };

test('a search looks in the name of the system and of its cavities, without accents', () => {
  const ids = (q) => s.filterSystems([system, empty], q).map((x) => x.id);
  assert.deepEqual(ids(''), [1, 2]);
  assert.deepEqual(ids('avila'), [1]);
  assert.deepEqual(ids('cuervo'), [1]);
  assert.deepEqual(ids('honda sima'), [1]);
  assert.deepEqual(ids('vacio'), [2]);
  assert.deepEqual(ids('nada'), []);
});

test('the counts say how many there are', () => {
  assert.equal(s.countLine(0, 0), 'Todavía no hay ningún sistema.');
  assert.equal(s.countLine(0, 3), 'Ningún sistema coincide con la búsqueda.');
  assert.equal(s.countLine(2, 3), '2 de 3 sistemas');
  assert.equal(s.cavityCount(empty), 'Todavía sin cavidades');
  assert.equal(s.cavityCount({ places: [1] }), '1 cavidad');
  assert.equal(s.cavityCount(system), '2 cavidades');
});

test('a system needs a name, and no description is none', () => {
  assert.match(s.checkSystem({ name: '   ' }), /nombre/);
  assert.match(s.checkSystem({ name: 'x'.repeat(201) }), /demasiado largo/);
  assert.equal(s.checkSystem({ name: 'Sistema' }), '');
  assert.deepEqual(s.systemBody({ name: ' Sistema ', description: '  ' }), { name: 'Sistema', description: null });
  assert.deepEqual(s.systemBody({ name: 'S', description: ' Texto ' }), { name: 'S', description: 'Texto' });
});

test('only a cavity that is not already here may be put in, and one that is elsewhere says so', () => {
  const places = [
    place(10, 'Cueva Honda'),
    place(12, 'Cueva Nueva'),
    place(13, 'Sima Ajena', { system_id: 9, system: 'Otro sistema' }),
    place(14, 'Refugio', { kind: 'shelter', type_name: 'Refugio', subtype: undefined }),
    place(15, 'Ya aquí', { system_id: 1, system: 'Sistema de Ávila' }),
  ];
  const choices = s.cavityChoices(places, system);
  assert.deepEqual(choices.map((c) => c.id), [12, 13, 15]);
  assert.equal(choices[1].system, 'Otro sistema');
  assert.equal(choices[2].system, null);
  assert.match(choices[1].label, /^Sima Ajena — Cueva \(Valdemanco, Madrid\) · en «Otro sistema»$/);
});

test('what is written means the cavity of the list, by its label or by its name if that is only one', () => {
  const choices = s.cavityChoices([place(12, 'Cueva Nueva'), place(13, 'Cueva Vieja'), place(16, 'Cueva Vieja', { where: 'Otro sitio' })], system);
  assert.equal(s.resolveChoice(choices, choices[0].label).id, 12);
  assert.equal(s.resolveChoice(choices, ' cueva nueva ').id, 12);
  assert.equal(s.resolveChoice(choices, 'Cueva Vieja'), null);
  assert.equal(s.resolveChoice(choices, choices[2].label).id, 16);
  assert.equal(s.resolveChoice(choices, ''), null);
  assert.equal(s.resolveChoice(choices, 'nada'), null);
});

test('the API takes the cavities whole: one more, or one less', () => {
  assert.deepEqual(s.idsWith(system, 12), [10, 11, 12]);
  assert.deepEqual(s.idsWith(system, 10), [10, 11]);
  assert.deepEqual(s.idsWithout(system, 10), [11]);
  assert.deepEqual(s.idsWithout(system, 99), [10, 11]);
});

test('the authorship says who made it and, if it changed, who changed it last', () => {
  assert.equal(s.authorship(empty), 'Creado por Ana el 1 de marzo de 2026, 11:00.');
  assert.equal(s.authorship(system), 'Creado por Ana el 1 de marzo de 2026, 11:00. Último cambio de Moni el 2 de marzo de 2026, 19:30.');
});
