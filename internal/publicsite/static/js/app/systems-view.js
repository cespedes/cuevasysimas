import { fill, h } from './dom.js';
import { messageFor } from './messages.js';
import { cavityCount, checkSystem, countLine, filterSystems, systemBody } from './systems.js';

// The list of the systems of cavities, for a person who is signed in: the systems that they may know exist, each with the cavities
// that they may know exist, a search, and, for whoever may (`can.manage_systems` of /me), the form to make one. Whatever
// comes from the API goes in as text, never as markup.

async function mountSystems(root, host) {
  fill(root, h('p', { class: 'muted', role: 'status', text: 'Cargando…' }));
  let systems;
  let manage = false;
  try {
    systems = await host.api('GET', '/systems');
    manage = Boolean((await host.api('GET', '/me').catch(() => null))?.can?.manage_systems);
  } catch (e) {
    fill(root, h('p', { class: 'error', role: 'alert', text: messageFor(e) }));
    return;
  }

  let q = '';
  let adding = false;
  let problem = '';
  let busy = false;
  const search = h('input', {
    id: 'systems-search',
    type: 'search',
    autocomplete: 'off',
    placeholder: 'nombre del sistema o de una cavidad…',
  });
  const count = h('p', { class: 'count', role: 'status', 'aria-live': 'polite' });
  const table = h('div', { class: 'table-wrap' });
  const creation = h('div');

  function row(s) {
    return h(
      'tr',
      null,
      h('td', null, h('a', { href: host.link('system', s) }, h('strong', { text: s.name }))),
      h(
        'td',
        null,
        s.places.length
          ? s.places.flatMap((p, i) => [
              i ? ', ' : null,
              h('a', { href: host.link('place', p), text: p.name }),
              p.subtype ? h('span', { class: 'muted', text: ` (${p.subtype})` }) : null,
            ])
          : h('span', { class: 'muted', text: cavityCount(s) }),
      ),
    );
  }

  function render() {
    const shown = filterSystems(systems, q);
    count.textContent = countLine(shown.length, systems.length);
    fill(
      table,
      shown.length
        ? h(
            'table',
            { class: 'places' },
            h(
              'thead',
              null,
              h(
                'tr',
                null,
                h('th', { scope: 'col', text: 'Sistema' }),
                h('th', { scope: 'col', text: 'Cavidades' }),
              ),
            ),
            h('tbody', null, shown.map(row)),
          )
        : null,
    );
  }

  async function create(values) {
    const wrong = checkSystem(values);
    if (wrong) {
      problem = wrong;
      drawCreation();
      return;
    }
    busy = true;
    problem = '';
    drawCreation();
    try {
      const made = await host.api('POST', '/systems', systemBody(values));
      host.go(host.link('system', made));
    } catch (e) {
      problem = messageFor(e);
      busy = false;
      drawCreation();
    }
  }

  function drawCreation() {
    if (!manage) return;
    if (!adding) {
      fill(
        creation,
        h('button', {
          type: 'button',
          class: 'button secondary small',
          text: '+ Nuevo sistema',
          onclick: () => {
            adding = true;
            drawCreation();
          },
        }),
      );
      return;
    }
    const name = h('input', {
      id: 'system-name',
      type: 'text',
      maxlength: '200',
      required: true,
      disabled: busy,
    });
    const description = h('textarea', { id: 'system-description', rows: 6, disabled: busy });
    const form = h(
      'form',
      {
        class: 'place-form',
        novalidate: true,
        onsubmit: (event) => {
          event.preventDefault();
          if (!busy) create({ name: name.value, description: description.value });
        },
      },
      h('h2', { text: 'Nuevo sistema' }),
      h('label', { for: 'system-name', text: 'Nombre' }),
      name,
      h('label', { for: 'system-description', text: 'Descripción (opcional)' }),
      description,
      h('p', {
        class: 'muted',
        text: 'Admite enlaces, **negrita**, *cursiva*, listas con «- », títulos con «# » y «---». Las cavidades se añaden en la página del sistema.',
      }),
      problem ? h('p', { class: 'error', role: 'alert', text: problem }) : null,
      h(
        'p',
        { class: 'actions' },
        h('button', {
          type: 'submit',
          class: 'button',
          disabled: busy,
          text: busy ? 'Creando…' : 'Crear sistema',
        }),
        ' ',
        h('button', {
          type: 'button',
          class: 'button secondary',
          disabled: busy,
          text: 'Cancelar',
          onclick: () => {
            adding = false;
            problem = '';
            drawCreation();
          },
        }),
      ),
    );
    fill(creation, form);
    name.focus();
  }

  search.addEventListener('input', () => {
    q = search.value;
    render();
  });
  fill(
    root,
    h(
      'nav',
      { class: 'crumbs', 'aria-label': 'Migas' },
      h('a', { href: host.link('list'), text: 'Todos los lugares' }),
    ),
    h('h1', { text: 'Sistemas' }),
    h('p', {
      class: 'lead',
      text: 'Un sistema es un conjunto de cavidades que se comunican bajo tierra: cada boca es un lugar, y el sistema reúne lo que se sabe de todas, con su descripción y sus fotos y documentos.',
    }),
    creation,
    h(
      'div',
      { class: 'filters' },
      h(
        'div',
        { class: 'field' },
        h('label', { for: 'systems-search', text: 'Buscar sistemas' }),
        search,
      ),
    ),
    count,
    table,
  );
  drawCreation();
  render();
}

export { mountSystems };
