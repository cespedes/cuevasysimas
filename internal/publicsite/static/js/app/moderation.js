// The logic of the moderation page, with no page in it: which view an address asks for, how a report, a change and a
// person are told, and what is checked before an action is sent. The page that draws it is moderation-view.js.

const MIN_REASON = 3;
const MAX_REASON = 500;
const MAX_NOTE = 500;

// The periods that may be undone: the hours that the API takes and what each is called.
const UNDO_WINDOWS = [
  { hours: 1, label: 'hora' },
  { hours: 24, label: '24 horas' },
  { hours: 168, label: '7 días' },
];

// What the address (its query) asks for: `ver=cerrados` the closed reports, `ver=cambios` the latest changes,
// `persona=<id>` one account; anything else is the open reports.
function viewOf(search) {
  const query = new URLSearchParams(search);
  const person = Number.parseInt(query.get('persona') || '', 10);
  if (Number.isInteger(person) && person > 0 && /^\d+$/.test(query.get('persona'))) {
    return { kind: 'person', id: person };
  }
  const tab = query.get('ver');
  if (tab === 'cerrados') return { kind: 'closed' };
  if (tab === 'cambios') return { kind: 'changes' };
  return { kind: 'open' };
}

// A date as it is read here: 02/01/2006 15:04. `timeZone` is for the tests.
function formatWhen(iso, timeZone) {
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return '';
  return new Intl.DateTimeFormat('es-ES', {
    day: '2-digit',
    month: '2-digit',
    year: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
    hourCycle: 'h23',
    timeZone,
  })
    .format(date)
    .replace(',', '');
}

// A report of the list as the page shows it.
function describeReport(report, timeZone) {
  return {
    id: report.id,
    placeId: report.place_id,
    placeName: report.place_name,
    reporterId: report.reporter_id,
    reporter: report.reporter,
    reason: report.reason,
    when: formatWhen(report.created_at, timeZone),
    open: Boolean(report.open),
    others: report.open ? report.other_open || 0 : 0,
    closedWhen: report.open ? '' : formatWhen(report.resolved_at, timeZone),
    closedBy: report.resolved_by || '',
    resolution: report.resolution || '',
  };
}

const KINDS = { create: 'creación', edit: 'cambio', revert: 'restauración' };

// A change of the list as the page shows it.
function describeChange(change, timeZone) {
  return {
    placeId: change.place_id,
    placeName: change.place_name,
    number: change.number,
    authorId: change.author_id,
    author: change.author,
    when: formatWhen(change.created_at, timeZone),
    kind: KINDS[change.kind] || change.kind,
    summary: change.summary || '',
  };
}

const SKIPPED = {
  changed_since: 'otra persona lo ha cambiado después',
  created: 'lo creó esta persona: no hay nada anterior a lo que volver',
  failed: 'no se ha podido restaurar',
};

// What an undo did, told in a sentence and two lists (the places that went back, and those to look at by hand).
function describeUndone(undone, hours) {
  const parts = [`${undone.restored.length} lugares restaurados`];
  if (undone.unchanged) parts.push(`${undone.unchanged} ya estaban como antes`);
  if (undone.skipped.length) parts.push(`${undone.skipped.length} sin tocar`);
  if (undone.files_removed) parts.push(`${undone.files_removed} ficheros quitados`);
  return {
    summary: `Últimas ${hours} horas: ${parts.join(', ')}.`,
    restored: undone.restored.map((p) => ({ placeId: p.place_id, placeName: p.place_name })),
    skipped: undone.skipped.map((p) => ({
      placeId: p.place_id,
      placeName: p.place_name,
      why: SKIPPED[p.reason] || '',
    })),
  };
}

// What may be done with an account: whom it is for, as the profile says.
function personActions(profile) {
  return {
    canSuspend: Boolean(profile.site && !profile.suspended && !profile.moderator),
    canReinstate: Boolean(profile.suspended),
  };
}

// What is wrong with the reason of a suspension, said to the person, or '' if it may be sent.
function checkReason(text) {
  const n = [...String(text ?? '').trim()].length;
  if (n < MIN_REASON || n > MAX_REASON) {
    return `Cuenta el motivo en unas pocas frases (entre ${MIN_REASON} y ${MAX_REASON} caracteres).`;
  }
  return '';
}

// What is wrong with the note that closes a report, or ''.
function checkNote(text) {
  return [...String(text ?? '').trim()].length > MAX_NOTE
    ? `La nota es demasiado larga: como mucho ${MAX_NOTE} caracteres.`
    : '';
}

export {
  UNDO_WINDOWS,
  checkNote,
  checkReason,
  describeChange,
  describeReport,
  describeUndone,
  formatWhen,
  personActions,
  viewOf,
};
