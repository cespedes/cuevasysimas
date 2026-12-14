import {
  checkKind,
  checkName,
  moveZoneBody,
  renameZoneBody,
  whyNotDeleteZone,
  zoneLine,
} from './catalogue.js';
import { fill, h } from './dom.js';
import { messageFor } from './messages.js';
import { zoneBody, zonePath } from './place-form.js';

// The page that looks after the zones, for whoever may (`can.manage_reference_data` of /me): look one up, rename it or change its kind,
// move it below another, add another inside it, and delete it if nothing is in it. Merging two zones is not here, on purpose: it moves
// everything in one to the other and cannot be undone, so it is done only through the API. Whatever comes from the API goes in as text.

async function mountZones(root, host) {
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
  const title = h('h1', { text: 'Zonas' });
  if (!me?.can?.manage_reference_data) {
    fill(
      root,
      crumbs,
      title,
      h('p', {
        class: 'error',
        role: 'alert',
        text: 'Solo lo pueden cambiar los administradores y los moderadores.',
      }),
    );
    return;
  }

  let zone = null; // The zone looked after, as GET /areas/{id} gives it.
  let found = null; // The zones the last search found, for `searching`: 'find' (the zone to look after) or 'move' (where to move it).
  let searching = null;
  let notice = '';
  let problem = '';
  let busy = false;
  let asked = 0; // The newest search: an older answer is dropped.

  async function search(text, purpose) {
    const mine = ++asked;
    searching = purpose;
    found = null;
    problem = '';
    render();
    try {
      const list = text.trim()
        ? await host.api('GET', `/areas?search=${encodeURIComponent(text.trim())}&limit=15`)
        : [];
      if (mine === asked) found = list;
    } catch (e) {
      if (mine === asked) problem = messageFor(e);
    }
    if (mine === asked) render();
  }

  async function open(id, said = '') {
    busy = true;
    problem = '';
    render();
    try {
      zone = await host.api('GET', `/areas/${id}`);
      notice = said;
      found = null;
      searching = null;
    } catch (e) {
      problem = messageFor(e);
    }
    busy = false;
    render();
  }

  async function act(run, said) {
    busy = true;
    problem = '';
    notice = '';
    render();
    try {
      await run();
      busy = false;
      // What was done is said; a zone that is still there is read again, with its new counts.
      if (zone) await open(zone.id, said);
      else {
        notice = said;
        found = null;
        searching = null;
        render();
      }
      return;
    } catch (e) {
      problem = messageFor(e);
    }
    busy = false;
    render();
  }

  function searchBox(purpose, label, inputId) {
    const input = h('input', {
      id: inputId,
      type: 'search',
      autocomplete: 'off',
      placeholder: 'escribe parte del nombre…',
    });
    const go = () => search(input.value, purpose);
    input.addEventListener('keydown', (ev) => {
      if (ev.key === 'Enter') {
        ev.preventDefault();
        go();
      }
    });
    return h(
      'div',
      { class: 'field' },
      h('label', { for: inputId, text: label }),
      input,
      ' ',
      h('button', { type: 'button', class: 'secondary', text: 'Buscar', onclick: go }),
    );
  }

  function results(purpose, choose) {
    if (searching !== purpose || found === null) return null;
    if (found.length === 0)
      return h('p', { class: 'muted', text: 'No hay ninguna zona con ese nombre.' });
    return h(
      'ul',
      { class: 'zone-results' },
      found.map((a) =>
        h(
          'li',
          null,
          h('button', {
            type: 'button',
            class: 'secondary',
            disabled: busy,
            text: zonePath(a),
            onclick: () => choose(a),
          }),
          h('span', { class: 'muted', text: ` ${a.kind}` }),
        ),
      ),
    );
  }

  function panel() {
    if (!zone) return null;
    const name = h('input', {
      id: 'zone-name',
      type: 'text',
      value: zone.name,
      maxlength: 200,
      required: true,
    });
    const kind = h('input', {
      id: 'zone-kind',
      type: 'text',
      value: zone.kind,
      maxlength: 60,
      required: true,
    });
    const why = whyNotDeleteZone(zone);
    const newName = h('input', { id: 'zone-new-name', type: 'text', maxlength: 200 });
    const newKind = h('input', {
      id: 'zone-new-kind',
      type: 'text',
      maxlength: 60,
      placeholder: 'en blanco: la de las zonas de dentro',
    });
    const fail = (text) => {
      problem = text;
      render();
    };
    return h(
      'section',
      { class: 'zone-panel' },
      h('h2', { text: zone.name }),
      h('p', { class: 'muted', text: zoneLine(zone) }),
      h(
        'form',
        {
          class: 'inline-form',
          onsubmit: (ev) => {
            ev.preventDefault();
            const bad = checkName(name.value) || checkKind(kind.value);
            if (bad) return fail(bad);
            act(
              () => host.api('PUT', `/areas/${zone.id}`, renameZoneBody(name.value, kind.value)),
              'Zona guardada.',
            );
          },
        },
        h('div', { class: 'field' }, h('label', { for: 'zone-name', text: 'Nombre' }), name),
        h('div', { class: 'field' }, h('label', { for: 'zone-kind', text: 'Tipo de zona' }), kind),
        h('button', { type: 'submit', disabled: busy, text: 'Guardar' }),
      ),
      h(
        'div',
        { class: 'zone-move' },
        h('h3', { text: 'Mover' }),
        h('p', {
          class: 'muted',
          text: 'Se mueve con todo lo que tiene dentro. Elige la zona en la que debe estar, o ninguna para que sea un país.',
        }),
        searchBox('move', 'Mover dentro de', 'zone-move-search'),
        results('move', (a) =>
          act(
            () => host.api('PUT', `/areas/${zone.id}`, moveZoneBody(zone, a.id)),
            `Movida dentro de ${a.name}.`,
          ),
        ),
        h('button', {
          type: 'button',
          class: 'secondary',
          disabled: busy || !zone.parent_id,
          text: 'Que no esté dentro de ninguna zona',
          onclick: () =>
            act(
              () => host.api('PUT', `/areas/${zone.id}`, moveZoneBody(zone, null)),
              'Ahora es un país.',
            ),
        }),
      ),
      h(
        'form',
        {
          class: 'inline-form',
          onsubmit: (ev) => {
            ev.preventDefault();
            const bad =
              checkName(newName.value) || (newKind.value.trim() ? checkKind(newKind.value) : '');
            if (bad) return fail(bad);
            act(
              () => host.api('POST', '/areas', zoneBody(zone.id, newName.value, newKind.value)),
              'Zona añadida.',
            );
          },
        },
        h('h3', { text: 'Añadir una zona dentro' }),
        h('div', { class: 'field' }, h('label', { for: 'zone-new-name', text: 'Nombre' }), newName),
        h(
          'div',
          { class: 'field' },
          h('label', { for: 'zone-new-kind', text: 'Tipo de zona' }),
          newKind,
        ),
        h('button', { type: 'submit', disabled: busy, text: 'Añadir' }),
      ),
      h(
        'p',
        { class: 'actions' },
        h('button', {
          type: 'button',
          class: 'secondary danger',
          disabled: busy || Boolean(why),
          title: why,
          text: 'Borrar zona',
          onclick: () => {
            if (!window.confirm(`¿Borrar la zona «${zone.name}»?`)) return;
            const gone = zone;
            act(async () => {
              await host.api('DELETE', `/areas/${gone.id}`);
              zone = null;
            }, 'Zona borrada.');
          },
        }),
      ),
    );
  }

  function render() {
    fill(
      root,
      crumbs,
      title,
      h('p', {
        class: 'muted',
        text: 'Busca una zona (un país, una provincia, un municipio…) para cambiarle el nombre, moverla, borrarla o añadir otra dentro.',
      }),
      searchBox('find', 'Zona', 'zone-search'),
      results('find', (a) => open(a.id)),
      notice ? h('p', { class: 'success', role: 'status', text: notice }) : null,
      problem ? h('p', { class: 'error', role: 'alert', text: problem }) : null,
      panel(),
    );
  }
  render();
}

export { mountZones };
