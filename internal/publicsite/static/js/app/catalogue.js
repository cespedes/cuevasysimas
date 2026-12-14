import { zonePath } from './place-form.js';

// What the pages that look after the reference data (the types of place, the classes of cavity and the geologies) and the zones know,
// with no page in it: what a name has to be, what can be deleted and why not, and the bodies of the API. The pieces that draw it are
// catalogue-view.js and zones-view.js.

// The three lists, with how each is said to the person. `fixed` is whether the API marks some of its items as not to be changed.
const KINDS = {
  types: {
    path: '/places/types',
    title: 'Tipos de lugar',
    help: 'Cavidad y Cañón son fijos: de ellos dependen los datos de cada lugar. Un tipo que ya tiene lugares no se puede borrar.',
    newLabel: 'Nuevo tipo',
    add: 'Añadir tipo',
    words: {
      saved: 'Tipo guardado.',
      added: 'Tipo añadido.',
      deleted: 'Tipo borrado.',
      confirm: '¿Borrar este tipo?',
    },
  },
  subtypes: {
    path: '/places/subtypes',
    title: 'Clases de cavidad',
    help: 'Qué es cada cavidad: cueva, sima, torca, mina, abrigo… Una que ya tiene lugares no se puede borrar.',
    newLabel: 'Nueva clase',
    add: 'Añadir clase',
    words: {
      saved: 'Clase guardada.',
      added: 'Clase añadida.',
      deleted: 'Clase borrada.',
      confirm: '¿Borrar esta clase?',
    },
  },
  geologies: {
    path: '/places/geologies',
    title: 'Geologías de las cuevas',
    help: 'El material en el que se formó una cueva. Ninguna es fija, y una que ya tiene cuevas no se puede borrar.',
    newLabel: 'Nueva geología',
    add: 'Añadir geología',
    words: {
      saved: 'Geología guardada.',
      added: 'Geología añadida.',
      deleted: 'Geología borrada.',
      confirm: '¿Borrar esta geología?',
    },
  },
};

// What is wrong with a name, said to the person, or '' if it may be sent.
function checkName(name) {
  const n = [...String(name ?? '').trim()].length;
  if (n === 0) return 'Escribe el nombre.';
  if (n > 200) return 'El nombre es demasiado largo: como mucho 200 caracteres.';
  return '';
}

// A type that is fixed (Cavidad, Cañón) can be neither renamed nor deleted; the other lists have none.
const isFixed = (item) => item.kind === 'cave' || item.kind === 'canyon';

// Why an item of a list cannot be deleted, or '' if it can.
function whyNotDelete(item) {
  if (isFixed(item)) return 'Es un tipo fijo';
  if (item.place_count > 0)
    return item.place_count === 1 ? 'Tiene un lugar' : `Tiene ${item.place_count} lugares`;
  return '';
}

// The body that adds an item: only a type says whether its places have a state.
function addBody(kind, name, hasState) {
  const body = { name: String(name).trim() };
  if (kind === 'types') body.has_state = Boolean(hasState);
  return body;
}

// How a zone is said in the panel: what it is, where, and what is in it.
function zoneLine(zone) {
  const plural = (n, one, many) => `${n} ${n === 1 ? one : many}`;
  const where = zone.ancestors?.length
    ? zonePath({ name: '', ancestors: zone.ancestors }).replace(/^, /, '')
    : 'sin zona encima';
  return [
    zone.kind,
    where,
    plural(zone.child_count ?? 0, 'zona dentro', 'zonas dentro'),
    plural(zone.place_count ?? 0, 'lugar', 'lugares'),
  ].join(' · ');
}

// Why a zone cannot be deleted (it has to be empty), or ''.
function whyNotDeleteZone(zone) {
  if (zone.child_count > 0) return 'Tiene otras zonas dentro';
  if (zone.place_count > 0) return 'Tiene lugares';
  return '';
}

// The body that renames a zone and changes its kind, leaving it where it is (no `parent_id`).
function renameZoneBody(name, kind) {
  return { name: String(name).trim(), kind: String(kind).trim() };
}

// The body that moves a zone below another (`null` or '' makes it a country), keeping its name and kind.
function moveZoneBody(zone, parentId) {
  return { name: zone.name, kind: zone.kind, parent_id: parentId ? Number(parentId) : null };
}

// What is wrong with the kind of a zone, or ''.
function checkKind(kind) {
  const n = [...String(kind ?? '').trim()].length;
  if (n === 0) return 'Di qué clase de zona es (Municipio, Valle, Barrio…).';
  if (n > 60) return 'La clase de zona es demasiado larga: como mucho 60 caracteres.';
  return '';
}

export {
  KINDS,
  addBody,
  checkKind,
  checkName,
  isFixed,
  moveZoneBody,
  renameZoneBody,
  whyNotDelete,
  whyNotDeleteZone,
  zoneLine,
};
