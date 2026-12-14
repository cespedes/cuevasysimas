import { KINDS, addBody, checkName, isFixed, whyNotDelete } from './catalogue.js';
import { fill, h } from './dom.js';
import { messageFor } from './messages.js';

// The page that looks after the reference data, for whoever may (`can.manage_reference_data` of /me): the types of place, the classes of
// cavity and the geologies, each a table where a name is changed or an item deleted (if it is not fixed and no place has it), and a
// form to add one. Whatever comes from the API goes in as text, never as markup.

function mountSection(host, kind, onNotice) {
  const spec = KINDS[kind];
  const box = h('section', { class: 'catalogue-section' });
  let items = [];
  let problem = '';
  let busy = false;

  async function act(run, notice) {
    busy = true;
    problem = '';
    render();
    try {
      await run();
      items = await host.api('GET', spec.path);
      onNotice(notice);
    } catch (e) {
      problem = messageFor(e);
    }
    busy = false;
    render();
  }

  function row(item) {
    const fixed = isFixed(item);
    const why = whyNotDelete(item);
    const name = h('input', {
      type: 'text',
      value: item.name,
      maxlength: 200,
      disabled: fixed || busy,
      'aria-label': `Nombre de ${item.name}`,
    });
    const save = () => {
      const bad = checkName(name.value);
      if (bad) {
        problem = bad;
        render();
        return;
      }
      if (name.value.trim() === item.name) return;
      act(
        () => host.api('PUT', `${spec.path}/${item.id}`, { name: name.value.trim() }),
        spec.words.saved,
      );
    };
    name.addEventListener('keydown', (ev) => {
      if (ev.key === 'Enter') {
        ev.preventDefault();
        save();
      }
    });
    return h(
      'tr',
      null,
      h('td', null, name),
      h('td', { text: String(item.place_count ?? 0) }),
      h(
        'td',
        { class: 'row-actions' },
        fixed
          ? null
          : h('button', {
              type: 'button',
              class: 'secondary',
              disabled: busy,
              text: 'Guardar',
              onclick: save,
            }),
        h('button', {
          type: 'button',
          class: 'secondary danger',
          disabled: busy || Boolean(why),
          title: why,
          text: 'Borrar',
          onclick: () => {
            if (!window.confirm(spec.words.confirm)) return;
            act(() => host.api('DELETE', `${spec.path}/${item.id}`), spec.words.deleted);
          },
        }),
      ),
    );
  }

  function render() {
    const name = h('input', {
      id: `new-${kind}`,
      type: 'text',
      maxlength: 200,
      required: true,
      disabled: busy,
    });
    const state =
      kind === 'types'
        ? h('input', { type: 'checkbox', id: 'new-has-state', disabled: busy })
        : null;
    const form = h(
      'form',
      {
        class: 'inline-form',
        onsubmit: (ev) => {
          ev.preventDefault();
          const bad = checkName(name.value);
          if (bad) {
            problem = bad;
            render();
            return;
          }
          act(
            () => host.api('POST', spec.path, addBody(kind, name.value, state?.checked)),
            spec.words.added,
          );
        },
      },
      h('div', { class: 'field' }, h('label', { for: name.id, text: spec.newLabel }), name),
      state
        ? h(
            'div',
            { class: 'field' },
            h(
              'label',
              {
                for: 'new-has-state',
                title:
                  'Si lo marcas, cada lugar de este tipo dirá si está abierto, necesita permiso, es turístico o está cerrado. No se puede cambiar después.',
              },
              state,
              ' Con estado',
            ),
          )
        : null,
      h('button', { type: 'submit', disabled: busy, text: spec.add }),
    );
    fill(
      box,
      h('h2', { text: spec.title }),
      h('p', { class: 'muted', text: spec.help }),
      h(
        'div',
        { class: 'table-wrap' },
        h(
          'table',
          null,
          h(
            'thead',
            null,
            h(
              'tr',
              null,
              ['Nombre', 'Lugares', ''].map((t) => h('th', { scope: 'col', text: t })),
            ),
          ),
          h('tbody', null, items.map(row)),
        ),
      ),
      form,
      problem ? h('p', { class: 'error', role: 'alert', text: problem }) : null,
    );
  }

  return {
    box,
    async load() {
      items = await host.api('GET', spec.path);
      render();
    },
  };
}

async function mountCatalogue(root, host) {
  fill(root, h('p', { class: 'muted', role: 'status', text: 'Cargando…' }));
  let me;
  try {
    me = await host.api('GET', '/me');
  } catch (e) {
    fill(root, h('p', { class: 'error', role: 'alert', text: messageFor(e) }));
    return;
  }
  const crumbs = h(
    'nav',
    { class: 'crumbs', 'aria-label': 'Migas' },
    h('a', { href: host.link('list'), text: 'Todos los lugares' }),
  );
  if (!me?.can?.manage_reference_data) {
    fill(
      root,
      crumbs,
      h('h1', { text: 'Tipos, clases y geologías' }),
      h('p', {
        class: 'error',
        role: 'alert',
        text: 'Solo lo pueden cambiar los administradores y los moderadores.',
      }),
    );
    return;
  }
  const notice = h('p', { class: 'success', role: 'status', 'aria-live': 'polite' });
  const sections = Object.keys(KINDS).map((kind) =>
    mountSection(host, kind, (text) => (notice.textContent = text)),
  );
  fill(
    root,
    crumbs,
    h('h1', { text: 'Tipos, clases y geologías' }),
    notice,
    sections.map((s) => s.box),
  );
  try {
    await Promise.all(sections.map((s) => s.load()));
  } catch (e) {
    notice.textContent = messageFor(e);
  }
}

export { mountCatalogue };
