import { parseCoordinates } from '../shared/coordinates.js';

// The logic of the form that edits a place, with no page in it: from a place (as the API gives it) to the values of
// the form, from the values to the body that the API takes, and what to do with an edit that was made on a place that
// somebody else has changed since (a three-way merge). The page that draws it is place-editor.js.

const STATES = [
  { value: 'open', label: 'Abierta' },
  { value: 'permit_required', label: 'Hace falta permiso' },
  { value: 'tourist', label: 'Turística (de pago)' },
  { value: 'closed', label: 'Cerrada' },
];

const POINT_KINDS = [
  { value: 'parking', label: 'Aparcamiento' },
  { value: 'approach', label: 'Inicio de la aproximación' },
  { value: 'waypoint', label: 'Punto de paso' },
  { value: 'access', label: 'Acceso' },
  { value: 'other', label: 'Otro' },
];

// What each field is called, for what the person is told; the order is that of the form.
const FIELD_LABELS = {
  name: 'el nombre',
  alt_names: 'los otros nombres',
  type_id: 'el tipo',
  subtype_id: 'la clase',
  state: 'el estado',
  area_id: 'la zona',
  system_id: 'el sistema',
  lat: 'la latitud',
  lon: 'la longitud',
  altitude: 'la altitud',
  depth: 'la profundidad',
  length: 'el desarrollo',
  geology_id: 'la geología',
  access: 'cómo llegar',
  description: 'la descripción',
  technical_sheet: 'la ficha técnica',
  points: 'los otros puntos',
};

// The fields that belong to each part of a place, which is what the server lets a person change or not.
const PART_FIELDS = {
  place: ['name', 'alt_names', 'type_id', 'subtype_id', 'state', 'area_id', 'system_id'],
  coordinates: ['lat', 'lon', 'altitude'],
  measures: ['depth', 'length', 'geology_id'],
  access: ['access'],
  sheet: ['description', 'technical_sheet'],
  points: ['points'],
};

const SCALARS = Object.keys(FIELD_LABELS).filter((f) => f !== 'points');

const text = (v) => (v === undefined || v === null ? '' : String(v));

// A number of degrees as it is written in the form: no more than six decimals, no trailing zeros.
function degrees(n) {
  return n === undefined || n === null ? '' : String(Number(Number(n).toFixed(6)));
}

function pointValues(p) {
  return {
    kind: p.kind || 'other',
    name: text(p.name),
    lat: degrees(p.lat),
    lon: degrees(p.lon),
    altitude: text(p.altitude_m),
    note: text(p.note),
  };
}

// The values of the form for a place. Everything is text, as the fields of a form are.
function valuesOf(place) {
  return {
    name: text(place.name),
    alt_names: (place.alt_names || []).join('\n'),
    type_id: text(place.type_id),
    subtype_id: text(place.subtype_id),
    state: text(place.state),
    area_id: text(place.area_id),
    system_id: text(place.system_id),
    lat: degrees(place.lat),
    lon: degrees(place.lon),
    altitude: text(place.altitude_m),
    depth: text(place.depth_m),
    length: text(place.horizontal_length_m),
    geology_id: text(place.geology_id),
    access: text(place.access),
    description: text(place.description),
    technical_sheet: text(place.technical_sheet),
    points: (place.points || []).map(pointValues),
    summary: '',
  };
}

// A number that a person typed: a decimal with a point or with a comma. null if it is not one.
function toNumber(s) {
  const t = text(s).trim().replace(',', '.');
  if (!/^[+-]?(\d+\.?\d*|\.\d+)$/.test(t)) return null;
  return Number(t);
}

// A whole number that a person typed (metres), with nothing but digits.
function toInteger(s) {
  const t = text(s).trim();
  if (!/^[+-]?\d+$/.test(t)) return null;
  return Number(t);
}

