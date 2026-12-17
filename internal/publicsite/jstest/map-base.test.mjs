// The base of the maps (static/js/shared/map-base.js) has to work with nothing but Leaflet: the clients that
// keep a copy of it do not have the rest of the page. Run it with `node --test internal/publicsite/jstest/*.test.mjs`.
import assert from 'node:assert/strict';
import test from 'node:test';

// Nothing of a browser exists here: if the module touched the page or the storage on being loaded, this
// import would fail.
assert.equal(typeof window, 'undefined');
assert.equal(typeof document, 'undefined');
assert.equal(typeof localStorage, 'undefined');
const base = await import('../static/js/shared/map-base.js');

// A Leaflet that only remembers what it was asked.
function fakeLeaflet() {
  const calls = { shown: [], layers: null, scale: null, view: null, handlers: {} };
  const chain = (value) => ({ addTo: () => value });
  const map = {
    setView(center, zoom) {
      calls.view = { center, zoom };
      return map;
    },
    on(name, handler) {
      calls.handlers[name] = handler;
    },
  };
  const L = {
    map: (element, options) => {
      calls.element = element;
      calls.options = options;
      return map;
    },
    tileLayer: (url, options) => ({
      url,
      options,
      addTo() {
        calls.shown.push(url);
        return this;
      },
    }),
    control: {
      layers: (baseLayers, overlays, options) => {
        calls.layers = { names: Object.keys(baseLayers), overlays, options };
        return { ...chain(null), addTo: () => ({ id: 'control' }) };
      },
    },
  };
  L.control.scale = (options) => {
    calls.scale = options;
    return chain(null);
  };
  return { L, calls };
}

test('the layers have each what a map needs, and the ids are distinct', () => {
  assert.equal(new Set(base.LAYERS.map((l) => l.id)).size, base.LAYERS.length);
  for (const layer of base.LAYERS) {
    assert.match(layer.url, /^https:\/\//);
    assert.match(layer.url, /\{z\}/);
    assert.ok(layer.name && layer.attribution && layer.maxNativeZoom > 0, layer.id);
  }
  assert.equal(base.LAYERS[0].id, 'osm');
});

test('every state has a name and a colour, and one that has none is grey', () => {
  assert.deepEqual(Object.keys(base.STATE_LABELS), Object.keys(base.STATE_COLORS));
  for (const state of Object.keys(base.STATE_COLORS)) {
    assert.equal(base.stateColor(state), base.STATE_COLORS[state]);
  }
  assert.equal(base.stateColor(undefined), base.NO_STATE_COLOR);
  assert.equal(base.stateColor('nothing'), base.NO_STATE_COLOR);
});

test('a map shows the first layer, with the world in view, the layers and the scale', () => {
  const { L, calls } = fakeLeaflet();
  const { map, layersControl } = base.createBaseMap(L, 'element');
  assert.ok(map);
  assert.deepEqual(layersControl, { id: 'control' });
  assert.deepEqual(calls.view, base.WORLD_VIEW);
  assert.deepEqual(calls.shown, [base.LAYERS[0].url]);
  assert.deepEqual(calls.layers.names, base.LAYERS.map((l) => l.name));
  assert.equal(calls.layers.options.collapsed, true);
  assert.deepEqual(calls.scale, { imperial: false });
  assert.equal(calls.options.worldCopyJump, true);
});

test('the page chooses the layer and the view, and a layer that is not there is the first', () => {
  const topo = base.LAYERS.find((l) => l.id === 'topo');
  let { L, calls } = fakeLeaflet();
  base.createBaseMap(L, 'element', { layer: 'topo', view: { center: [40.2, -3.7], zoom: 6 } });
  assert.deepEqual(calls.shown, [topo.url]);
  assert.deepEqual(calls.view, { center: [40.2, -3.7], zoom: 6 });
  ({ L, calls } = fakeLeaflet());
  base.createBaseMap(L, 'element', { layer: 'nothing' });
  assert.deepEqual(calls.shown, [base.LAYERS[0].url]);
});

test('choosing another layer says which, with the control, for a page that remembers it', () => {
  const { L, calls } = fakeLeaflet();
  assert.equal(calls.handlers.baselayerchange, undefined);
  const chosen = [];
  base.createBaseMap(L, 'element', { onLayerChange: (id, control) => chosen.push([id, control]) });
  const satellite = base.LAYERS.find((l) => l.id === 'satellite');
  calls.handlers.baselayerchange({ name: satellite.name });
  calls.handlers.baselayerchange({ name: 'not a layer' });
  assert.deepEqual(chosen, [['satellite', { id: 'control' }]]);

  const none = fakeLeaflet();
  base.createBaseMap(none.L, 'element');
  assert.equal(none.calls.handlers.baselayerchange, undefined, 'no handler if nobody asked');
});
