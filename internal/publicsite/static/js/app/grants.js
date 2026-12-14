// The logic of the panel that says who a place is granted to, with no page in it. A grant gives a principal a level of access:
// `see` (every part of the place), `edit` (also change it) or `manage` (also change how open it is, who it is granted to, and delete
// it). A principal is a person (`person:<issuer>:<subject>`), everybody an issuer vouches for (`org:<issuer>`), a group
// (`group:<issuer>/<group>`) or a role (`role:<issuer>/<role>`). The page that draws it is grants-view.js.

const LEVELS = [
  { value: 'see', label: 'Ver todo' },
  { value: 'edit', label: 'Ver y cambiar' },
  { value: 'manage', label: 'Gestionar' },
];

// What a person may be given a grant for, by the kind of principal that the form builds (a person is never typed: nobody knows the
// subject that an issuer has for somebody; the grant of whoever made the place is there from the start).
const KINDS = [
  { value: 'group', label: 'Un grupo' },
  { value: 'role', label: 'Un rol' },
  { value: 'org', label: 'Todas las personas de una organización' },
];

const MAX_GRANTS = 50;
const MAX_PRINCIPAL = 300;

// The principal that a kind, an issuer and a name make, or null if they do not make one.
function principalOf(kind, issuer, name) {
  const i = String(issuer ?? '').trim();
  const n = String(name ?? '').trim();
  if (!/^[A-Za-z0-9][A-Za-z0-9_.-]{0,62}$/.test(i)) return null;
  if (kind === 'org') return `org:${i}`;
  if (kind !== 'group' && kind !== 'role') return null;
  if (!n || /[\p{Cc}]/u.test(n)) return null;
  const principal = `${kind}:${i}/${n}`;
  return principal.length <= MAX_PRINCIPAL ? principal : null;
}

// What a principal is, for the person to read: { kind, label }.
function describePrincipal(principal) {
  const [kind, rest = ''] = String(principal).split(/:(.*)/s, 2);
  switch (kind) {
    case 'person': {
      const issuer = rest.split(':')[0];
      return { kind, label: `Una persona (de ${issuer})` };
    }
    case 'org':
      return { kind, label: `Todas las personas de ${rest}` };
    case 'group':
    case 'role': {
      const [issuer, name] = rest.split(/\/(.*)/s, 2);
      return { kind, label: `${kind === 'group' ? 'Grupo' : 'Rol'} «${name}» de ${issuer}` };
    }
    default:
      return { kind: 'other', label: String(principal) };
  }
}

const levelLabel = (level) => LEVELS.find((l) => l.value === level)?.label ?? level;

// The list with the grant added, or its level changed if the principal is already there.
function withGrant(list, grant) {
  const rest = list.filter((g) => g.principal !== grant.principal);
  return [...rest, { principal: grant.principal, level: grant.level }].sort((a, b) =>
    a.principal < b.principal ? -1 : a.principal > b.principal ? 1 : 0,
  );
}

const withoutGrant = (list, principal) => list.filter((g) => g.principal !== principal);

// What is wrong with adding a grant to the list, said to the person, or '' if it may be added.
function checkNewGrant(list, kind, issuer, name) {
  const principal = principalOf(kind, issuer, name);
  if (!principal) {
    return kind === 'org'
      ? 'Escribe el nombre de la organización: letras, cifras, puntos, guiones o guiones bajos.'
      : 'Escribe la organización y el nombre: la organización con letras, cifras, puntos o guiones, y el nombre del grupo o del rol sin saltos de línea.';
  }
  if (!list.some((g) => g.principal === principal) && list.length >= MAX_GRANTS) {
    return `Un lugar tiene como mucho ${MAX_GRANTS} permisos.`;
  }
  return '';
}

// Whether two lists are the same grants.
const sameGrants = (a, b) => JSON.stringify(a) === JSON.stringify(b);

export {
  KINDS,
  LEVELS,
  MAX_GRANTS,
  checkNewGrant,
  describePrincipal,
  levelLabel,
  principalOf,
  sameGrants,
  withGrant,
  withoutGrant,
};