// The two fields of a coordinate: what was typed in the latitude may be both ("40.85, -3.65", or any of the formats that
// are read), which then fills the longitude too.
function readCoordinates(latText, lonText) {
  const lat = toNumber(latText);
  const lon = toNumber(lonText);
  if (lat !== null && lon !== null) return { lat, lon };
  if (!text(lonText).trim()) {
    const both = parseCoordinates(text(latText));
    if (both) return { lat: both.lat, lon: both.lon };
  }
  return null;
}

// The kinds of the type that the person chose.
function kindOf(types, typeId) {
  const t = types.find((x) => String(x.id) === String(typeId));
  return t ? t.kind : '';
}

function hasState(types, typeId) {
  const t = types.find((x) => String(x.id) === String(typeId));
  return Boolean(t?.has_state);
}

// What a type has: the subtype, the measures and the geology only a cavity, the technical sheet a cavity or a canyon, the
// state the types that say so.
function fieldsOfType(types, typeId) {
  const kind = kindOf(types, typeId);
  return {
    subtype: kind === 'cave',
    measures: kind === 'cave',
    sheet: kind === 'cave' || kind === 'canyon',
    state: hasState(types, typeId),
  };
}

// The body of the API for what is in the form, or the problems that it has, which are said to the person. `place` is the
// place that it was made on (what is not in the form is taken from it), `types` the types of place and `editable`
// the parts that the person may change.
function bodyOf(values, { place, types, editable, isNew = false }) {
  const problems = [];
  const body = { area_id: Number(values.area_id) || place.area_id };
  if (!isNew) body.base_revision = place.revision;
  if (!body.area_id) problems.push('Elige la zona en la que está el lugar.');
  const may = (part) => editable.includes(part);

  body.type_id = Number(values.type_id) || place.type_id;
  body.name = values.name.trim();
  if (!body.name) problems.push('Falta el nombre.');
  body.alt_names = values.alt_names
    .split('\n')
    .map((s) => s.trim())
    .filter(Boolean);

  const has = fieldsOfType(types, body.type_id);
  if (has.subtype && values.subtype_id) body.subtype_id = Number(values.subtype_id);
  else if (has.subtype && isNew) problems.push('Elige de qué clase de cavidad es.');
  if (has.state && values.state) body.state = values.state;
  // An edit says the whole place, so a cavity that does not say its system leaves it: it is always said.
  if (has.subtype && values.system_id) body.system_id = Number(values.system_id);

  const coords = readCoordinates(values.lat, values.lon);
  if (coords) {
    body.lat = coords.lat;
    body.lon = coords.lon;
  } else if (may('coordinates')) {
    problems.push('No entiendo las coordenadas: la latitud y la longitud van en grados decimales.');
  }
  const integer = (field, label, key, allowed) => {
    const raw = text(values[field]).trim();
    if (!raw || !allowed) return;
    const n = toInteger(raw);
    if (n === null) problems.push(`${label} tiene que ser un número entero, en metros.`);
    else body[key] = n;
  };
  integer('altitude', 'La altitud', 'altitude_m', true);
  integer('depth', 'La profundidad', 'depth_m', has.measures);
  integer('length', 'El desarrollo', 'horizontal_length_m', has.measures);
  if (has.measures && values.geology_id) body.geology_id = Number(values.geology_id);

  if (values.access.trim()) body.access = values.access;
  if (values.description.trim()) body.description = values.description;
  if (has.sheet && values.technical_sheet.trim()) body.technical_sheet = values.technical_sheet;
  if (values.summary.trim()) body.summary = values.summary.trim();

  if (may('points')) {
    body.points = [];
    values.points.forEach((p, i) => {
      const blank = !p.name.trim() && !p.lat.trim() && !p.lon.trim() && !p.note.trim();
      if (blank) return;
      const at = readCoordinates(p.lat, p.lon);
      if (!at) {
        problems.push(`El punto ${i + 1} no tiene unas coordenadas que se entiendan.`);
        return;
      }
      const point = { kind: p.kind, lat: at.lat, lon: at.lon };
      if (p.name.trim()) point.name = p.name.trim();
      if (p.note.trim()) point.note = p.note.trim();
      if (p.altitude.trim()) {
        const n = toInteger(p.altitude);
        if (n === null) problems.push(`La altitud del punto ${i + 1} tiene que ser un entero.`);
        else point.altitude_m = n;
      }
      body.points.push(point);
    });
  }
  return { body, problems };
}

