// The base layers of the maps and the map itself. Leaflet and its clustering are copied into
// static/vendor and loaded by the page, so a page asks nobody for code, only for tiles.

const IGN = '<a href="https://www.ign.es/" target="_blank" rel="noopener">IGN</a>';
const WMTS = (path, layer) =>
  `https://www.ign.es/wmts/${path}?request=getTile&layer=${layer}&TileMatrixSet=GoogleMapsCompatible&TileMatrix={z}&TileCol={x}&TileRow={y}&format=image/jpeg`;

// The first one is the one shown. OpenStreetMap covers the world; the IGN's layers are the official ones
// of Spain (and blank elsewhere); Esri's imagery covers where PNOA does not.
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

// The colour of the marker of each state; a place that has none is grey.
export const STATE_COLORS = {
  open: '#3f8a56',
  permit_required: '#d19a1f',
  tourist: '#3a76b5',
  closed: '#a1453d',
};
export const NO_STATE_COLOR = '#8a8f87';

export const STATE_LABELS = {
  open: 'Abierta',
  permit_required: 'Hace falta permiso',
  tourist: 'Turística (de pago)',
  closed: 'Cerrada',
};

// A map in the element with the layers, the scale and the world in view until something is fitted.
export function createMap(element) {
  const L = window.L;
  const map = L.map(element, { maxZoom: 19, worldCopyJump: true }).setView([30, 0], 2);
  const layers = LAYERS.map((layer) => [
    layer.name,
    L.tileLayer(layer.url, {
      attribution: layer.attribution,
      maxNativeZoom: layer.maxNativeZoom,
      maxZoom: 19,
    }),
  ]);
  layers[0][1].addTo(map);
  L.control.layers(Object.fromEntries(layers), null, { collapsed: true }).addTo(map);
  L.control.scale({ imperial: false }).addTo(map);
  return map;
}
