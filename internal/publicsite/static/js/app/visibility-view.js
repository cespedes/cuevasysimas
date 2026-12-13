import { fill, h } from './dom.js';
import { messageFor } from './messages.js';
import { AUDIENCES, EDITORS, body, change, describe, valuesOf } from './visibility.js';

// The panel that says how open a place is, in the page of the place, for whoever manages it (`place.manageable`): the
// levels of the place, of where it is, of its content and of who edits it, and whether it is protected. It sends them
// all at once, as the API takes them.

function mountVisibility(box, host, place, onSaved) {
  let values = valuesOf(place.visibility);
  let notice = '';
  let problem = '';
  let busy = false;

  async function save() {
    if (busy) return;
    busy = true;
    notice = '';
    problem = '';
    render();
    try {
      const saved = await host.api('PUT', `/places/${place.id}/settings/visibility`, body(values));
      place = { ...place, visibility: saved.visibility };
      values = valuesOf(saved.visibility);
      notice = 'Visibilidad guardada.';
      onSaved?.(saved);
    } catch (e) {
      problem = messageFor(e);
    }
    busy = false;
    render();
  }

  function select(id, label, field, options) {
    return h(
      'div',
      null,
      h('label', { for: id, text: label }),
      h(
        'select',
        {
          id,
          disabled: values.protected,
          onchange: (ev) => {
            values = change(values, field, ev.target.value);
            render();
          },
        },
        options.map((o) =>
          h('option', { value: o.value, selected: o.value === values[field], text: o.label }),
        ),
      ),
    );
  }

  function render() {
    fill(
      box,
      h(
        'section',
        { class: 'visibility', 'aria-labelledby': 'visibility-title' },
        h('h2', { id: 'visibility-title', text: 'Visibilidad del lugar' }),
        notice ? h('p', { class: 'flash', role: 'status', text: notice }) : null,
        problem ? h('p', { class: 'error', role: 'alert', text: problem }) : null,
        h(
          'form',
          {
            class: 'form',
            onsubmit: (ev) => {
              ev.preventDefault();
              save();
            },
          },
          select('vis-place', 'Quién sabe que existe', 'place', AUDIENCES),
          select('vis-location', 'Quién ve dónde está', 'location', AUDIENCES),
          select(
            'vis-content',
            'Quién ve el contenido (descripción, ficha y ficheros)',
            'content',
            AUDIENCES,
          ),
          select(
            'vis-edit',
            'Quién puede cambiarlo, además de quien tiene acceso',
            'edit',
            EDITORS,
          ),
          h(
            'div',
            null,
            h('input', {
              id: 'vis-protected',
              type: 'checkbox',
              checked: values.protected,
              onchange: (ev) => {
                values = change(values, 'protected', ev.target.checked);
                render();
              },
            }),
            h('label', {
              for: 'vis-protected',
              text: ' Protegido (murciélagos, arqueología, terreno privado…): nada se abre a nadie',
            }),
          ),
          h('p', { class: 'muted', text: describe(values) }),
          h('button', {
            type: 'submit',
            disabled: busy,
            text: busy ? 'Guardando…' : 'Guardar visibilidad',
          }),
        ),
      ),
    );
  }

  render();
}

export { mountVisibility };
