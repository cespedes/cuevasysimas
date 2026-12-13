// The logic of the pages that show the history of a place, restore one of its versions and report it, with no page in
// it. The pages are place-history-page.js and place-report-page.js.

// What each field of a change is called.
const FIELD_LABELS = {
  name: 'Nombre',
  alt_names: 'Otros nombres',
  type: 'Tipo',
  subtype: 'Subtipo',
  state: 'Estado',
  zone: 'Zona',
  coordinates: 'Coordenadas',
  altitude: 'Altitud',
  depth: 'Profundidad',
  length: 'Desarrollo horizontal',
  geology: 'Geología',
  access: 'Cómo llegar',
  description: 'Descripción',
  sheet: 'Ficha técnica',
  points: 'Otros puntos',
  visibility: 'Visibilidad',
  grants: 'Permisos',
  system: 'Sistema',
  osm: 'Vínculo con OpenStreetMap',
};

const REPORT_MIN = 3;
const REPORT_MAX = 1000;

// When a revision was made, as day/month/year and the time, in the time zone of the person (or the one given).
function formatWhen(iso, timeZone) {
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return '';
  return date
    .toLocaleString('es-ES', {
      day: '2-digit',
      month: '2-digit',
      year: 'numeric',
      hour: '2-digit',
      minute: '2-digit',
      hour12: false,
      timeZone,
    })
    .replace(', ', ' ');
}

// A revision as the page shows it: the head, the badge that says what kind it is, and the changes that have a name.
function describe(revision, timeZone) {
  const badges = {
    create: 'creó el lugar',
    baseline: 'estado al empezar el historial',
    revert: `restauró la versión ${revision.reverts}`,
  };
  return {
    number: revision.number,
    title: `Versión ${revision.number}`,
    when: formatWhen(revision.created_at, timeZone),
    author: revision.author || '',
    badge: badges[revision.kind] || '',
    summary: revision.summary || '',
    changes: (revision.changes || [])
      .filter((c) => FIELD_LABELS[c.field])
      .map((c) => ({ label: FIELD_LABELS[c.field], old: c.old || '', new: c.new || '' })),
  };
}

// Which revisions may be restored: any but the latest one, and only by whoever may change the place.
const canRestore = (index, mayEdit) => mayEdit && index > 0;

// The body that restores a revision, on the latest one that the person saw.
const restoreBody = (number, latest) => ({ revision: number, base_revision: latest });

// The reason of a report, trimmed, or the problem with it.
function checkReason(text) {
  const reason = String(text ?? '').trim();
  if (reason.length < REPORT_MIN || [...reason].length > REPORT_MAX) {
    return {
      problem: `Cuéntanos qué pasa en unas pocas frases (entre ${REPORT_MIN} y ${REPORT_MAX} caracteres).`,
    };
  }
  return { reason };
}

export {
  FIELD_LABELS,
  REPORT_MAX,
  REPORT_MIN,
  canRestore,
  checkReason,
  describe,
  formatWhen,
  restoreBody,
};
