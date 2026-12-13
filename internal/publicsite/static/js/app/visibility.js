// The logic of the panel that says how open a place is, with no page in it. The rules are the API's: each level is private,
// registered or public; the location, the content and who edits are never more open than the place; and a protected place
// is closed to anybody but those it is granted to. The page that draws it is visibility-view.js.

const AUDIENCES = [
  { value: 'private', label: 'Solo quien tiene acceso concedido' },
  { value: 'registered', label: 'Las personas registradas' },
  { value: 'public', label: 'Cualquiera' },
];

// Who may change a place besides those it is granted to: nobody, or the registered who may see it.
const EDITORS = AUDIENCES.slice(0, 2);

const RANK = { private: 0, registered: 1, public: 2 };

// The levels of the visibility of a place as the API gives it, with what is missing filled in.
function valuesOf(visibility) {
  return {
    place: visibility?.place || 'private',
    location: visibility?.location || 'private',
    content: visibility?.content || 'private',
    edit: visibility?.edit || 'private',
    protected: Boolean(visibility?.protected),
  };
}

// The values after the person changed one of them, with the others brought into what the API accepts: what is more open
// than the place is closed to its level, and protecting the place closes everything.
function change(values, field, value) {
  const next = { ...values, [field]: field === 'protected' ? Boolean(value) : value };
  if (next.protected) {
    return {
      place: 'private',
      location: 'private',
      content: 'private',
      edit: 'private',
      protected: true,
    };
  }
  for (const f of ['location', 'content', 'edit']) {
    if (RANK[next[f]] > RANK[next.place]) next[f] = next.place;
  }
  if (next.edit === 'public') next.edit = 'registered';
  return next;
}

// The body of the API for the values.
const body = (values) => ({ ...values });

// What the levels mean together, for the person who is about to save.
function describe(values) {
  if (values.protected) return 'Protegido: solo lo ve y lo cambia quien tiene acceso concedido.';
  const who = {
    private: 'solo quien tiene acceso',
    registered: 'las personas registradas',
    public: 'cualquiera',
  };
  return `El lugar lo ve ${who[values.place]}; dónde está, ${who[values.location]}; su contenido, ${who[values.content]}; y lo cambia ${values.edit === 'registered' ? 'cualquier persona registrada que lo vea' : 'solo quien tiene acceso'}.`;
}

export { AUDIENCES, EDITORS, body, change, describe, valuesOf };
