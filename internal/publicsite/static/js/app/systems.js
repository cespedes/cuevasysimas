import { normalize } from './places-list.js';

// The logic of the systems of cavities, with no page in it: how the list is searched, what a system needs to be saved, which
// cavities may be put in one, and what the page says of who made it. The pages that draw it are systems-view.js and
// system-view.js. A system is a group of cavities that connect underground: each mouth is a place, and the system gathers
// what is known of all of them, with a description and files of its own.

const MAX_NAME_LENGTH = 200;

// What a search looks in: the name of the system and the names of its cavities.
const searchText = (system) =>
  normalize([system.name, ...system.places.map((p) => p.name)].join(' '));

// The systems that fit the search: every word of it is somewhere in the name of the system or of one of its cavities.
function filterSystems(systems, q = '') {
  const words = normalize(q).split(' ').filter(Boolean);
  return systems.filter((s) => {
    const text = searchText(s);
    return words.every((w) => text.includes(w));
  });
}

// The line that says how many systems there are.
function countLine(shown, total) {
  if (total === 0) return 'Todavía no hay ningún sistema.';
  if (shown === 0) return 'Ningún sistema coincide con la búsqueda.';
  return `${shown} de ${total} sistemas`;
}

// How many cavities a system has, in words.
function cavityCount(system) {
  const n = system.places.length;
  if (n === 0) return 'Todavía sin cavidades';
  return n === 1 ? '1 cavidad' : `${n} cavidades`;
}

// What is wrong with a system that is about to be saved, said to the person, or '' if it may be sent.
function checkSystem({ name = '', description = '' } = {}) {
  const trimmed = String(name).trim();
  if (!trimmed) return 'Escribe el nombre del sistema.';
  if ([...trimmed].length > MAX_NAME_LENGTH)
    return `El nombre es demasiado largo: como mucho ${MAX_NAME_LENGTH} caracteres.`;
  if (String(description).length > 20000) return 'La descripción es demasiado larga.';
  return '';
}

// The body that the API takes to create or change a system: no description is none.
function systemBody({ name = '', description = '' } = {}) {
  return { name: String(name).trim(), description: String(description ?? '').trim() || null };
}

// The cavities that may be put in the system, from the list of places: only a cavity can be in a system, and one that is in
// another says so, since putting it here takes it from there. { id, name, system, label }.
function cavityChoices(places, system) {
  const here = new Set(system.places.map((p) => p.id));
  return places
    .filter((p) => p.kind === 'cave' && !here.has(p.id))
    .map((p) => {
      const elsewhere = p.system_id && p.system_id !== system.id ? p.system : null;
      return {
        id: p.id,
        name: p.name,
        system: elsewhere,
        label: `${p.name} — ${p.subtype || p.type_name} (${p.where})${elsewhere ? ` · en «${elsewhere}»` : ''}`,
      };
    });
}

// The choice that what was written means: the label of one as the list offered it, or else the name, if only one has it.
function resolveChoice(choices, text) {
  const wanted = String(text ?? '').trim();
  if (!wanted) return null;
  const exact = choices.find((c) => c.label === wanted);
  if (exact) return exact;
  const byName = choices.filter((c) => normalize(c.name) === normalize(wanted));
  return byName.length === 1 ? byName[0] : null;
}

// The cavities of the system as they are to be after one is added or taken out: the API takes them whole.
const idsWith = (system, id) => [...new Set([...system.places.map((p) => p.id), id])];
const idsWithout = (system, id) => system.places.map((p) => p.id).filter((x) => x !== id);

// The day and the hour as people read them in Spain. The date and the time are formatted apart and joined here: how a
// locale joins them (a comma, «a las») changes with the version of the browser or of Node.
function when(iso) {
  const date = new Date(iso);
  const zone = { timeZone: 'Europe/Madrid' };
  const day = date.toLocaleDateString('es-ES', {
    ...zone,
    day: 'numeric',
    month: 'long',
    year: 'numeric',
  });
  const hour = date.toLocaleTimeString('es-ES', {
    ...zone,
    hour: '2-digit',
    minute: '2-digit',
    hourCycle: 'h23',
  });
  return `${day}, ${hour}`;
}

// Who made the system and who last changed it, as a sentence.
function authorship(system) {
  const made = `Creado por ${system.created_by} el ${when(system.created_at)}.`;
  if (system.updated_at === system.created_at) return made;
  return `${made} Último cambio de ${system.updated_by} el ${when(system.updated_at)}.`;
}

export {
  MAX_NAME_LENGTH,
  authorship,
  cavityChoices,
  cavityCount,
  checkSystem,
  countLine,
  filterSystems,
  idsWith,
  idsWithout,
  resolveChoice,
  systemBody,
};
