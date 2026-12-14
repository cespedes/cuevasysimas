import { formatDecimal } from '../shared/coordinates.js';
import { distanceM } from '../shared/bearing.js';
import { normalize } from './places-list.js';

// What the application knows of OpenStreetMap, with no page in it: which elements a place may be, how a candidate and the data of an
// element are said, where the element differs from the place, and what copying a value of the element into the place changes. The
// elements come from the local mirror that the API keeps, never from OpenStreetMap itself. The pieces that draw it are osm-view.js
// and osm-layer.js.

const CATEGORY_LABELS = {
  cave: 'Cueva',
  canyon: 'Barranco',
  mine: 'Mina',
  hut: 'Refugio',
  via_ferrata: 'Vía ferrata',
};
const CATEGORY_PLURALS = {
  cave: 'Cuevas',
  canyon: 'Barrancos',
  mine: 'Minas',
  hut: 'Refugios',
  via_ferrata: 'Vías ferratas',
};
const TYPE_NAMES = { node: 'nodo', way: 'vía', relation: 'relación' };
const MATCH_LABELS = { exact: 'mismo nombre', similar: 'nombre parecido' };
const ACCESS_LABELS = {
  yes: 'Libre',
  permissive: 'Libre (tolerado)',
  permit: 'Con permiso',
  private: 'Privado',
  customers: 'Solo clientes',
  no: 'Prohibido',
};

// Further apart than this (metres), the point of OpenStreetMap is not the place's; a difference of altitude above `HIGHER_M` is told.
const FAR_M = 25;
const HIGHER_M = 20;

// What a place may be, by the kind of its type: a cavity is looked for among the caves and the mines, a canyon among the canyons, and
// any other place among the huts and the via ferratas.
function categoriesOf(place) {
  if (place.kind === 'cave') return 'cave,mine';
  if (place.kind === 'canyon') return 'canyon';
  return 'hut,via_ferrata';
}

// The page of the element in OpenStreetMap.
const elementUrl = (type, id) => `https://www.openstreetmap.org/${type}/${id}`;

// "a 340 m" or "a 1,2 km".
const distanceText = (metres) =>
  metres < 1000 ? `a ${metres} m` : `a ${(metres / 1000).toFixed(1).replace('.', ',')} km`;

// A candidate of /osm/nearby as the list says it: what to call it and the line of what it is.
function candidateLine(c) {
  return {
    name: c.name || '',
    details: [
      CATEGORY_LABELS[c.category] ?? c.category,
      c.where,
      `${TYPE_NAMES[c.type] ?? c.type} ${c.id}`,
      distanceText(c.distance_m),
      MATCH_LABELS[c.name_match],
    ]
      .filter(Boolean)
      .join(' · '),
  };
}

// The facts of an element that are worth a line, from its OpenStreetMap tags: [label, value].
function facts(tags) {
  const lines = [];
  const add = (label, value) => {
    if (value) lines.push([label, value]);
  };
  const cut = (text, n = 300) => (text.length > n ? `${text.slice(0, n)}…` : text);
  add('Altitud', tags.ele && `${tags.ele} m`);
  add('Rápel máximo', tags['max:abseil'] && `${tags['max:abseil']} m`);
  add('Dificultad', tags.rating);
  add('Capacidad', tags.capacity && `${tags.capacity} personas`);
  add('Camas', tags.beds);
  if (tags.fee === 'no') add('Tarifa', 'Gratuito');
  else if (tags.fee === 'yes') add('Tarifa', 'De pago');
  add('Acceso', ACCESS_LABELS[tags.access] ?? tags.access);
  add('Gestiona', tags.operator);
  add('Descripción', tags.description && cut(tags.description));
  return lines;
}

// The other names that OpenStreetMap gives (`alt_name`, separated by semicolons).
const altNames = (tags) =>
  (tags.alt_name ?? '')
    .split(';')
    .map((n) => n.trim())
    .filter(Boolean);

// What copying a value into the place changes, and so which part of the place it takes the right to edit.
const COPY_PART = {
  name: 'place',
  alt_names: 'place',
  position: 'coordinates',
  ele: 'coordinates',
  description: 'sheet',
};
const mayCopy = (place, field) => (place.editable || []).includes(COPY_PART[field]);

