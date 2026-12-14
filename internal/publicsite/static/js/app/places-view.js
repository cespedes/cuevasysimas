import { formatDistance } from '../shared/bearing.js';
import { createBaseMap, STATE_LABELS } from '../shared/map-base.js';
import { placeMarker, placePopup } from '../shared/map-places.js';
import { fill, h } from './dom.js';
import { messageFor } from './messages.js';
import {
  COLUMNS,
  columnKeys,
  countLine,
  distanceOf,
  filterOptions,
  filterPlaces,
  isLocated,
  sortPlaces,
} from './places-list.js';
import { offerOnMapClick } from './map-offer.js';
import { addSearchControl } from './map-search.js';
import { createOsmLayer } from './osm-layer.js';
import { showPosition, userPosition } from './position.js';

// The list of places and their map, for a person who is signed in: it asks the API for the places that the person may
// see, and filters and sorts them in the page. `L` is Leaflet, which the page loads; the host gives the API and the
// address of the page of a place. Whatever comes from the API goes in as text, never as markup.

const typeLabel = (p) => p.subtype || p.type_name;

// How close the map is brought to the person when it starts on them.
const POSITION_ZOOM = 12;

async function mountPlaces(root, host, L) {
  fill(root, h('p', { class: 'muted', role: 'status', text: 'Cargando…' }));
  let all;
  try {
    all = await host.api('GET', '/places');
  } catch (e) {
    fill(root, h('p', { class: 'error', role: 'alert', text: messageFor(e) }));
    return;
  }

  // Whoever may look at the mirror of OpenStreetMap has its points on the map (`can.manage_osm` of /me).
  const can = (await host.api('GET', '/me').catch(() => null))?.can ?? {};
  const manageOsm = Boolean(can.manage_osm);
  const filters = { q: '', typeId: '', subtypeId: '', state: '' };
  let sortKey = 'name';
  let descending = false;
  let view = 'list';
  let map;
  let cluster;
  let fitted = false;
  // Where the person is, once the browser says so (it asks them first, so it may come late): the list then has its distance and
  // the map starts on them. `settled` is whether the view of the map is already somebody's choice (they moved it or filtered the
  // places), which a position that arrives late does not undo.
  let here = null;
  let settled = false;

  const search = h('input', {
    id: 'places-search',
    type: 'search',
    autocomplete: 'off',
    placeholder: 'por nombre, zona, tipo…',
  });
  const typeSelect = h('select', { id: 'type-filter' });
  const subtypeSelect = h('select', { id: 'subtype-filter' });
  const subtypeField = h(
    'div',
    { class: 'field' },
    h('label', { for: 'subtype-filter', text: 'Clase' }),
    subtypeSelect,
  );
  const stateSelect = h('select', { id: 'state-filter' });
  const field = (label, control, id) =>
    h('div', { class: 'field' }, h('label', { for: id, text: label }), control);
  const count = h('p', { class: 'count', role: 'status', 'aria-live': 'polite' });
  const tableHolder = h('div', { class: 'table-wrap' });
  const osmNote = h('p', { class: 'muted', role: 'status', hidden: true });
  const mapBox = h('div', {
    id: 'places-map',
    class: 'places-map',
    role: 'region',
    'aria-label': 'Mapa de lugares',
    hidden: true,
  });
  const listButton = h('button', {
    type: 'button',
    class: 'secondary',
    text: 'Lista',
    onclick: () => show('list'),
  });
  const mapButton = h('button', {
    type: 'button',
    class: 'secondary',
    text: 'Mapa',
    onclick: () => show('map'),
  });

  function fillOptions() {
    const options = filterOptions(all, { typeId: filters.typeId });
    const fillSelect = (select, entries, current, blank) => {
      fill(
        select,
        h('option', { value: '', text: blank }),
        entries.map(([value, name]) =>
          h('option', { value, text: name, selected: value === current }),
        ),
      );
    };
    fillSelect(
      typeSelect,
      options.types.map((t) => [t.id, t.name]),
      filters.typeId,
      'Todos',
    );
    fillSelect(
      subtypeSelect,
      options.subtypes.map((t) => [t.id, t.name]),
      filters.subtypeId,
      'Todas',
    );
    fillSelect(
      stateSelect,
      options.states.map((s) => [s, STATE_LABELS[s]]),
      filters.state,
      'Todos',
    );
    subtypeField.hidden = options.subtypes.length === 0;
  }

  function sortButton(key) {
    const active = sortKey === key;
    return h('button', {
      type: 'button',
      class: 'link',
      'aria-label': `Ordenar por ${COLUMNS[key].label.toLowerCase()}`,
      text: COLUMNS[key].label + (active ? (descending ? ' ▼' : ' ▲') : ''),
      onclick: () => {
        descending = active ? !descending : false;
        sortKey = key;
        render();
      },
    });
  }

  function row(p) {
    const measure = (n) => (n === undefined || n === null ? '' : `${n} m`);
    const away = distanceOf(p, here);
    return h(
      'tr',
      null,
      h('td', null, h('a', { href: host.link('place', p), text: p.name })),
      h('td', { text: typeLabel(p) }),
      h('td', { text: p.where }),
      here ? h('td', { class: 'nowrap', text: away === null ? '' : formatDistance(away) }) : null,
      h(
        'td',
        null,
        p.state
          ? h('span', { class: `badge badge-${p.state}`, text: STATE_LABELS[p.state] || '' })
          : null,
      ),
      h('td', { text: measure(p.depth_m) }),
      h('td', { text: measure(p.horizontal_length_m) }),
    );
  }

  function drawMap(shown) {
    if (!map) {
      const base = createBaseMap(L, mapBox);
      map = base.map;
      // A click on the map offers to make a place there.
      offerOnMapClick(L, map, {
        label: 'Crear un lugar aquí',
        open: (point) => host.go(host.link('new', point)),
      });
      // The points of OpenStreetMap, for whoever may look at its mirror: each one can become a place of the catalogue.
      if (manageOsm) {
        addSearchControl(L, map, host);
        createOsmLayer(L, map, host, {
          note: osmNote,
          layersControl: base.layersControl,
          onUse: (element) => host.go(host.link('new', { osm: `${element.type}/${element.id}` })),
        }).refresh();
      }
      for (const type of ['pointerdown', 'wheel', 'keydown']) {
        mapBox.addEventListener(type, () => (settled = true), { once: true, passive: true });
      }
      if (here) showPosition(L, map, here);
      cluster = L.markerClusterGroup({ showCoverageOnHover: false, maxClusterRadius: 45 });
      map.addLayer(cluster);
    }
    cluster.clearLayers();
    const located = shown.filter(isLocated);
    for (const p of located) {
      const marker = placeMarker(L, { lat: p.lat, lon: p.lon, state: p.state });
      marker.bindPopup(() =>
        placePopup({
          name: p.name,
          href: host.link('place', p),
          typeLabel: typeLabel(p),
          state: p.state,
          where: p.where,
        }),
      );
      cluster.addLayer(marker);
    }
    map.invalidateSize();
    const filtered = filters.q || filters.typeId || filters.state || filters.subtypeId;
    if (filtered) settled = true;
    if (!fitted && here && !filtered) {
      // The map starts where the person is, as close as a few kilometres across.
      map.setView([here.lat, here.lon], POSITION_ZOOM, { animate: false });
      fitted = true;
    } else if (located.length > 0 && (!fitted || filtered)) {
      map.fitBounds(L.latLngBounds(located.map((p) => [p.lat, p.lon])), {
        padding: [30, 30],
        maxZoom: 14,
      });
      fitted = true;
    }
  }

  function render() {
    const shown = filterPlaces(all, filters);
    const located = shown.filter(isLocated).length;
    count.textContent = countLine(shown.length, all.length, located);
    const sorted = sortPlaces(shown, sortKey, descending, here);
    fill(
      tableHolder,
      sorted.length
        ? h(
            'table',
            { class: 'places' },
            h(
              'thead',
              null,
              h(
                'tr',
                null,
                columnKeys(here).map((k) => h('th', { scope: 'col' }, sortButton(k))),
              ),
            ),
            h('tbody', null, sorted.map(row)),
          )
        : null,
    );
    if (view === 'map') drawMap(sorted);
  }

  function show(next) {
    view = next;
    tableHolder.hidden = view !== 'list';
    mapBox.hidden = view !== 'map';
    listButton.setAttribute('aria-pressed', String(view === 'list'));
    mapButton.setAttribute('aria-pressed', String(view === 'map'));
    render();
  }

  search.addEventListener('input', () => {
    filters.q = search.value;
    render();
  });
  typeSelect.addEventListener('change', () => {
    filters.typeId = typeSelect.value;
    filters.subtypeId = '';
    fillOptions();
    render();
  });
  subtypeSelect.addEventListener('change', () => {
    filters.subtypeId = subtypeSelect.value;
    render();
  });
  stateSelect.addEventListener('change', () => {
    filters.state = stateSelect.value;
    render();
  });

  // Asks where the person is, once. With a position the list gets its distance and can be ordered by it, and the map shows
  // the person and, if nobody has touched it yet, starts on them; with none it is as it was.
  async function locate() {
    const found = await userPosition();
    if (!found) return;
    here = found;
    if (map) {
      showPosition(L, map, here);
      if (!settled) {
        map.setView([here.lat, here.lon], POSITION_ZOOM, { animate: false });
        fitted = true;
      }
    }
    render();
  }

  fillOptions();
  fill(
    root,
    h('h1', { text: 'Lugares' }),
    h(
      'div',
      { class: 'filters' },
      field('Buscar', search, 'places-search'),
      field('Tipo', typeSelect, 'type-filter'),
      subtypeField,
      field('Estado', stateSelect, 'state-filter'),
    ),
    h(
      'p',
      { class: 'actions' },
      h('a', { class: 'button secondary small', href: host.link('systems'), text: 'Sistemas' }),
      // The reference data and the zones, for whoever may change them.
      can.manage_reference_data
        ? [
            h('a', { class: 'button secondary small', href: host.link('zones'), text: 'Zonas' }),
            h('a', {
              class: 'button secondary small',
              href: host.link('catalogue'),
              text: 'Tipos y geologías',
            }),
          ]
        : null,
    ),
    h(
      'div',
      { class: 'view-switch', role: 'group', 'aria-label': 'Cómo ver los lugares' },
      listButton,
      mapButton,
    ),
    count,
    tableHolder,
    mapBox,
    osmNote,
  );
  show('list');
  locate();
}

export { mountPlaces };
