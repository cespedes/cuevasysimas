import {
  FIELD_LABELS,
  POINT_KINDS,
  STATES,
  bodyOf,
  fieldsOfType,
  merge,
  valuesOf,
} from './place-form.js';

// The form that edits a place. It reads the place, the types and the person from the API through the host, draws the
// fields that the place lets the person change, and sends the edit with the revision that it was made on. If the place
// has changed meanwhile it says what, keeps what the person wrote and lets them decide. The logic is in place-form.js;
// this file is the page. Whatever comes from the API goes in as text, never as HTML.

function h(tag, attrs, ...children) {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs || {})) {
    if (v === false || v === null || v === undefined) continue;
    if (k === 'class') el.className = v;
    else if (k === 'text') el.textContent = v;
    else if (k.startsWith('on')) el.addEventListener(k.slice(2), v);
    else el.setAttribute(k, v === true ? '' : v);
  }
  for (const c of children.flat()) {
    if (c === null || c === undefined || c === false) continue;
    el.append(c.nodeType ? c : document.createTextNode(c));
  }
  return el;
}

const MESSAGES = {
  too_many_changes: 'Has hecho muchos cambios seguidos. Espera un rato y vuelve a guardar.',
  text_too_long: 'Hay un texto demasiado largo.',
  too_many_points: 'Hay demasiados puntos.',
  forbidden: 'Este lugar no se puede editar desde aquí.',
  unauthorized: 'Tu sesión ya no vale. Entra de nuevo y vuelve a intentarlo.',
  not_found: 'Este lugar ya no está.',
};

const listOf = (fields) => fields.map((f) => FIELD_LABELS[f] || f).join(', ');

async function mountPlaceEditor(root, host, placeId, cancelUrl) {
  const load = () => host.api('GET', `/places/${placeId}`);
  let place;
  let types;
  let subtypes;
  let geologies;
  try {
    [place, types, subtypes, geologies] = await Promise.all([
      load(),
      host.api('GET', '/places/types'),
      host.api('GET', '/places/subtypes'),
      host.api('GET', '/places/geologies'),
    ]);
  } catch (e) {
    root.replaceChildren(
      h('p', { class: 'error', role: 'alert', text: MESSAGES[e.code] || e.message }),
    );
    return;
  }

  // base is what the person started from (the values of the place when it was read), and values what is in the form.
  let base = valuesOf(place);
  let values = valuesOf(place);
  let problems = [];
  let notes = [];
  let saving = false;
  const editable = () => place.editable || [];
  const may = (part) => editable().includes(part);

  // collect reads the form into `values`.
  function collect(form) {
    // namedItem, not form.elements[name]: a field called "length" would be the number of fields.
    for (const name of Object.keys(values)) {
      if (name === 'points') continue;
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

  function pointRow(p, i, form) {
    const f = (n, extra) => h('input', { 'data-f': n, type: 'text', value: p[n], ...extra });
    return h(
      'div',
      { class: 'point' },
      h(
        'select',
        { 'data-f': 'kind', 'aria-label': `Qué es el punto ${i + 1}` },
        POINT_KINDS.map((k) =>
          h('option', { value: k.value, selected: k.value === p.kind, text: k.label }),
        ),
      ),
      f('name', { placeholder: 'Nombre', 'aria-label': 'Nombre del punto' }),
      f('lat', { placeholder: 'Latitud', inputmode: 'decimal', 'aria-label': 'Latitud del punto' }),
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
    );
  }

  async function save(form) {
    collect(form);
    const result = bodyOf(values, { place, types, editable: editable() });
    problems = result.problems;
    notes = [];
    if (problems.length) {
      render();
      return;
    }
    saving = true;
    render();
    try {
      const saved = await host.api('PUT', `/places/${placeId}`, result.body);
      host.go(host.link('place', saved, saved.revision === place.revision ? 'igual' : 'guardado'));
      return;
    } catch (e) {
      saving = false;
      if (e.code === 'edit_conflict') {
        await conflict();
        return;
      }
      problems = [MESSAGES[e.code] || e.message];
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
      problems = [MESSAGES[e.code] || e.message];
    }
    render();
  }

  function render() {
    const has = fieldsOfType(types, values.type_id);
    const form = h('form', { class: 'place-form', novalidate: true });
    form.addEventListener('submit', (ev) => {
      ev.preventDefault();
      if (!saving) save(form);
    });
    form.append(h('h1', { text: `Editar «${place.name}»` }));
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
          { class: 'warning', role: 'status' },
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
          has.state ? field('En qué estado está', select('state', STATES)) : null,
          h(
            'p',
            { class: 'muted' },
            'Zona: ',
            h('strong', { text: place.where || '' }),
            '. Para cambiarla usa ',
            h('a', { href: `${cancelUrl}/editar`, text: 'el formulario sencillo' }),
            '.',
          ),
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
    form.append(
      h(
        'fieldset',
        null,
        h('legend', { text: 'Tu cambio' }),
        field('Qué has cambiado y por qué', input('summary', { maxlength: '300' }), 'opcional'),
      ),
      h('p', {
        class: 'muted',
        text: 'Lo que escribes aquí lo verá la gente que pueda ver este lugar, con tu nombre en el historial. Si no es tuyo o no estás seguro, no lo escribas.',
      }),
      h(
        'div',
        { class: 'actions' },
        h('button', {
          type: 'submit',
          disabled: saving,
          text: saving ? 'Guardando…' : 'Guardar los cambios',
        }),
        h('a', { href: cancelUrl || '/', text: 'Cancelar' }),
      ),
    );
    root.replaceChildren(form);
  }

  if (!editable().length) {
    root.replaceChildren(h('p', { class: 'error', role: 'alert', text: MESSAGES.forbidden }));
    return;
  }
  render();
}

export { mountPlaceEditor };
