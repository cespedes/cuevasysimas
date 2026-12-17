// The logic of the moderation page (static/js/app/moderation.js). Run it with `node --test internal/publicsite/jstest/*.test.mjs`.
import assert from 'node:assert/strict';
import test from 'node:test';

assert.equal(typeof window, 'undefined');
assert.equal(typeof document, 'undefined');
const m = await import('../static/js/app/moderation.js');

test('the address says which view is asked for', () => {
  assert.deepEqual(m.viewOf(''), { kind: 'open' });
  assert.deepEqual(m.viewOf('?ver=cerrados'), { kind: 'closed' });
  assert.deepEqual(m.viewOf('?ver=cambios'), { kind: 'changes' });
  assert.deepEqual(m.viewOf('?persona=12'), { kind: 'person', id: 12 });
  assert.deepEqual(m.viewOf('?persona=12&ver=cambios'), { kind: 'person', id: 12 });
  assert.deepEqual(m.viewOf('?persona=abc'), { kind: 'open' });
  assert.deepEqual(m.viewOf('?persona=-3'), { kind: 'open' });
  assert.deepEqual(m.viewOf('?persona=12x'), { kind: 'open' });
  assert.deepEqual(m.viewOf('?ver=otra'), { kind: 'open' });
});

test('a date is told as it is read here', () => {
  assert.equal(m.formatWhen('2026-01-02T15:04:05Z', 'UTC'), '02/01/2026 15:04');
  assert.equal(m.formatWhen('2026-01-02T00:04:05Z', 'UTC'), '02/01/2026 00:04');
  assert.equal(m.formatWhen('nonsense', 'UTC'), '');
  assert.equal(m.formatWhen(undefined, 'UTC'), '');
});

test('a report tells who and when, and the others of the place only while it is open', () => {
  const open = m.describeReport(
    { id: 1, place_id: 5, place_name: 'X', reporter_id: 9, reporter: 'Ana', reason: 'Mal', created_at: '2026-01-02T15:04:00Z', open: true, other_open: 2 },
    'UTC',
  );
  assert.equal(open.others, 2);
  assert.equal(open.when, '02/01/2026 15:04');
  assert.equal(open.closedWhen, '');
  const closed = m.describeReport(
    { id: 1, place_id: 5, place_name: 'X', reporter_id: 9, reporter: 'Ana', reason: 'Mal', created_at: '2026-01-02T15:04:00Z', open: false, other_open: 2, resolved_at: '2026-01-03T10:00:00Z', resolved_by: 'Moda', resolution: 'Hecho' },
    'UTC',
  );
  assert.equal(closed.others, 0);
  assert.equal(closed.closedWhen, '03/01/2026 10:00');
  assert.equal(closed.closedBy, 'Moda');
  assert.equal(closed.resolution, 'Hecho');
});

test('a change is told with the kind in words', () => {
  const c = m.describeChange({ place_id: 5, place_name: 'X', number: 3, author_id: 9, author: 'Ana', created_at: '2026-01-02T15:04:00Z', kind: 'revert' }, 'UTC');
  assert.equal(c.kind, 'restauración');
  assert.equal(c.summary, '');
  assert.equal(m.describeChange({ kind: 'weird' }, 'UTC').kind, 'weird');
});

test('what an undo did is told, and what is left to look at is told why', () => {
  const u = m.describeUndone(
    { restored: [{ place_id: 1, place_name: 'A' }], skipped: [{ place_id: 2, place_name: 'B', reason: 'changed_since' }, { place_id: 3, place_name: 'C', reason: 'created' }], unchanged: 2, files_removed: 1 },
    24,
  );
  assert.equal(u.summary, 'Últimas 24 horas: 1 lugares restaurados, 2 ya estaban como antes, 2 sin tocar, 1 ficheros quitados.');
  assert.equal(u.skipped[0].why, 'otra persona lo ha cambiado después');
  assert.match(u.skipped[1].why, /creó esta persona/);
  assert.equal(m.describeUndone({ restored: [], skipped: [], unchanged: 0, files_removed: 0 }, 1).summary, 'Últimas 1 horas: 0 lugares restaurados.');
});

test('only a person of the site who is not suspended nor a moderator may be suspended', () => {
  assert.deepEqual(m.personActions({ site: true }), { canSuspend: true, canReinstate: false });
  assert.deepEqual(m.personActions({ site: true, suspended: true }), { canSuspend: false, canReinstate: true });
  assert.equal(m.personActions({ site: true, moderator: true }).canSuspend, false);
  assert.equal(m.personActions({ site: false }).canSuspend, false);
});

test('the reason and the note are checked before they are sent', () => {
  assert.notEqual(m.checkReason(''), '');
  assert.notEqual(m.checkReason(' ab '), '');
  assert.equal(m.checkReason('abc'), '');
  assert.notEqual(m.checkReason('x'.repeat(501)), '');
  assert.equal(m.checkNote(''), '');
  assert.equal(m.checkNote('x'.repeat(500)), '');
  assert.notEqual(m.checkNote('x'.repeat(501)), '');
});

test('the periods that may be undone are those of the API', () => {
  assert.deepEqual(m.UNDO_WINDOWS.map((w) => w.hours), [1, 24, 168]);
});
