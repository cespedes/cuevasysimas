// The logic of the panel of who a place is granted to (static/js/app/grants.js). Run it with `node --test internal/publicsite/jstest/*.test.mjs`.
import assert from 'node:assert/strict';
import test from 'node:test';
import * as g from '../static/js/app/grants.js';

test('a principal is made from a kind, an issuer and a name, or is not', () => {
  assert.equal(g.principalOf('group', 'club', 'socios'), 'group:club/socios');
  assert.equal(g.principalOf('role', ' club ', ' junta '), 'role:club/junta');
  assert.equal(g.principalOf('org', 'club', ''), 'org:club');
  assert.equal(g.principalOf('group', 'club', ''), null);
  assert.equal(g.principalOf('group', 'a/b', 'x'), null);
  assert.equal(g.principalOf('group', '', 'x'), null);
  assert.equal(g.principalOf('person', 'club', 'x'), null);
  assert.equal(g.principalOf('group', 'club', 'x'.repeat(300)), null);
});

test('a principal is described for the person who reads it', () => {
  assert.equal(g.describePrincipal('group:club/socios').label, 'Grupo «socios» de club');
  assert.equal(g.describePrincipal('role:club/admin').label, 'Rol «admin» de club');
  assert.equal(g.describePrincipal('org:club').label, 'Todas las personas de club');
  assert.equal(g.describePrincipal('person:club:abc').label, 'Una persona (de club)');
  assert.equal(g.describePrincipal('person:club:abc').kind, 'person');
});

test('a grant is added in order, and its level changed if the principal is already there', () => {
  let list = [{ principal: 'role:club/admin', level: 'manage' }];
  list = g.withGrant(list, { principal: 'group:club/socios', level: 'edit' });
  assert.deepEqual(
    list.map((x) => x.principal),
    ['group:club/socios', 'role:club/admin'],
  );
  list = g.withGrant(list, { principal: 'group:club/socios', level: 'see' });
  assert.equal(list.length, 2);
  assert.equal(list[0].level, 'see');
  assert.deepEqual(g.withoutGrant(list, 'group:club/socios'), [{ principal: 'role:club/admin', level: 'manage' }]);
});

test('what is wrong with adding a grant is said', () => {
  assert.match(g.checkNewGrant([], 'group', 'club', ''), /nombre/);
  assert.match(g.checkNewGrant([], 'org', '', ''), /organización/);
  assert.equal(g.checkNewGrant([], 'group', 'club', 'socios'), '');
  const full = Array.from({ length: g.MAX_GRANTS }, (_, i) => ({ principal: `group:club/g${i}`, level: 'see' }));
  assert.match(g.checkNewGrant(full, 'group', 'club', 'otro'), /como mucho/);
  assert.equal(g.checkNewGrant(full, 'group', 'club', 'g1'), ''); // changing one that is there is not adding
});
