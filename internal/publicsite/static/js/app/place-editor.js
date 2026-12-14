import {
  FIELD_LABELS,
  POINT_KINDS,
  STATES,
  blankValues,
  bodyOf,
  checkZone,
  fieldsOfType,
  merge,
  valuesOf,
  zoneBody,
  zonePath,
} from './place-form.js';
import { fill, h } from './dom.js';
import { parseCoordinates } from '../shared/coordinates.js';
import { canLocate, degrees, locate } from './locate.js';
import { messageFor } from './messages.js';
import { copyIntoValues, defaultsFromElement } from './osm.js';
import { mountOsm } from './osm-view.js';

// The form that edits a place. It reads the place, the types and the person from the API through the host, draws the
// fields that the place lets the person change, and sends the edit with the revision that it was made on. If the place
// has changed meanwhile it says what, keeps what the person wrote and lets them decide. The logic is in place-form.js;
// this file is the page. Whatever comes from the API goes in as text, never as HTML.

const listOf = (fields) => fields.map((f) => FIELD_LABELS[f] || f).join(', ');

// The parts of a place that a person who adds one may say.
const ALL_PARTS = ['place', 'measures', 'coordinates', 'points', 'access', 'sheet'];

// With a `placeId` it edits that place; without one it adds a new place (and the form starts empty, with every part).
async function mountPlaceEditor(root, host, placeId, cancelUrl, { osm = null, at = null } = {}) {
  const isNew = !placeId;
  const load = () => host.api('GET', `/places/${placeId}`);
  let place;
  let types;
  let subtypes;
  let geologies;
  let systems;
  try {
    [place, types, subtypes, geologies, systems] = await Promise.all([
      isNew ? null : load(),
      host.api('GET', '/places/types'),
      host.api('GET', '/places/subtypes'),
      host.api('GET', '/places/geologies'),
      // The systems that the person may know of, to say which one a cavity is in; without them the cavity is just not put in one.
      host.api('GET', '/systems').catch(() => []),
    ]);
  } catch (e) {
    fill(root, h('p', { class: 'error', role: 'alert', text: messageFor(e) }));
    return;
  }
  if (isNew) place = { id: 0, name: '', editable: ALL_PARTS, points: [], revision: 1 };

  // A place that starts from an element of OpenStreetMap: what the mirror says of it is in the form for the person to check, and
  // the place is made as that element. If the mirror cannot say, it is an empty form, and the person is told.
  let fromOsm = null;
  let osmNote = '';
  if (isNew && osm) {
    try {
      const element = await host.api('GET', `/osm/elements/${osm}`);
      fromOsm = defaultsFromElement(element, types, subtypes);
      osmNote = 'Datos tomados de OpenStreetMap: revísalos y completa lo que falte.';
      place.osm_type = element.type;
      place.osm_id = element.id;
    } catch (e) {
      osmNote = `No se han podido leer los datos del elemento de OpenStreetMap (${messageFor(e)}): el formulario empieza vacío.`;
    }
  }

  // base is what the person started from (the values of the place when it was read), and values what is in the form.
  const { where: osmWhere, ...osmValues } = fromOsm || {};
  // `at` is where the person clicked on a map to make the place there: the coordinates start written (an element of OpenStreetMap
  // has its own).
  const atValues = isNew && at && !osm ? { lat: degrees(at.lat), lon: degrees(at.lon) } : {};
  const start = () =>
    isNew ? { ...blankValues(types), ...osmValues, ...atValues } : valuesOf(place);
  let base = start();
  let values = start();
  // The zone that is chosen, said as a path, and the zones that the last search found.
  let zoneName = osmWhere || place.where || '';
  let zoneQuery = '';
  let zoneOptions = null;
  let zoneProblem = '';
  let zoneNote = '';
  // The zone that was proposed from the coordinates (its id, and what is said of it): it is replaced by the next proposal, but a zone that
  // the person chose is never touched.
  let proposedZone = null;
  let zoneProposal = '';
  let lookup = 0;
  let lookupTimer = 0;
  let problems = [];
  let notes = osmNote ? [osmNote] : [];
  let saving = false;
  // The OpenStreetMap section of a place that exists: it is made once and put in the form each time it is drawn, so that it keeps its state.
  // What it copies from the element goes into the form, which is what the person saves.
  const osmBox = !isNew && place.lat != null ? h('section', { class: 'osm-box' }) : null;
  let osmForm = null;
  function copyFromOsm(field, element) {
    if (osmForm) collect(osmForm);
    const changes = copyIntoValues(values, element, field);
    if (changes) values = { ...values, ...changes };
    render();
  }
  const editable = () => place.editable || [];
  const may = (part) => editable().includes(part);

  // collect reads the form into `values`.
  function collect(form) {
    // namedItem, not form.elements[name]: a field called "length" would be the number of fields.
    zoneQuery = form.elements.namedItem('zone_query')?.value ?? zoneQuery;
    for (const name of Object.keys(values)) {
      if (name === 'points' || name === 'area_id') continue;
      const control = form.elements.namedItem(name);
      if (control) values[name] = control.value;
    }
    values.points = [...form.querySelectorAll('.point')].map((row) => {
      const f = (n) => row.querySelector(`[data-f="${n}"]`).value;
      return {
        kind: f('kind'),
        name: f('name'),
        lat: f('lat'),
        lon: f('lon'),
        altitude: f('altitude'),
        note: f('note'),
      };
    });
  }

  // The systems to choose from, and the one the cavity is in even if the person may not know it among the others.
  function systemOptions() {
    const list = systems.map((s) => ({ value: s.id, label: s.name }));
    if (values.system_id && !list.some((o) => String(o.value) === values.system_id)) {
      list.push({ value: values.system_id, label: place.system || `Sistema ${values.system_id}` });
    }
    return list;
  }

  function field(label, control, hint) {
    return h(
      'div',
      null,
      h(
        'label',
        { for: control.id },
        label,
        hint ? h('span', { class: 'muted', text: ` (${hint})` }) : null,
      ),
      control,
    );
  }
  const input = (name, extra) =>
    h('input', { id: name, name, type: 'text', value: values[name], ...extra });
  const area = (name, rows) => h('textarea', { id: name, name, rows }, values[name]);
  const select = (name, options, blank) =>
    h(
      'select',
      { id: name, name },
      blank ? h('option', { value: '', text: '—' }) : null,
      options.map((o) =>
        h('option', { value: o.value, selected: String(o.value) === values[name], text: o.label }),
      ),
    );

  // «Usar mi ubicación» (only where the browser can say): `put` gets the position to write it in its fields.
  function locateButton(put) {
    if (!canLocate()) return null;
    const status = h('span', { class: 'muted', role: 'status' });
    const button = h('button', {
      type: 'button',
      class: 'secondary',
      text: 'Usar mi ubicación',
      onclick: () => {
        button.disabled = true;
        status.textContent = 'Buscando tu posición…';
        locate(
          (p) => {
            put(p);
            status.textContent = `Precisión de unos ${Math.round(p.accuracy)} m.`;
            button.disabled = false;
          },
          (message) => {
            status.textContent = message;
            button.disabled = false;
          },
        );
      },
    });
    return h('p', { class: 'coordinates-locate' }, button, ' ', status);
  }

  function pointRow(p, i, form) {
    const row = h('div', { class: 'point' });
    const f = (n, extra) => h('input', { 'data-f': n, type: 'text', value: p[n], ...extra });
    row.append(
      ...[
        h(
          'select',
          { 'data-f': 'kind', 'aria-label': `Qué es el punto ${i + 1}` },
          POINT_KINDS.map((k) =>
            h('option', { value: k.value, selected: k.value === p.kind, text: k.label }),
          ),
        ),
        f('name', { placeholder: 'Nombre', 'aria-label': 'Nombre del punto' }),
        f('lat', {
          placeholder: 'Latitud',
          inputmode: 'decimal',
          'aria-label': 'Latitud del punto',
        }),
        f('lon', {
          placeholder: 'Longitud',
          inputmode: 'decimal',
          'aria-label': 'Longitud del punto',
        }),
        f('altitude', {
          placeholder: 'Altitud',
          inputmode: 'numeric',
          'aria-label': 'Altitud del punto',
        }),
        f('note', { placeholder: 'Nota', 'aria-label': 'Nota del punto' }),
        locateButton((p) => {
          row.querySelector('[data-f="lat"]').value = degrees(p.lat);
          row.querySelector('[data-f="lon"]').value = degrees(p.lon);
        }),
        h('button', {
          type: 'button',
          class: 'secondary',
          text: 'Quitar',
          onclick: () => {
            collect(form);
            values.points.splice(i, 1);
            render();
          },
        }),
      ].filter(Boolean),
    );
    return row;
  }

  async function save(form) {
    collect(form);
    const result = bodyOf(values, { place, types, editable: editable(), isNew });
    problems = result.problems;
    notes = [];
    if (problems.length) {
      render();
      return;
    }
    saving = true;
    render();
    try {
      if (isNew) {
        await create(result.body);
        return;
      }
      const saved = await host.api('PUT', `/places/${placeId}`, result.body);
      host.go(host.link('place', saved, saved.revision === place.revision ? 'igual' : 'guardado'));
      return;
    } catch (e) {
      saving = false;
      if (e.code === 'edit_conflict') {
        await conflict();
        return;
      }
      problems = [messageFor(e)];
    }
    render();
  }

  // A new place is made with what it says, and its other points go with it as one more change of it, as in the page of the
  // server. If they fail the place is there anyway, and the person is told.
  async function create(body) {
    const { points, ...rest } = body;
    // A place that starts from an element of OpenStreetMap is made as that element.
    const asElement =
      fromOsm && place.osm_type ? { osm_type: place.osm_type, osm_id: place.osm_id } : {};
    const created = await host.api('POST', '/places', { ...rest, ...asElement });
    let flash = 'creado';
    if (points?.length) {
      try {
        await host.api('PUT', `/places/${created.id}`, {
          ...rest,
          base_revision: created.revision,
          summary: 'Puntos del lugar',
          points,
        });
      } catch {
        flash = 'creado-sin-puntos';
      }
    }
    host.go(host.link('place', created, flash));
  }

  async function searchZones(form) {
    collect(form);
    zoneProblem = '';
    const query = zoneQuery.trim();
    if (!query) {
      zoneProblem = 'Escribe el nombre de la zona: un pueblo, una provincia, un país…';
      render();
      return;
    }
    try {
      zoneOptions = await host.api('GET', `/areas?search=${encodeURIComponent(query)}&limit=15`);
      if (!zoneOptions.length) zoneProblem = 'No hay ninguna zona con ese nombre.';
    } catch (e) {
      zoneProblem = messageFor(e);
    }
    render();
  }

  // The place has changed while the person was writing: take what the other changed and they did not, keep what they
  // wrote, and say both.
  async function conflict() {
    try {
      const fresh = await load();
      const merged = merge(base, values, valuesOf(fresh));
      values = merged.values;
      base = valuesOf(fresh);
      place = fresh;
      if (values.area_id === String(fresh.area_id)) zoneName = fresh.where || zoneName;
      problems = [];
      notes = ['Otra persona ha guardado cambios en este lugar mientras escribías.'];
      if (merged.taken.length)
        notes.push(`Se han incorporado sus cambios en: ${listOf(merged.taken)}.`);
      if (merged.conflicts.length) {
        notes.push(
          `Habéis cambiado las dos cosas distintas en: ${listOf(merged.conflicts)}. Se ha dejado lo que tú escribiste; mira el historial si quieres ver lo otro.`,
        );
      }
      notes.push('Revisa el formulario y vuelve a guardar si sigue bien.');
    } catch (e) {
      problems = [messageFor(e)];
    }
    render();
  }

  // When the coordinates change, asks which zone they are in and puts it in the zone if that is empty or still holds an earlier
  // proposal. It only helps: a failure says nothing, and a zone that the person chose (or is looking for) is not replaced.
  async function proposeZone() {
    const form = root.querySelector('form');
    if (!form) return;
    const found = parseCoordinates(
      `${form.elements.namedItem('lat')?.value}, ${form.elements.namedItem('lon')?.value}`,
    );
    const mine = ++lookup;
    const free = () => {
      if (values.area_id) return values.area_id === proposedZone;
      return !form.elements.namedItem('zone_query')?.value.trim();
    };
    if (!found || !free()) return;
    try {
      const { area } = await host.api('GET', `/areas/locate?lat=${found.lat}&lon=${found.lon}`);
      const now = root.querySelector('form');
      if (mine !== lookup || !now || !free()) return;
      if (area) {
        values.area_id = String(area.id);
        zoneName = zonePath(area);
        proposedZone = values.area_id;
        zoneProposal = `Zona propuesta a partir de las coordenadas: ${zonePath(area)}. Cámbiala si no es esa.`;
      } else if (proposedZone) {
        values.area_id = '';
        zoneName = '';
        proposedZone = null;
        zoneProposal = '';
      } else {
        return;
      }
      now.querySelector('.zone')?.replaceWith(zoneField(now));
    } catch {
      // The lookup is only a help.
    }
  }

  // A zone that is missing is added below the one that is chosen, and becomes the chosen one.
  async function addZone(form, nameInput, kindInput) {
    collect(form);
    zoneProblem = '';
    zoneNote = '';
    const wrong = checkZone(nameInput.value, kindInput.value);
    if (wrong) {
      zoneProblem = wrong;
      render();
      return;
    }
    try {
      const created = await host.api(
        'POST',
        '/areas',
        zoneBody(values.area_id, nameInput.value, kindInput.value),
      );
      values.area_id = String(created.id);
      proposedZone = null;
      zoneProposal = '';
      zoneName = `${created.name}, ${zoneName}`;
      zoneOptions = null;
      zoneNote = 'Zona añadida.';
    } catch (e) {
      zoneProblem = messageFor(e);
    }
    render();
  }

  // «Add a zone inside the chosen one», for the place whose zone is not in the tree yet.
  function zoneAdder(form) {
    const name = h('input', { id: 'zone_new_name', type: 'text', maxlength: '200' });
    const kind = h('input', {
      id: 'zone_new_kind',
      type: 'text',
      maxlength: '60',
      placeholder: 'Municipio, Valle, Barrio… (opcional si ya hay otras zonas)',
    });
    return h(
      'details',
      { class: 'zone-add' },
      h('summary', { text: '¿Falta tu zona? Añádela dentro de la elegida' }),
      h('label', {
        for: 'zone_new_name',
        text: `Nombre de la zona nueva (dentro de «${zoneName}»)`,
      }),
      name,
      h('label', { for: 'zone_new_kind', text: 'Qué clase de zona es' }),
      kind,
      h('button', {
        type: 'button',
        class: 'secondary',
        text: 'Añadir la zona',
        onclick: () => addZone(form, name, kind),
      }),
    );
  }

  // The zone: the one chosen, and a search for another (a zone is told by a name, found among those that exist).
  function zoneField(form) {
    const pick = (id) => {
      const area = zoneOptions.find((a) => String(a.id) === id);
      if (!area) return;
      collect(form);
      values.area_id = String(area.id);
      zoneName = zonePath(area);
      proposedZone = null;
      zoneProposal = '';
      zoneOptions = null;
      render();
    };
    return h(
      'div',
      { class: 'zone' },
      h('label', { for: 'zone_query', text: 'Zona' }),
      h(
        'p',
        null,
        zoneName
          ? h('strong', { text: zoneName })
          : h('em', { text: 'Todavía no has elegido la zona.' }),
      ),
      h(
        'div',
        { class: 'actions' },
        h('input', {
          id: 'zone_query',
          name: 'zone_query',
          type: 'search',
          value: zoneQuery,
          placeholder: 'Busca una zona por su nombre',
          onkeydown: (ev) => {
            if (ev.key === 'Enter') {
              ev.preventDefault();
              searchZones(form);
            }
          },
        }),
        h('button', {
          type: 'button',
          class: 'secondary',
          text: 'Buscar zona',
          onclick: () => searchZones(form),
        }),
      ),
      zoneProblem ? h('p', { class: 'error', role: 'alert', text: zoneProblem }) : null,
      zoneNote ? h('p', { class: 'flash', role: 'status', text: zoneNote }) : null,
      zoneProposal ? h('p', { class: 'flash', role: 'status', text: zoneProposal }) : null,
      values.area_id ? zoneAdder(form) : null,
      zoneOptions?.length
        ? h(
            'ul',
            { class: 'zone-options' },
            zoneOptions.map((a) =>
              h(
                'li',
                null,
                h('button', {
                  type: 'button',
                  class: 'link',
                  text: zonePath(a),
                  onclick: () => pick(String(a.id)),
                }),
              ),
            ),
          )
        : null,
    );
  }

  function render() {
    const has = fieldsOfType(types, values.type_id);
    const form = h('form', { class: 'place-form', novalidate: true });
    form.addEventListener('submit', (ev) => {
      ev.preventDefault();
      if (!saving) save(form);
    });
    form.addEventListener('input', (ev) => {
      if (ev.target.name !== 'lat' && ev.target.name !== 'lon') return;
      clearTimeout(lookupTimer);
      lookupTimer = setTimeout(proposeZone, 700);
    });
    form.append(h('h1', { text: isNew ? 'Añadir un lugar' : `Editar «${place.name}»` }));
    if (problems.length) {
      form.append(
        h(
          'div',
          { class: 'error', role: 'alert' },
          problems.map((t) => h('p', { text: t })),
        ),
      );
    }
    if (notes.length) {
      form.append(
        h(
          'div',
          { class: 'conflict', role: 'status' },
          notes.map((t) => h('p', { text: t })),
        ),
      );
    }

    if (may('place')) {
      const typeSelect = select(
        'type_id',
        types.map((t) => ({ value: t.id, label: t.name })),
      );
      typeSelect.addEventListener('change', () => {
        collect(form);
        render();
      });
      form.append(
        h(
          'fieldset',
          null,
          h('legend', { text: 'El lugar' }),
          field('Nombre', input('name', { required: true, maxlength: '200' })),
          field('Otros nombres', area('alt_names', 2), 'uno por línea'),
          field('Qué es', typeSelect),
          has.subtype
            ? field(
                'Si es una cavidad, de qué clase',
                select(
                  'subtype_id',
                  subtypes.map((s) => ({ value: s.id, label: s.name })),
                  true,
                ),
              )
            : null,
          has.subtype && systems.length
            ? field(
                'En qué sistema está',
                select('system_id', systemOptions(), true),
                'si forma parte de uno',
              )
            : null,
          has.state ? field('En qué estado está', select('state', STATES)) : null,
          zoneField(form),
        ),
      );
    }
    if (may('coordinates')) {
      form.append(
        h(
          'fieldset',
          null,
          h('legend', { text: 'Dónde está' }),
          h(
            'p',
            { class: 'muted' },
            'Coordenadas decimales (WGS84), por ejemplo 40.85123 y −3.65432. Si las tienes en otro formato, ',
            h('a', { href: '/conversor', text: 'conviértelas aquí' }),
            '.',
          ),
          h(
            'div',
            { class: 'grid2' },
            field('Latitud', input('lat', { inputmode: 'decimal' })),
            field('Longitud', input('lon', { inputmode: 'decimal' })),
            field('Altitud (m)', input('altitude', { inputmode: 'numeric' })),
          ),
          locateButton((p) => {
            form.elements.namedItem('lat').value = degrees(p.lat);
            form.elements.namedItem('lon').value = degrees(p.lon);
            form.elements.namedItem('lat').dispatchEvent(new Event('input', { bubbles: true }));
          }),
        ),
      );
    }
    if (may('measures') && has.measures) {
      form.append(
        h(
          'fieldset',
          null,
          h('legend', { text: 'Medidas' }),
          h(
            'div',
            { class: 'grid2' },
            field('Profundidad (m)', input('depth', { inputmode: 'numeric' })),
            field('Desarrollo horizontal (m)', input('length', { inputmode: 'numeric' })),
            field(
              'Geología',
              select(
                'geology_id',
                geologies.map((g) => ({ value: g.id, label: g.name })),
                true,
              ),
            ),
          ),
        ),
      );
    }
    if (may('points')) {
      form.append(
        h(
          'fieldset',
          null,
          h('legend', { text: 'Otros puntos' }),
          h('p', {
            class: 'muted',
            text: 'Aparcamiento, inicio de la aproximación, accesos… Las filas en blanco se ignoran.',
          }),
          values.points.map((p, i) => pointRow(p, i, form)),
          h('button', {
            type: 'button',
            class: 'secondary',
            text: 'Añadir otro punto',
            onclick: () => {
              collect(form);
              values.points.push({
                kind: 'other',
                name: '',
                lat: '',
                lon: '',
                altitude: '',
                note: '',
              });
              render();
            },
          }),
        ),
      );
    }
    if (may('access')) {
      form.append(h('fieldset', null, h('legend', { text: 'Cómo llegar' }), area('access', 4)));
    }
    if (may('sheet')) {
      form.append(
        h(
          'fieldset',
          null,
          h('legend', { text: 'Descripción y ficha técnica' }),
          field('Descripción', area('description', 8)),
          has.sheet
            ? field('Ficha técnica', area('technical_sheet', 6), 'solo cavidades y cañones')
            : null,
          h('p', {
            class: 'muted',
            text: 'Puedes escribir listas con «- » al principio de cada línea, **negrita** y títulos con «## ».',
          }),
        ),
      );
    }
    osmForm = form;
    if (osmBox) form.append(osmBox);
    form.append(
      ...(isNew
        ? []
        : [
            h(
              'fieldset',
              null,
              h('legend', { text: 'Tu cambio' }),
              field(
                'Qué has cambiado y por qué',
                input('summary', { maxlength: '300' }),
                'opcional',
              ),
            ),
          ]),
      h('p', {
        class: 'muted',
        text: isNew
          ? 'Lo que escribes lo verá la gente que entre en el sitio, con tu nombre en el historial. Escribe solo lo que sepas y puedas compartir.'
          : 'Lo que escribes aquí lo verá la gente que pueda ver este lugar, con tu nombre en el historial. Si no es tuyo o no estás seguro, no lo escribas.',
      }),
      h(
        'div',
        { class: 'actions' },
        h('button', {
          type: 'submit',
          disabled: saving,
          text: saving ? 'Guardando…' : isNew ? 'Añadir el lugar' : 'Guardar los cambios',
        }),
        h('a', { href: cancelUrl || '/', text: 'Cancelar' }),
      ),
    );
    fill(root, form);
  }

  if (!editable().length) {
    fill(
      root,
      h('p', { class: 'error', role: 'alert', text: 'Este lugar no se puede editar desde aquí.' }),
    );
    return;
  }
  render();
  if (isNew && at && !osm) proposeZone();
  if (osmBox) mountOsm(osmBox, host, place, { into: copyFromOsm });
}

export { mountPlaceEditor };
