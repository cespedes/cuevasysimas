import { fill, h } from './dom.js';
import { checkFile, describeFile, mayAttach, uploadForm } from './files.js';
import { messageFor } from './messages.js';

// The photos and documents of a place, in the page of the place: the list, with the image or the name of each, and, for
// whoever may, the form to attach one and the button to remove what they may. It asks the API, so what a person may see
// is what the API gives them. What is written in a name or a caption goes in as text, never as markup. They are those of a
// place, or of a system with `kind: 'systems'` (and `canAttach`, whether the person may attach: a system has no `editable`).

async function mountFiles(
  box,
  host,
  place,
  { kind = 'places', canAttach = mayAttach(place), heading = 'Fotos y ficheros' } = {},
) {
  let files = [];
  let notice = '';
  let problem = '';
  let busy = false;

  const load = async () => {
    files = (await host.api('GET', `/${kind}/${place.id}/files`)).map(describeFile);
  };

  async function attach(input, title) {
    const file = input.files?.[0];
    const wrong = checkFile(file);
    if (wrong) {
      problem = wrong;
      notice = '';
      render();
      return;
    }
    busy = true;
    problem = '';
    notice = '';
    render();
    try {
      await host.api('POST', `/${kind}/${place.id}/files`, uploadForm(file, title));
      await load();
      notice = 'Fichero añadido.';
    } catch (e) {
      problem = messageFor(e);
    }
    busy = false;
    render();
  }

  async function remove(file) {
    if (busy) return;
    busy = true;
    problem = '';
    notice = '';
    render();
    try {
      await host.api('DELETE', `/${kind}/${place.id}/files/${file.id}`);
      await load();
      notice = 'Fichero quitado.';
    } catch (e) {
      problem = messageFor(e);
    }
    busy = false;
    render();
  }

  function item(file) {
    const url = host.fileUrl(place.id, file.id, kind);
    return h(
      'li',
      null,
      file.image
        ? h('a', { href: url }, h('img', { src: url, alt: file.label, loading: 'lazy' }))
        : h('a', { class: 'doc', href: url, text: file.name }),
      h(
        'p',
        { class: 'caption' },
        file.title ? `${file.title} · ` : null,
        h('span', { class: 'muted', text: file.size }),
      ),
      file.removable
        ? h('button', {
            type: 'button',
            class: 'secondary small',
            disabled: busy,
            text: 'Quitar',
            'aria-label': `Quitar ${file.label}`,
            onclick: () => remove(file),
          })
        : null,
    );
  }

  function form() {
    const input = h('input', {
      type: 'file',
      id: 'file',
      name: 'file',
      accept: 'image/jpeg,image/png,image/gif,image/webp,application/pdf',
      required: true,
    });
    const title = h('input', { type: 'text', id: 'title', name: 'title', maxlength: '200' });
    const f = h(
      'form',
      { class: 'form upload', novalidate: true },
      h('label', { for: 'file', text: 'Añadir una foto o un PDF' }),
      input,
      h('label', { for: 'title', text: 'Pie (opcional)' }),
      title,
      h('p', {
        class: 'muted',
        text: 'Imágenes y PDF, de hasta 10 MB. Solo las personas que han entrado las ven. Sube solo lo que hayas hecho tú o puedas compartir.',
      }),
      h('button', { type: 'submit', disabled: busy, text: busy ? 'Añadiendo…' : 'Añadir' }),
    );
    f.addEventListener('submit', (ev) => {
      ev.preventDefault();
      if (!busy) attach(input, title.value);
    });
    return f;
  }

  function render() {
    fill(
      box,
      h(
        'section',
        { class: 'files', 'aria-labelledby': 'files-title' },
        h('h2', { id: 'files-title', text: heading }),
        notice ? h('p', { class: 'flash', role: 'status', text: notice }) : null,
        problem ? h('p', { class: 'error', role: 'alert', text: problem }) : null,
        files.length
          ? h('ul', { class: 'gallery' }, files.map(item))
          : h('p', { class: 'muted', text: 'Todavía no hay fotos ni ficheros.' }),
        canAttach ? form() : null,
      ),
    );
  }

  try {
    await load();
  } catch (e) {
    // A person who may not have them is not told that there are any: nothing is drawn.
    if (e.code !== 'forbidden' && e.code !== 'not_found') {
      fill(box, h('p', { class: 'error', role: 'alert', text: messageFor(e) }));
    }
    return;
  }
  if (files.length || canAttach) render();
}

export { mountFiles };
