// What the maps draw of a place (static/js/shared/map-places.js) has to work with nothing but Leaflet and the
// nodes that the page can make. Run it with `node --test internal/publicsite/jstest/*.test.mjs`.
import assert from 'node:assert/strict';
import test from 'node:test';

assert.equal(typeof window, 'undefined');
assert.equal(typeof document, 'undefined');
const places = await import('../static/js/shared/map-places.js');
const base = await import('../static/js/shared/map-base.js');

// A Leaflet that only remembers what it was asked.
function fakeLeaflet() {
  const made = [];
  const L = {
    circleMarker(latlng, options) {
      const marker = {
        latlng,
        options,
        tooltips: [],
        bindTooltip(text) {
          marker.tooltips.push(text);
          return marker;
        },
      };
      made.push(marker);
      return marker;
    },
  };
  return { L, made };
}

// The nodes of a page, as far as a popup makes them.
function fakeDocument() {
  return {
    createElement(tag) {
      const node = {
        tag,
        className: '',
        textContent: '',
        children: [],
        append(...kids) {
          node.children.push(...kids);
        },
      };
      return node;
    },
  };
}

test('the marker of a place is a dot of the colour of its state, and a click on it stays with it', () => {
  const { L, made } = fakeLeaflet();
  const marker = places.placeMarker(L, { lat: 40.5, lon: -3.5, state: 'permit_required' });
  assert.equal(marker, made[0]);
  assert.deepEqual(marker.latlng, [40.5, -3.5]);
  assert.equal(marker.options.fillColor, base.STATE_COLORS.permit_required);
  assert.equal(marker.options.radius, 8);
  assert.equal(marker.options.bubblingMouseEvents, false);
  assert.equal(places.placeMarker(L, { lat: 0, lon: 0 }).options.fillColor, base.NO_STATE_COLOR);
  assert.equal(places.placeMarker(L, { lat: 0, lon: 0 }, { radius: 9 }).options.radius, 9);
});

test('the other points of a place have the kind in words, and the place when there are several', () => {
  assert.equal(places.pointLabel({ kind: 'parking', name: 'Junto a la ermita' }), 'Aparcamiento: Junto a la ermita');
  assert.equal(places.pointLabel({ kind: 'access' }), 'Acceso');
  assert.equal(places.pointLabel({ kind: 'access', name: 'Verja' }, 'Cueva del Agua'), 'Acceso: Verja (Cueva del Agua)');
  assert.equal(places.pointLabel({ kind: 'unknown', name: 'x' }), 'unknown: x', 'a kind that is not known is said as it is');
  const { L } = fakeLeaflet();
  const marker = places.pointMarker(L, { kind: 'waypoint', name: 'Collado', lat: 1, lon: 2 });
  assert.deepEqual(marker.latlng, [1, 2]);
  assert.equal(marker.options.radius, 6);
  assert.equal(marker.options.fillColor, places.POINT_COLOR);
  assert.deepEqual(marker.tooltips, ['Punto de paso: Collado']);
  assert.equal(
    places.pointMarker(L, { kind: 'other', lat: 1, lon: 2 }, { of: 'La Cueva' }).tooltips[0],
    'Otro (La Cueva)',
  );
  for (const kind of Object.keys(places.POINT_KIND_LABELS)) assert.ok(places.POINT_KIND_LABELS[kind], kind);
});

test('the popup of a place says its name, what it is with its state, and where, as text', () => {
  globalThis.document = fakeDocument();
  try {
    const box = places.placePopup({
      name: '<b>Cueva</b> del "Agua"',
      href: '/lugares/7',
      typeLabel: 'Cueva',
      state: 'open',
      where: 'Valdemaqueda',
    });
    assert.equal(box.className, 'popup');
    const [link, type, where] = box.children;
    assert.equal(link.tag, 'a');
    assert.equal(link.href, '/lugares/7');
    assert.equal(link.textContent, '<b>Cueva</b> del "Agua"', 'what a person wrote is text, not markup');
    assert.equal(type.textContent, `Cueva · ${base.STATE_LABELS.open}`);
    assert.equal(where.textContent, 'Valdemaqueda');

    const bare = places.placePopup({ name: 'Sima', href: '/lugares/8', typeLabel: 'Sima' });
    assert.equal(bare.children.length, 2, 'no place, no line for it');
    assert.equal(bare.children[1].textContent, 'Sima', 'no state, nothing after the type');
  } finally {
    delete globalThis.document;
  }
});
