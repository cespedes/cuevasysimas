import { distanceM } from '../shared/bearing.js';
import { STATE_LABELS } from '../shared/map-base.js';

// The logic of the list of places, with no page in it: what a search looks in, the filters, the order, and the
// options that the filters offer. The list that the page draws is places-view.js.

// Text as it is searched: lower case, without accents, with the blanks squeezed.
function normalize(text) {
  return String(text ?? '')
    .normalize('NFD')
    .replace(/[̀-ͯ]/g, '')
    .toLowerCase()
    .replace(/\s+/g, ' ')
    .trim();
}

// What a search looks in: what a row shows (the zones it is in, which are the province, the community and the country
// too, the type, the geology of a cave and the state) and the other names of the place.
function searchText(place) {
  return normalize(
    [
      place.name,
      ...(place.alt_names || []),
      place.type_name,
      place.subtype,
      place.geology,
      STATE_LABELS[place.state],
      place.area_names,
    ]
      .filter(Boolean)
      .join(' '),
  );
}

// Whether the place has a location that the person may know: the API leaves it out, as a zero, where it is closed.
function isLocated(place) {
  return !(place.withheld || []).includes('coordinates');
}

// The places that fit the filters: `q` (every word of it is somewhere in the place), `typeId`, `subtypeId` and `state`,
// each of them ignored if it is empty.
function filterPlaces(places, { q = '', typeId = '', subtypeId = '', state = '' } = {}) {
  const words = normalize(q).split(' ').filter(Boolean);
  return places.filter((p) => {
    if (typeId && String(p.type_id) !== String(typeId)) return false;
    if (subtypeId && String(p.subtype_id ?? '') !== String(subtypeId)) return false;
    if (state && p.state !== state) return false;
    if (words.length === 0) return true;
    const text = searchText(p);
    return words.every((w) => text.includes(w));
  });
}

// How far a place is from `here` ({ lat, lon }), in metres: null if the person's position is not known or the place has none the
// person may know.
function distanceOf(place, here) {
  if (!here || !isLocated(place)) return null;
  return distanceM(here.lat, here.lon, place.lat, place.lon);
}

// What a column of the list is sorted by: a function that gives the value of a place (and of where the person is, for the
// distance), and whether a number or a text.
const COLUMNS = {
  name: { label: 'Nombre', value: (p) => p.name, numeric: false },
  type: { label: 'Tipo', value: (p) => p.subtype || p.type_name, numeric: false },
  where: { label: 'Zona', value: (p) => p.where, numeric: false },
  distance: { label: 'Distancia', value: distanceOf, numeric: true, needsPosition: true },
  state: { label: 'Estado', value: (p) => STATE_LABELS[p.state] || '', numeric: false },
  depth: { label: 'Profundidad', value: (p) => p.depth_m, numeric: true },
  length: { label: 'Desarrollo', value: (p) => p.horizontal_length_m, numeric: true },
};

// The columns of the list: the distance is there only when the person's position is known.
function columnKeys(here) {
  return Object.keys(COLUMNS).filter((key) => here || !COLUMNS[key].needsPosition);
}

// The places in the order of a column. What a place does not have (a measure) goes last, ascending or descending;
// texts are compared as people read them, not as bytes.
function sortPlaces(places, key = 'name', descending = false, here = null) {
  const column =
    COLUMNS[key] && (here || !COLUMNS[key].needsPosition) ? COLUMNS[key] : COLUMNS.name;
  const sign = descending ? -1 : 1;
  return [...places].sort((a, b) => {
    const x = column.value(a, here);
    const y = column.value(b, here);
    const noX = x === undefined || x === null || x === '';
    const noY = y === undefined || y === null || y === '';
    if (noX || noY) return noX === noY ? compareNames(a, b) : noX ? 1 : -1;
    const order = column.numeric ? x - y : x.localeCompare(y, 'es', { sensitivity: 'base' });
    return order === 0 ? compareNames(a, b) : sign * order;
  });
}

function compareNames(a, b) {
  return a.name.localeCompare(b.name, 'es', { sensitivity: 'base' }) || a.id - b.id;
}

// The options of the filters, from the places there are: the types that have places, and the subtypes of those that
// are in view (so that a person is not offered a filter that finds nothing), in the order of their names.
function filterOptions(places, { typeId = '' } = {}) {
  const types = new Map();
  const subtypes = new Map();
  const states = new Set();
  for (const p of places) {
    types.set(p.type_id, p.type_name);
    if (p.state) states.add(p.state);
    if (p.subtype_id && (!typeId || String(p.type_id) === String(typeId))) {
      subtypes.set(p.subtype_id, p.subtype);
    }
  }
  const named = (map) =>
    [...map]
      .map(([id, name]) => ({ id: String(id), name }))
      .sort((a, b) => a.name.localeCompare(b.name, 'es', { sensitivity: 'base' }));
  return {
    types: named(types),
    subtypes: named(subtypes),
    states: Object.keys(STATE_LABELS).filter((s) => states.has(s)),
  };
}

// The line that says how many places there are.
function countLine(shown, total, located) {
  if (total === 0) return 'Todavía no hay lugares.';
  if (shown === 0) return 'Ningún lugar coincide con la búsqueda.';
  const text = shown === total ? `${total} lugares` : `${shown} de ${total} lugares`;
  return located < shown ? `${text} (${shown - located} sin ubicación para ti)` : text;
}

export {
  COLUMNS,
  columnKeys,
  countLine,
  distanceOf,
  filterOptions,
  filterPlaces,
  isLocated,
  normalize,
  searchText,
  sortPlaces,
};
