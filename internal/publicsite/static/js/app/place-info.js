import { formatDecimal } from '../shared/coordinates.js';
import { STATE_LABELS } from '../shared/map-base.js';
import { POINT_KIND_LABELS } from '../shared/map-places.js';

// What the page of a place says, worked out from the place as the API gives it, with no page in it: which parts there
// are (what the person may not see is not there), what each detail says, and the addresses. The page that draws it is
// place-view.js.

const STATE_HELP = {
  open: 'Se puede ir libremente.',
  permit_required: 'Hay que pedir permiso antes de ir.',
  tourist: 'Está explotada y hay que pagar para visitarla.',
  closed: 'No se puede visitar.',
};

// The address that opens a point in OpenStreetMap (a link, not a map of ours).
function osmLink(lat, lon) {
  const la = lat.toFixed(5);
  const lo = lon.toFixed(5);
  return `https://www.openstreetmap.org/?mlat=${la}&mlon=${lo}#map=16/${la}/${lo}`;
}

const withheld = (place, part) => (place.withheld || []).includes(part);
const present = (v) => v !== undefined && v !== null && v !== '';

// The details of the place, as { label, text, links? } in the order of the page: other names, the zones (each a link to
// the places in it), the measures, the coordinates with the link to OpenStreetMap and the altitude. A part that is
// withheld, or a value that is not there, gives no line.
function detailsOf(place, { zoneLink = (id) => `/?zone=${id}` } = {}) {
  const rows = [];
  if ((place.alt_names || []).length) {
    rows.push({ label: 'Otros nombres', text: place.alt_names.join(' · ') });
  }
  if ((place.area_path || []).length) {
    rows.push({
      label: 'Zona',
      zones: place.area_path.map((z) => ({ name: z.name, href: zoneLink(z.id) })),
    });
  }
  if (place.system_id && place.system) {
    rows.push({ label: 'Sistema', system: { id: place.system_id, name: place.system } });
  }
  if (!withheld(place, 'measures')) {
    if (present(place.geology)) rows.push({ label: 'Geología', text: place.geology });
    if (present(place.depth_m)) rows.push({ label: 'Profundidad', text: `${place.depth_m} m` });
    if (present(place.horizontal_length_m)) {
      rows.push({ label: 'Desarrollo horizontal', text: `${place.horizontal_length_m} m` });
    }
  }
  if (!withheld(place, 'coordinates')) {
    rows.push({
      label: 'Coordenadas',
      text: formatDecimal(place.lat, place.lon),
      href: osmLink(place.lat, place.lon),
      hrefText: 'ver en OpenStreetMap',
      guide: { lat: place.lat, lon: place.lon, name: place.name, id: place.id },
    });
    if (present(place.altitude_m)) {
      rows.push({ label: 'Altitud', text: `${place.altitude_m} m sobre el nivel del mar` });
    }
  }
  return rows;
}

// The other points of the place as rows of the table, if the person may see where the place is.
function pointRows(place) {
  if (withheld(place, 'coordinates')) return [];
  return (place.points || []).map((p) => ({
    kind: POINT_KIND_LABELS[p.kind] ?? p.kind,
    name: p.name || '',
    coordinates: formatDecimal(p.lat, p.lon),
    lat: p.lat,
    lon: p.lon,
    href: osmLink(p.lat, p.lon),
  }));
}

const mayEdit = (place, part) => (place.editable || []).includes(part);

// One of the long texts of the place: what it is called in the API, its title, what it says ('' if nothing) and whether
// the person may change it. A text that is empty is there only for whoever may write it.
function section(place, field, title, part) {
  const text = present(place[field]) ? place[field] : '';
  const editable = mayEdit(place, part);
  return text || editable ? [{ field, title, text, editable }] : [];
}

// The texts of the place that the person may read, in the order of the page: how to get there, which is for whoever
// may see where it is, and then the description and the technical sheet, which are for whoever may see the content.
function textSections(place) {
  if (withheld(place, 'coordinates')) return [];
  return section(place, 'access', 'Cómo llegar', 'access');
}

function contentSections(place) {
  if (withheld(place, 'sheet')) return [];
  return [
    ...section(place, 'description', 'Descripción', 'sheet'),
    ...section(place, 'technical_sheet', 'Ficha técnica', 'sheet'),
  ];
}

// What the small map needs: where the place is and its other points, or null if the person may not see where it is.
function mapOf(place) {
  if (withheld(place, 'coordinates')) return null;
  return {
    name: place.name,
    state: place.state,
    lat: place.lat,
    lon: place.lon,
    points: (place.points || []).map((p) => ({
      kind: p.kind,
      name: p.name || '',
      lat: p.lat,
      lon: p.lon,
    })),
  };
}

// The line under the name: what it is, the class and where it is.
function leadOf(place) {
  return [place.type_name, place.subtype, place.where].filter(Boolean).join(' · ');
}

// What the person may do with the place: edit it (if they may change any part of it), see its history, report it and, if they manage
// it, set its permissions.
function actionsOf(place) {
  const actions = [];
  if ((place.editable || []).includes('place')) actions.push('edit');
  actions.push('history', 'report');
  // Whoever manages the place also sets who sees it and who it is granted to.
  if (place.manageable) actions.push('permissions');
  return actions;
}

export {
  STATE_HELP,
  STATE_LABELS,
  actionsOf,
  contentSections,
  detailsOf,
  leadOf,
  mapOf,
  osmLink,
  pointRows,
  textSections,
};