// The data of the element next to the place, as lines: { label, text, differs, copy, copyText, href? }. What OpenStreetMap says, as it
// says it, and a mark where it does not agree with the place. Nothing is changed: the place's own values are what the page shows. A
// value can be copied only if the person may change that part of the place.
function compare(place, element) {
  const tags = element.tags ?? {};
  const rows = [];
  const add = (label, text, { differs = false, copy = null, copyText = '', href = null } = {}) => {
    if (!text) return;
    rows.push({
      label,
      text,
      differs,
      copy: copy && mayCopy(place, copy) ? copy : null,
      copyText,
      href,
    });
  };
  const name = (tags.name || tags['name:es'] || '').trim();
  const known = [place.name, ...(place.alt_names || [])].map(normalize);
  const nameDiffers = name !== '' && !known.includes(normalize(name));
  add('Nombre', name, {
    differs: nameDiffers,
    copy: nameDiffers ? 'name' : null,
    copyText: 'Usar como nombre',
  });
  const others = altNames(tags);
  const newOthers = others.filter((n) => !known.includes(normalize(n)));
  add('Otros nombres', others.join(' · '), {
    copy: newOthers.length ? 'alt_names' : null,
    copyText: 'Añadir a los otros nombres',
  });
  const away = Math.round(distanceM(place.lat, place.lon, element.lat, element.lon));
  add(
    'Coordenadas',
    `${formatDecimal(element.lat, element.lon)}${away > 0 ? ` (a ${away} m del punto del lugar)` : ''}`,
    {
      differs: away > FAR_M,
      copy: away > FAR_M ? 'position' : null,
      copyText: 'Usar estas coordenadas',
    },
  );
  const ele = Number.parseFloat(tags.ele);
  const hasEle = Number.isFinite(ele);
  add('Altitud', hasEle ? `${Math.round(ele)} m` : '', {
    differs: hasEle && place.altitude_m != null && Math.abs(ele - place.altitude_m) > HIGHER_M,
    copy: hasEle && place.altitude_m !== Math.round(ele) ? 'ele' : null,
    copyText: 'Usar esta altitud',
  });
  for (const [label, value] of facts(tags)) {
    if (label === 'Altitud') continue;
    // The description is copied only into a place that has none: it never replaces what a person wrote.
    const copy = label === 'Descripción' && !String(place.description ?? '').trim();
    add(label, value, { copy: copy ? 'description' : null, copyText: 'Copiar a la descripción' });
  }
  if (/^https?:\/\//.test(tags.website ?? '')) add('Web', tags.website, { href: tags.website });
  return rows;
}

// The body of the change of the place that copies one value of its element into it, leaving the rest as it is (a PATCH on the revision
// the page has): "name" (the old name stays among the other names, so that it is not lost), "alt_names" (the new ones are added),
// "position", "ele" (the altitude) and "description" (only into a place that has none). Null if there is nothing to copy.
function copyBody(place, element, field) {
  const tags = element.tags ?? {};
  const has = (list, name) => list.some((n) => normalize(n) === normalize(name));
  const body = { base_revision: place.revision };
  const current = place.alt_names || [];
  if (field === 'name') {
    const name = (tags.name || tags['name:es'] || '').trim();
    if (!name) return null;
    body.name = name;
    const alt = has(current, place.name) ? [...current] : [...current, place.name];
    body.alt_names = alt.filter((n) => normalize(n) !== normalize(name));
  } else if (field === 'alt_names') {
    const alt = [...current];
    for (const n of altNames(tags)) if (!has([place.name, ...alt], n)) alt.push(n);
    if (alt.length === current.length) return null;
    body.alt_names = alt;
  } else if (field === 'position') {
    body.lat = element.lat;
    body.lon = element.lon;
  } else if (field === 'ele') {
    const ele = Number.parseFloat(tags.ele);
    if (!Number.isFinite(ele)) return null;
    body.altitude_m = Math.round(ele);
  } else if (field === 'description') {
    const text = (tags.description ?? '').trim();
    if (!text) return null;
    body.description = text;
  } else {
    return null;
  }
  return body;
}

// What a place made from an element of OpenStreetMap starts with, as the values of the form (place-form.js `valuesOf` takes it): the
// type that its category suggests (a mine is a cavity of the subtype Mina; what OpenStreetMap does not say, like the subtype of any
// other cavity and the state, is left to the person), its names, position, altitude and, for a cavity, the depth and the length
// when they are numbers, and the description with the website at the end. `where` is the zone as a path, if the element has one.
function defaultsFromElement(element, types, subtypes) {
  const tags = element.tags ?? {};
  const name = (tags.name || tags['name:es'] || '').trim();
  const byKind = (kind) => types.find((t) => t.kind === kind);
  const byName = (wanted) => types.find((t) => t.name === wanted);
  const type =
    {
      cave: byKind('cave'),
      canyon: byKind('canyon'),
      mine: byKind('cave'),
      hut: byName('Refugio'),
      via_ferrata: byName('Vía ferrata'),
    }[element.category] ?? null;
  const others = [];
  for (const other of [...altNames(tags), tags['name:es'] ?? '']) {
    const t = other.trim();
    if (t && t !== name && !others.includes(t)) others.push(t);
  }
  const whole = (value) => {
    const n = Math.round(Number.parseFloat(value));
    return Number.isFinite(n) && n >= 0 ? n : null;
  };
  const ele = Number.parseFloat(tags.ele);
  const isCave = type?.kind === 'cave';
  const website = /^https?:\/\//.test(tags.website ?? '') ? `Web: ${tags.website}` : '';
  const text = (v) => (v === null || v === undefined ? '' : String(v));
  return {
    name,
    alt_names: others.join('\n'),
    type_id: text(type?.id),
    subtype_id: text(
      element.category === 'mine' ? subtypes.find((s) => s.name === 'Mina')?.id : null,
    ),
    lat: String(element.lat),
    lon: String(element.lon),
    altitude: Number.isFinite(ele) ? String(Math.round(ele)) : '',
    depth: isCave ? text(whole(tags.depth)) : '',
    length: isCave ? text(whole(tags.length)) : '',
    description: [(tags.description ?? '').trim(), website].filter(Boolean).join('\n\n'),
    area_id: text(element.area_id),
    where: element.where ?? '',
  };
}

// What copying a value of the element does to the form of the place that is being edited (the editor, with its `values`: all text):
// the same as `copyBody`, but on what is in the form, which is saved when the person saves it. The result is the fields that change;
// null if there is nothing to copy.
function copyIntoValues(values, element, field) {
  const tags = element.tags ?? {};
  const lines = (text) =>
    String(text ?? '')
      .split('\n')
      .map((s) => s.trim())
      .filter(Boolean);
  const has = (list, name) => list.some((n) => normalize(n) === normalize(name));
  const number = (n) => String(Number(Number(n).toFixed(6)));
  const current = lines(values.alt_names);
  if (field === 'name') {
    const name = (tags.name || tags['name:es'] || '').trim();
    if (!name) return null;
    const alt =
      has(current, values.name) || !values.name.trim() ? current : [...current, values.name.trim()];
    return { name, alt_names: alt.filter((n) => normalize(n) !== normalize(name)).join('\n') };
  }
  if (field === 'alt_names') {
    const alt = [...current];
    for (const n of altNames(tags)) if (!has([values.name, ...alt], n)) alt.push(n);
    return alt.length === current.length ? null : { alt_names: alt.join('\n') };
  }
  if (field === 'position') return { lat: number(element.lat), lon: number(element.lon) };
  if (field === 'ele') {
    const ele = Number.parseFloat(tags.ele);
    return Number.isFinite(ele) ? { altitude: String(Math.round(ele)) } : null;
  }
  if (field === 'description') {
    const text = (tags.description ?? '').trim();
    return text && !String(values.description ?? '').trim() ? { description: text } : null;
  }
  return null;
}

// What OpenStreetMap's keys are called for the person who reads what changed.
const CHANGE_LABELS = {
  name: 'Nombre',
  'name:es': 'Nombre en español',
  alt_name: 'Otros nombres',
  ele: 'Altitud (m)',
  description: 'Descripción',
  website: 'Web',
  access: 'Acceso',
  fee: 'Tarifa',
  capacity: 'Capacidad',
  beds: 'Camas',
  operator: 'Gestiona',
  'max:abseil': 'Rápel máximo (m)',
  rating: 'Dificultad',
  depth: 'Profundidad (m)',
  length: 'Desarrollo (m)',
  position: 'Posición',
};

// What changed in the element since the place was linked or the changes were last looked at, as sentences.
function changeLines(place) {
  const show = (value) => (value == null ? 'nada' : `«${value}»`);
  return (place.osm_changes ?? []).map((c) =>
    c.key === 'removed'
      ? 'El elemento ya no está en OpenStreetMap.'
      : `${CHANGE_LABELS[c.key] ?? `Etiqueta ${c.key}`}: antes ${show(c.before)}, ahora ${show(c.after)}`,
  );
}

// The name of an element, or what to say when it has none.
const nameOf = (tags = {}) => (tags.name || tags['name:es'] || '').trim() || 'Sin nombre';

export {
  CATEGORY_LABELS,
  CATEGORY_PLURALS,
  COPY_PART,
  FAR_M,
  HIGHER_M,
  altNames,
  candidateLine,
  categoriesOf,
  changeLines,
  compare,
  copyBody,
  copyIntoValues,
  defaultsFromElement,
  distanceText,
  elementUrl,
  facts,
  nameOf,
};
