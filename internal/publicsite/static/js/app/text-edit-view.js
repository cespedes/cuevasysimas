import { fill, h } from './dom.js';
import { messageFor } from './messages.js';
import { renderRichText } from './rich-text.js';
import { patchBody } from './text-edit.js';

// One of the long texts of the page of a place (the access, the description, the technical sheet): it shows it and, to whoever may
// change it, offers to do so right there, with the whole text in front, as they are often long. It changes only that text
// (PATCH /places/{id}), on the revision the page has, and the revision of the page is the one that results, so the next text
// that is changed starts from it. `place` is the one of the page and is updated.

const HINT = 'Admite enlaces, **negrita**, *cursiva*, listas con «- », títulos con «# » y «---».';

function mountText(box, host, place, spec) {
  let editing = false;
  let busy = false;
  let notice = '';
  let problem = '';
  // What is written in the form, kept while it is sent and if it fails, so that nothing typed is lost.
  let draft = null;

  async function save(value) {
    draft = value;
    const body = patchBody(place, spec.field, value);
    if (!body) {
      editing = false;
      draft = null;
      notice = 'No hay nada que cambiar.';
      render();
      return;
    }
    busy = true;
    problem = '';
    render();
    try {
      const saved = await host.api('PATCH', `/places/${place.id}`, body);
      place[spec.field] = saved[spec.field] ?? null;
      place.revision = saved.revision;
      editing = false;
      draft = null;
      notice = 'Guardado.';
    } catch (e) {
      problem =
        e.code === 'edit_conflict'
          ? 'Alguien ha cambiado este lugar mientras tanto. Recarga la página para verlo y vuelve a intentarlo.'
          : messageFor(e);
    }
    busy = false;
    render();
  }

  function form() {
    const id = `text-${spec.field}`;
    const area = h('textarea', {
      id,
      name: spec.field,
      rows: 14,
      disabled: busy,
      'aria-describedby': `${id}-hint`,
    });
    area.value = draft ?? place[spec.field] ?? '';
    return h(
      'form',
      {
        class: 'place-form',
        onsubmit: (event) => {
          event.preventDefault();
          save(area.value);
        },
      },
      h('label', { for: id, class: 'visually-hidden', text: spec.title }),
      area,
      h('p', { id: `${id}-hint`, class: 'muted', text: HINT }),
      problem ? h('p', { class: 'error', role: 'alert', text: problem }) : null,
      h(
        'p',
        { class: 'actions' },
        h('button', {
          type: 'submit',
          class: 'button',
          disabled: busy,
          text: busy ? 'Guardando…' : 'Guardar',
        }),
        ' ',
        h('button', {
          type: 'button',
          class: 'button secondary',
          disabled: busy,
          text: 'Cancelar',
          onclick: () => {
            editing = false;
            draft = null;
            problem = '';
            render();
          },
        }),
      ),
    );
  }

  function render() {
    const text = place[spec.field];
    fill(
      box,
      h(
        'h2',
        null,
        spec.title,
        spec.editable && !editing
          ? [
              ' ',
              h('button', {
                type: 'button',
                class: 'button secondary small',
                text: text ? 'Editar' : 'Añadir',
                'aria-label': `${text ? 'Editar' : 'Añadir'}: ${spec.title}`,
                onclick: () => {
                  editing = true;
                  draft = null;
                  notice = '';
                  render();
                },
              }),
            ]
          : null,
      ),
      notice && !editing ? h('p', { class: 'muted', role: 'status', text: notice }) : null,
      editing
        ? form()
        : text
          ? renderRichText(text)
          : h('p', { class: 'muted', text: 'Todavía no hay texto.' }),
    );
    if (editing) box.querySelector('textarea')?.focus();
  }

  render();
}

export { mountText };