// A zone and the ones it is in, from the most specific to the country: "Valdemanco, Madrid, Comunidad de Madrid, España".
function zonePath(area) {
  const above = [...(area.ancestors || [])].reverse().map((a) => a.name);
  return [area.name, ...above].join(', ');
}

// The ancestors of a zone that are shown, the country first: all of them but the autonomous community when there is a province (in Spain
// the province says it already).
function shownAncestors(area) {
  const above = area.ancestors ?? [];
  return above.some((a) => a.kind === 'Provincia')
    ? above.filter((a) => a.kind !== 'Comunidad autónoma')
    : above;
}

// What a zone is in, the nearest first: "Madrid, España".
function zoneAbove(area) {
  return [...shownAncestors(area)]
    .reverse()
    .map((a) => a.name)
    .join(', ');
}

// What is said of a zone in a list, besides its name: "Municipio · Madrid, España".
function zoneDetail(area) {
  const above = zoneAbove(area);
  return [area.kind, above].filter(Boolean).join(' · ');
}

// The chain from the country to the zone: "España › Madrid › Valdemanco".
function zoneChain(area) {
  return [...shownAncestors(area), area].map((a) => a.name).join(' › ');
}

// What is wrong with a zone that is to be added, said to the person, or '' if it may be sent.
function checkZone(name, kind) {
  const n = [...String(name ?? '').trim()].length;
  if (n === 0) return 'Escribe el nombre de la zona.';
  if (n > 200) return 'El nombre de la zona es demasiado largo: como mucho 200 caracteres.';
  if ([...String(kind ?? '').trim()].length > 60)
    return 'El tipo de zona es demasiado largo: como mucho 60 caracteres.';
  return '';
}

// The body that adds a zone below another (`kind` only if it was said: the API takes the one of the zones next to it).
function zoneBody(parentId, name, kind) {
  const body = { parent_id: Number(parentId), name: String(name).trim() };
  const k = String(kind ?? '').trim();
  if (k) body.kind = k;
  return body;
}

// The values of the form of a place that is not there yet: an open cavity, with its zone and its coordinates to say.
function blankValues(types) {
  const cavity = types.find((t) => t.kind === 'cave') || types[0];
  return valuesOf({ type_id: cavity?.id, state: 'open' });
}

const same = (a, b) => JSON.stringify(a) === JSON.stringify(b);

// What to do with the edit of a person on a place that somebody has changed meanwhile. `base` is the place that they
// started from, `mine` what they have in the form and `theirs` the place as it is now (all as values of the form).
// A field that only they changed stays as they wrote it, one that only the other changed is taken, and one that both
// changed in different ways stays as they wrote it and is said, so that they decide.
function merge(base, mine, theirs) {
  const values = { ...mine };
  const taken = [];
  const conflicts = [];
  for (const f of [...SCALARS, 'points']) {
    const iChanged = !same(base[f], mine[f]);
    const theyChanged = !same(base[f], theirs[f]);
    if (!theyChanged) continue;
    if (!iChanged || same(mine[f], theirs[f])) {
      values[f] = theirs[f];
      if (!same(mine[f], theirs[f])) taken.push(f);
    } else {
      conflicts.push(f);
    }
  }
  return { values, taken, conflicts };
}

export {
  FIELD_LABELS,
  PART_FIELDS,
  POINT_KINDS,
  SCALARS,
  STATES,
  blankValues,
  bodyOf,
  checkZone,
  fieldsOfType,
  merge,
  readCoordinates,
  valuesOf,
  zoneBody,
  zoneAbove,
  zoneChain,
  zoneDetail,
  zonePath,
};
