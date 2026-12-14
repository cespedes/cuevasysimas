import { h } from './dom.js';
import { messageFor } from './messages.js';
import { CATEGORY_LABELS, CATEGORY_PLURALS, elementUrl, facts, nameOf } from './osm.js';

// The points of OpenStreetMap on the map of the places: the elements of the local mirror (caves, canyons, huts, via ferratas) that are
// inside the view, as grey rings apart from the places of the catalogue. They are asked for only from a zoom where a few kilometres
// are on screen, because there are thousands of them, and the API gives the box in view. Nothing here asks OpenStreetMap anything:
// the API reads its own copy. Each category is a box in the selector of layers of the map, and what is ticked is remembered.

const MIN_ZOOM = 11;
const STORAGE_KEY = 'cuevasysimas:places-osm';
// The credit that the ODbL asks for, on the map while its data is on it.
const ATTRIBUTION =
  'Puntos © <a href="https://www.openstreetmap.org/copyright" target="_blank" rel="noopener">colaboradores de OpenStreetMap</a>';
const CATEGORIES = Object.keys(CATEGORY_LABELS);

// Which categories were on the map the last time, in the order of CATEGORIES.
function loadCategories() {
  try {
    const saved = JSON.parse(localStorage.getItem(STORAGE_KEY) ?? 'null');
    if (Array.isArray(saved)) return CATEGORIES.filter((c) => saved.includes(c));
  } catch {
    // Nothing stored, or a browser that does not allow it: none shown.
  }
  return [];
}

function saveCategories(categories) {
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(categories));
  } catch {
    // Not remembered, which only costs choosing again.
  }
}

// The content of the popup of an element: what it is, what it says, and the button that makes a place of it.
function popupContent(detail, onUse) {
  const tags = detail.tags ?? {};
  const kind = [
    CATEGORY_LABELS[detail.category] ?? detail.category,
    detail.where,
    'de OpenStreetMap',
  ]
    .filter(Boolean)
    .join(' · ');
  return h(
    'div',
    null,
    h('strong', { text: nameOf(tags) }),
    h('br'),
    h('span', { class: 'muted', text: kind }),
    facts(tags).map(([label, value]) => [
      h('br'),
      h('span', { class: 'muted', text: `${label}: ` }),
      value,
    ]),
    h('br'),
    h('a', {
      href: elementUrl(detail.type, detail.id),
      target: '_blank',
      rel: 'noopener noreferrer',
      text: 'Ver en OpenStreetMap',
    }),
    onUse
      ? h(
          'div',
          { class: 'osm-popup-actions' },
          h('button', { type: 'button', text: 'Añadir al catálogo', onclick: () => onUse(detail) }),
        )
      : null,
  );
}

