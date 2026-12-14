import { fill, h } from './dom.js';
import {
  KINDS,
  LEVELS,
  checkNewGrant,
  describePrincipal,
  principalOf,
  withGrant,
  withoutGrant,
} from './grants.js';
import { messageFor } from './messages.js';

// The panel that says who a place is granted to, for whoever manages it (`place.manageable`): each grant is a principal with a level,
// which can be changed or taken away, and a grant can be added for a group, a role or a whole organization. It sends the list whole,
// as the API takes it. `me` is what /me says of the person (its `issuer` starts the form).

async function mountGrants(box, host, place, me) {
  let list;
  try {
    list = await host.api('GET', `/places/${place.id}/settings/grants`);
  } catch (e) {
    fill(box, h('p', { class: 'error', role: 'alert', text: messageFor(e) }));
    return;
  }
  let notice = '';
  let problem = '';
  let busy = false;
  let draft = { kind: 'group', issuer: me?.issuer || '', name: '', level: 'edit' };

  async function save(next, done) {
    if (busy) return;
    busy = true;
    notice = '';
    problem = '';
    render();
    try {
      const saved = await host.api('PUT', `/places/${place.id}/settings/grants`, next);
      list = saved?.grants ?? next;
      notice = done;
    } catch (e) {
      problem = messageFor(e);
    }
    busy = false;
    render();
  }

  function row(grant) {
    const { label } = describePrincipal(grant.principal);
    return h(
      'li',
      { class: 'grant' },
      h('span', { class: 'grant-who', text: label }),
      h(
        'select',
        {
          'aria-label': `Qué puede hacer: ${label}`,
          disabled: busy,
          onchange: (ev) =>
            save(
              withGrant(list, { principal: grant.principal, level: ev.target.value }),
              'Permiso cambiado.',
            ),
        },
        LEVELS.map((l) =>
          h('option', { value: l.value, selected: l.value === grant.level, text: l.label }),
        ),
      ),
      h('button', {
        type: 'button',
        class: 'secondary',
        disabled: busy,
        text: 'Quitar',
        onclick: () => {
          if (
            grant.level === 'manage' &&
            list.filter((g) => g.level === 'manage').length === 1 &&
            !window.confirm(
              'Es el único permiso de gestión: si lo quitas, solo podrán gestionar el lugar los moderadores. ¿Quitarlo?',
            )
          ) {
            return;
          }
          save(withoutGrant(list, grant.principal), 'Permiso quitado.');
        },
      }),
    );
  }

  function adder() {
    const kind = h(
      'select',
      {
        id: 'grant-kind',
        onchange: (ev) => {
          draft = { ...draft, kind: ev.target.value };
          render();
        },
      },
      KINDS.map((k) =>
        h('option', { value: k.value, selected: k.value === draft.kind, text: k.label }),
      ),
    );
    const issuer = h('input', {
      id: 'grant-issuer',
      type: 'text',
      value: draft.issuer,
      autocomplete: 'off',
      oninput: (ev) => {
        draft = { ...draft, issuer: ev.target.value };
      },
    });
    const name = h('input', {
      id: 'grant-name',
      type: 'text',
      value: draft.name,
      autocomplete: 'off',
      oninput: (ev) => {
        draft = { ...draft, name: ev.target.value };
      },
    });
    const level = h(
      'select',
      {
        id: 'grant-level',
        onchange: (ev) => {
          draft = { ...draft, level: ev.target.value };
        },
      },
      LEVELS.map((l) =>
        h('option', { value: l.value, selected: l.value === draft.level, text: l.label }),
      ),
    );
    return h(
      'form',
      {
        class: 'form grant-add',
        onsubmit: (ev) => {
          ev.preventDefault();
          const wrong = checkNewGrant(list, draft.kind, draft.issuer, draft.name);
          if (wrong) {
            problem = wrong;
            notice = '';
            render();
            return;
          }
          const principal = principalOf(draft.kind, draft.issuer, draft.name);
          draft = { ...draft, name: '' };
          save(withGrant(list, { principal, level: draft.level }), 'Permiso añadido.');
        },
      },
      h('h3', { text: 'Dar un permiso' }),
      h('label', { for: 'grant-kind', text: 'A quién' }),
      kind,
      h('label', {
        for: 'grant-issuer',
        text: 'Organización (el nombre con el que se conoce, como «katiuskas-intranet»)',
      }),
      issuer,
      draft.kind === 'org'
        ? null
        : h('label', {
            for: 'grant-name',
            text: draft.kind === 'group' ? 'Nombre del grupo' : 'Nombre del rol',
          }),
      draft.kind === 'org' ? null : name,
      h('label', { for: 'grant-level', text: 'Qué puede hacer' }),
      level,
      h('button', { type: 'submit', disabled: busy, text: 'Dar el permiso' }),
    );
  }

  function render() {
    fill(
      box,
      h(
        'section',
        { class: 'grants', 'aria-labelledby': 'grants-title' },
        h('h2', { id: 'grants-title', text: 'Quién tiene acceso' }),
        h('p', {
          class: 'muted',
          text: 'Estas personas y grupos ven todo el lugar, sea cual sea su visibilidad. «Ver y cambiar» les deja también cambiarlo; «Gestionar», además, decidir quién lo ve, dar y quitar permisos y borrarlo. Los moderadores lo gestionan siempre.',
        }),
        notice ? h('p', { class: 'flash', role: 'status', text: notice }) : null,
        problem ? h('p', { class: 'error', role: 'alert', text: problem }) : null,
        list.length
          ? h('ul', { class: 'grant-list' }, list.map(row))
          : h('p', {
              class: 'muted',
              text: 'Nadie tiene un permiso concedido; solo los moderadores lo gestionan.',
            }),
        adder(),
      ),
    );
  }

  render();
}

export { mountGrants };
