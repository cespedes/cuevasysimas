import { createBaseMap, STATE_LABELS } from './shared/map-base.js';
import { placeMarker, placePopup, pointMarker } from './shared/map-places.js';

// The maps of the public site. They improve the pages, which already say everything: with no script
// the home page lists the places and a place page shows its coordinates. What a place says is data
// written by people, so it only ever goes into the page as text, never as markup.

const L = window.L;

function createMap(element) {
  return createBaseMap(L, element).map;
}

// For a person who is signed in, the map of the home page also has the points of the OpenStreetMap mirror (a layer for each category in
// the selector of layers) and the magnifier that looks for them by name, as the map of the application has. They are the application's
// own pieces, loaded only then: a visitor never asks for them, nor for the API.
async function addOpenStreetMap(map, layersControl, note) {
  const [{ createOsmLayer }, { addSearchControl }, { offerOnMapClick }, { createSiteHost }] =
    await Promise.all([
      import('./app/osm-layer.js'),
      import('./app/map-search.js'),
      import('./app/map-offer.js'),
      import('./app/site-host.js'),
    ]);
  const host = createSiteHost();
  addSearchControl(L, map, host);
  offerOnMapClick(L, map, {
    label: 'Crear un lugar aquí',
    open: (point) => host.go(host.link('new', point)),
  });
  createOsmLayer(L, map, host, {
    note,
    layersControl,
    onUse: (element) => host.go(host.link('new', { osm: `${element.type}/${element.id}` })),
  }).refresh();
}

function el(tag, className, text) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text !== undefined) node.textContent = text;
  return node;
}

function typeLabel(place) {
  return place.subtype || place.type;
}

function marker(place) {
  return placeMarker(L, { ...place.coordinates, state: place.state });
}

function popup(place) {
  return placePopup({
    name: place.name,
    href: place.url,
    typeLabel: typeLabel(place),
    state: place.state,
    where: place.where,
  });
}

// The address of the page of a place is made by the server (names and numbers), and the list says only
// the number, so the page is found from it: the server redirects to the current spelling.
function withURL(place) {
  return { ...place, url: `/lugares/${place.id}` };
}

async function initHome(root) {
  const form = root.querySelector('form.search');
  const input = root.querySelector('#q');
  const status = root.querySelector('#results-count');
  const list = root.querySelector('#results-list');
  const fallback = root.querySelector('#results-fallback');
  const mapElement = root.querySelector('#map');
  if (!form || !input || !status || !list || !mapElement) return;
  fallback?.remove();
  list.hidden = false;

  const base = createBaseMap(L, mapElement);
  const map = base.map;
  if (root.hasAttribute('data-osm')) {
    const note = el('p', 'muted');
    note.hidden = true;
    status.after(note);
    addOpenStreetMap(map, base.layersControl, note).catch(() => note.remove());
  }
  const cluster = L.markerClusterGroup({ showCoverageOnHover: false, maxClusterRadius: 45 });
  map.addLayer(cluster);
  const query = new URLSearchParams(location.search);
  const zone = query.get('zone');

  let places = [];
  const markers = new Map();

  const MAX_ROWS = 100;
  function render() {
    const bounds = map.getBounds();
    const inView = places.filter(
      (p) => p.coordinates && bounds.contains([p.coordinates.lat, p.coordinates.lon]),
    );
    const without = places.filter((p) => !p.coordinates).length;
    list.replaceChildren();
    for (const place of inView.slice(0, MAX_ROWS)) {
      const item = el('li', 'result');
      const link = el('a', 'result-name', place.name);
      link.href = place.url;
      item.append(link);
      const meta = [typeLabel(place), place.where].filter(Boolean).join(' · ');
      item.append(el('div', 'result-meta', meta));
      if (place.state) {
        item.append(el('span', `badge badge-${place.state}`, STATE_LABELS[place.state] || ''));
      }
      item.addEventListener('mouseenter', () => markers.get(place.id)?.setStyle({ radius: 11 }));
      item.addEventListener('mouseleave', () => markers.get(place.id)?.setStyle({ radius: 8 }));
      link.addEventListener('click', (event) => {
        // A click on the name shows it on the map first; the link is for opening the page.
        if (event.metaKey || event.ctrlKey || event.shiftKey) return;
        event.preventDefault();
        const m = markers.get(place.id);
        map.setView(m.getLatLng(), Math.max(map.getZoom(), 14));
        m.openPopup();
      });
      list.append(item);
    }
    if (places.length === 0) {
      status.textContent = 'No hay ningún lugar que coincida con la búsqueda.';
      return;
    }
    let text = `${inView.length} en esta zona del mapa, de ${places.length} resultados`;
    if (inView.length > MAX_ROWS) text += ` (se muestran ${MAX_ROWS}: acerca el mapa)`;
    if (without) text += `. ${without} sin ubicación pública`;
    status.textContent = `${text}.`;
  }

  function show(found, { fit }) {
    places = found.map(withURL);
    cluster.clearLayers();
    markers.clear();
    for (const place of places) {
      if (!place.coordinates) continue;
      const m = marker(place);
      m.bindPopup(() => popup(place));
      markers.set(place.id, m);
      cluster.addLayer(m);
    }
    const located = [...markers.values()].map((m) => m.getLatLng());
    if (fit && located.length > 0)
      map.fitBounds(L.latLngBounds(located), { padding: [30, 30], maxZoom: 14 });
    render();
  }

  async function load({ fit }) {
    const params = new URLSearchParams();
    if (input.value.trim()) params.set('q', input.value.trim());
    if (zone) params.set('zone', zone);
    status.textContent = 'Cargando…';
    try {
      const response = await fetch(`/lugares.json?${params}`, {
        headers: { Accept: 'application/json' },
      });
      if (!response.ok) throw new Error(String(response.status));
      show(await response.json(), { fit });
    } catch {
      status.textContent =
        'No se han podido cargar los lugares. Inténtalo de nuevo en unos minutos.';
    }
  }

  map.on('moveend', render);
  form.addEventListener('submit', (event) => {
    event.preventDefault();
    const url = new URL(location.href);
    if (input.value.trim()) url.searchParams.set('q', input.value.trim());
    else url.searchParams.delete('q');
    history.replaceState(null, '', url);
    load({ fit: true });
  });
  await load({ fit: true });
}

function initPlace(element) {
  let data;
  try {
    data = JSON.parse(element.dataset.map || '');
  } catch {
    return;
  }
  const map = createMap(element);
  const here = placeMarker(L, data, { radius: 9 }).addTo(map);
  here.bindTooltip(data.name, { permanent: false });
  const points = [[data.lat, data.lon]];
  for (const point of data.points || []) {
    pointMarker(L, point).addTo(map);
    points.push([point.lat, point.lon]);
  }
  if (points.length > 1) map.fitBounds(L.latLngBounds(points), { padding: [30, 30], maxZoom: 16 });
  else map.setView(points[0], 14);
}

const home = document.querySelector('#home');
if (home) initHome(home);
const place = document.querySelector('#place-map');
if (place) initPlace(place);