// createOsmLayer puts the points on the map `map` (of Leaflet `L`), one layer for each category in `layersControl`. `note` is the
// element that says what is on screen (or that the map has to be zoomed in); `onUse(detail)` is what the button of the popup does.
function createOsmLayer(L, map, host, { note, layersControl, onUse }) {
  const renderer = L.canvas({ padding: 0.5 }); // Thousands of rings are cheap on a canvas, not as SVG.
  const groups = Object.fromEntries(CATEGORIES.map((c) => [c, L.layerGroup()]));
  const details = new Map();
  let shown = loadCategories();
  let loaded = null; // { bounds, key, truncated } of the last request that was answered.
  let sequence = 0;
  let timer = null;
  let outline = null;
  const rings = new Map(); // The rings that are on the map, by "type/id".
  let focusKey = null; // The element that a search chose, whose popup opens once it is on the map.

  const say = (text) => {
    note.textContent = text;
    note.hidden = !text;
  };
  function clear() {
    for (const group of Object.values(groups)) group.clearLayers();
    rings.clear();
    loaded = null;
  }
  function credit(on) {
    if (on) map.attributionControl.addAttribution(ATTRIBUTION);
    else map.attributionControl.removeAttribution(ATTRIBUTION);
  }
  async function detailOf(point) {
    const key = `${point.type}/${point.id}`;
    if (!details.has(key)) details.set(key, await host.api('GET', `/osm/elements/${key}`));
    return details.get(key);
  }
  function dropOutline() {
    outline?.remove();
    outline = null;
  }

  function marker(point) {
    const ring = L.circleMarker([point.lat, point.lon], {
      renderer,
      // A click on one is for it, not for the map under it.
      bubblingMouseEvents: false,
      radius: 6,
      weight: 2,
      color: '#5b6770',
      fillColor: '#ffffff',
      fillOpacity: 0.5,
    });
    ring.bindTooltip(`${point.name || 'Sin nombre'} (${CATEGORY_LABELS[point.category] ?? ''})`);
    ring.bindPopup('Cargando…', { maxWidth: 300 });
    ring.on('popupopen', async () => {
      try {
        const detail = await detailOf(point);
        ring.setPopupContent(
          popupContent(
            detail,
            onUse &&
              ((d) => {
                ring.closePopup();
                onUse(d);
              }),
          ),
        );
        dropOutline();
        if (detail.geometry) {
          outline = L.geoJSON(detail.geometry, {
            interactive: false,
            style: { color: '#5b6770', weight: 3, fillOpacity: 0.15 },
          }).addTo(map);
        }
      } catch (e) {
        ring.setPopupContent(h('span', { text: messageFor(e) }));
      }
    });
    ring.on('popupclose', dropOutline);
    return ring;
  }

  // The box to ask for: the view plus a margin, so that moving a little does not ask again.
  function wanted() {
    const b = map.getBounds().pad(0.25);
    const inside = (v, limit) => Math.max(-limit, Math.min(limit, v));
    const wraps = b.getWest() < -180 || b.getEast() > 180;
    return L.latLngBounds(
      [inside(b.getSouth(), 90), wraps ? -180 : b.getWest()],
      [inside(b.getNorth(), 90), wraps ? 180 : b.getEast()],
    );
  }

  async function refresh() {
    credit(shown.length > 0);
    if (shown.length === 0) {
      clear();
      say('');
      return;
    }
    if (map.getZoom() < MIN_ZOOM) {
      clear();
      say('Acerca el mapa para ver los puntos de OpenStreetMap.');
      return;
    }
    const key = shown.join(',');
    const view = map.getBounds();
    if (loaded && loaded.key === key && !loaded.truncated && loaded.bounds.contains(view)) return;
    const box = wanted();
    const mine = ++sequence;
    const bbox = [box.getSouth(), box.getWest(), box.getNorth(), box.getEast()].join(',');
    let answer;
    try {
      answer = await host.api(
        'GET',
        `/osm/elements?bbox=${bbox}&category=${encodeURIComponent(key)}`,
      );
    } catch (e) {
      if (mine === sequence) say(messageFor(e));
      return;
    }
    if (mine !== sequence) return; // The view moved on, and a later request is the one that counts.
    for (const group of Object.values(groups)) group.clearLayers();
    rings.clear();
    for (const point of answer.elements) {
      const ring = marker(point);
      rings.set(`${point.type}/${point.id}`, ring);
      groups[point.category]?.addLayer(ring);
    }
    loaded = { bounds: box, key, truncated: answer.truncated };
    if (focusKey) {
      rings.get(focusKey)?.openPopup();
      focusKey = null;
    }
    say(
      answer.truncated
        ? 'Hay más puntos de OpenStreetMap de los que se muestran: acerca el mapa.'
        : `${answer.elements.length} ${answer.elements.length === 1 ? 'punto' : 'puntos'} de OpenStreetMap a la vista.`,
    );
  }

  function schedule() {
    clearTimeout(timer);
    timer = setTimeout(refresh, 300);
  }
  map.on('moveend', schedule);

  // The categories that were on last time, and a box for each in the selector of layers: ticking or unticking one adds or removes its
  // layer from the map, and that is what says what to ask for.
  for (const category of shown) groups[category].addTo(map);
  for (const category of CATEGORIES) {
    layersControl.addOverlay(groups[category], `${CATEGORY_PLURALS[category]} (OpenStreetMap)`);
  }
  const onToggle = (event) => {
    if (!CATEGORIES.some((c) => groups[c] === event.layer)) return;
    shown = CATEGORIES.filter((c) => map.hasLayer(groups[c]));
    saveCategories(shown);
    loaded = null;
    refresh();
  };
  map.on('overlayadd', onToggle);
  map.on('overlayremove', onToggle);

  // A search chose an element of the mirror (map-search.js): its category is put on the map if it was not, and when the points of the
  // view are there its popup opens.
  map.on('osmfocus', (event) => {
    focusKey = `${event.elementType}/${event.elementId}`;
    if (groups[event.category] && !map.hasLayer(groups[event.category])) {
      groups[event.category].addTo(map); // That is an overlayadd: the layer asks again.
    } else {
      loaded = null;
      schedule();
    }
  });

  return { refresh };
}

export { createOsmLayer };
