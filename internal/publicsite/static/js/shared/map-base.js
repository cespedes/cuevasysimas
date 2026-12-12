// The base of the maps of the places: the layers of tiles, the states of a place with their colours and
// their names, and the map with its layers and its scale.
//
// This file is shared: the catalogue keeps it and the clients that draw the same maps (the intranet of the
// club) keep a copy of it, so it asks for nothing of the page that uses it. It does not load Leaflet (the page
// gives `L`), nor touch the page apart from what Leaflet does in the element it is given, nor keep anything in
// the browser, nor ask anything of the network apart from tiles. What a page adds to the map (what it
// remembers, how it searches, its markers) is its own.

const IGN = '<a href="https://www.ign.es/" target="_blank" rel="noopener">IGN</a>';
const WMTS = (path, layer) =>
  `https://www.ign.es/wmts/${path}?request=getTile&layer=${layer}&TileMatrixSet=GoogleMapsCompatible&TileMatrix={z}&TileCol={x}&TileRow={y}&format=image/jpeg`;

// The base layers. OpenStreetMap covers the world; the IGN's layers are the official ones of Spain (and blank
// elsewhere) and free to use with their credit; Esri's imagery covers where PNOA does not. The first one is the
// one a map shows unless the page asks for another.
export const LAYERS = [
  {
    id: 'osm',
    name: 'OpenStreetMap',
    url: 'https://tile.openstreetmap.org/{z}/{x}/{y}.png',
    attribution:
      '© <a href="https://www.openstreetmap.org/copyright" target="_blank" rel="noopener">OpenStreetMap</a>',
    maxNativeZoom: 19,
  },
  {
    id: 'topo',
    name: 'Topográfico (IGN, España)',
    url: WMTS('mapa-raster', 'MTN'),
    attribution: `Mapa © ${IGN}`,
    maxNativeZoom: 17,
  },
  {
    id: 'satellite',
    name: 'Satélite (PNOA, España)',
    url: WMTS('pnoa-ma', 'OI.OrthoimageCoverage'),
    attribution: `Ortofotos PNOA © ${IGN}`,
    maxNativeZoom: 19,
  },
  {
    id: 'world',
    name: 'Satélite (mundial, Esri)',
    url: 'https://server.arcgisonline.com/ArcGIS/rest/services/World_Imagery/MapServer/tile/{z}/{y}/{x}',
    attribution:
      'Imágenes © <a href="https://www.esri.com/" target="_blank" rel="noopener">Esri</a>, Vantor, Earthstar Geographics y la comunidad de usuarios de GIS',
    maxNativeZoom: 18,
  },
];

// The state of a place says under which conditions it can be visited. These are its names, and the colour of
// its marker, which is the one of its badge; a place that has no state is grey.
export const STATE_LABELS = {
  open: 'Abierta',
  permit_required: 'Hace falta permiso',
  tourist: 'Turística (de pago)',
  closed: 'Cerrada',
};
export const STATE_COLORS = {
  open: '#3f8a56',
  permit_required: '#d19a1f',
  tourist: '#3a76b5',
  closed: '#a1453d',
};
export const NO_STATE_COLOR = '#8a8f87';

export function stateColor(state) {
  return STATE_COLORS[state] || NO_STATE_COLOR;
}

// Where a map is looking until the page fits something in it: the world.
export const WORLD_VIEW = { center: [30, 0], zoom: 2 };

// A map in the element with the layers and the scale. `L` is Leaflet. Options: `layer`, the id of the layer to
// show (the first one if it is not one of ours), `view`, as WORLD_VIEW, and `onLayerChange`, called with the id
// of the layer and the control of layers when somebody chooses another, for a page that remembers it.
// Answers the map and the control of layers.
export function createBaseMap(L, element, { layer, view = WORLD_VIEW, onLayerChange } = {}) {
  const map = L.map(element, { maxZoom: 19, worldCopyJump: true }).setView(view.center, view.zoom);
  const tiles = new Map(
    LAYERS.map((l) => [
      l.id,
      L.tileLayer(l.url, {
        attribution: l.attribution,
        maxNativeZoom: l.maxNativeZoom,
        maxZoom: 19,
      }),
    ]),
  );
  tiles.get(tiles.has(layer) ? layer : LAYERS[0].id).addTo(map);
  const layersControl = L.control
    .layers(Object.fromEntries(LAYERS.map((l) => [l.name, tiles.get(l.id)])), null, {
      collapsed: true,
    })
    .addTo(map);
  L.control.scale({ imperial: false }).addTo(map);
  if (onLayerChange) {
    map.on('baselayerchange', (event) => {
      const found = LAYERS.find((l) => l.name === event.name);
      if (found) onLayerChange(found.id, layersControl);
    });
  }
  return { map, layersControl };
}
