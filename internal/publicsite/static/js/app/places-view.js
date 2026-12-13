import { createBaseMap, STATE_LABELS } from '../shared/map-base.js';
import { placeMarker, placePopup } from '../shared/map-places.js';
import { fill, h } from './dom.js';
import { messageFor } from './messages.js';
import {
  COLUMNS,
  countLine,
  filterOptions,
  filterPlaces,
  isLocated,
  sortPlaces,
} from './places-list.js';

// The list of places and their map, for a person who is signed in: it asks the API for the places that the person may
// see, and filters and sorts them in the page. `L` is Leaflet, which the page loads; the host gives the API and the
// address of the page of a place. Whatever comes from the API goes in as text, never as markup.

const typeLabel = (p) => p.subtype || p.type_name;

async function mountPlaces(root, host, L) {
  fill(root, h('p', { class: 'muted', role: 'status', text: 'Cargando…' }));
  let all;
  try {
    all = await host.api('GET', '/places');
  } catch (e) {
    fill(root, h('p', { class: 'error', role: 'alert', text: messageFor(e) }));
    return;
  }

  const filters = { q: '', typeId: '', subtypeId: '', state: '' };
  let sortKey = 'name';
  let descending = false;
  let view = 'list';
  let map;
  let cluster;
  let fitted = false;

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
    return h(
      'tr',
      null,
      h('td', null, h('a', { href: host.link('place', p), text: p.name })),
      h('td', { text: typeLabel(p) }),
      h('td', { text: p.where }),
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
      map = createBaseMap(L, mapBox).map;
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
    if (
      located.length > 0 &&
      (!fitted || filters.q || filters.typeId || filters.state || filters.subtypeId)
    ) {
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
    const sorted = sortPlaces(shown, sortKey, descending);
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
                Object.keys(COLUMNS).map((k) => h('th', { scope: 'col' }, sortButton(k))),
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
      'div',
      { class: 'view-switch', role: 'group', 'aria-label': 'Cómo ver los lugares' },
      listButton,
      mapButton,
    ),
    count,
    tableHolder,
    mapBox,
  );
  show('list');
}

export { mountPlaces };
