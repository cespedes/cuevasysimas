import { fill, h } from './dom.js';
import { messageFor } from './messages.js';
import {
  UNDO_WINDOWS,
  checkNote,
  checkReason,
  describeChange,
  describeReport,
  describeUndone,
  personActions,
  viewOf,
} from './moderation.js';

// The moderation page: the reports to read and close, what people changed lately, and one person, with what to do about
// someone who abuses the site. It only asks the API, which lets in only moderators. Everything that people wrote goes
// in as text, never as markup.

const TABS = [
  { kind: 'open', tab: undefined, label: 'Avisos abiertos' },
  { kind: 'closed', tab: 'cerrados', label: 'Avisos cerrados' },
  { kind: 'changes', tab: 'cambios', label: 'Últimos cambios' },
];

async function mountModeration(root, host, search) {
  const view = viewOf(search);
  let data = null;
  let openCount = 0;
  let notice = '';
  let problem = '';
  let undone = null;
  let busy = false;

  async function load() {
    const get = (path) => host.api('GET', `/moderation${path}`);
    const [open, main] = await Promise.all([
      get('/reports'),
      view.kind === 'open'
        ? null
        : view.kind === 'closed'
          ? get('/reports?state=closed')
          : view.kind === 'changes'
            ? get('/changes')
            : Promise.all([get(`/people/${view.id}`), get(`/changes?account=${view.id}`)]),
    ]);
    openCount = open.length;
    data = view.kind === 'open' ? open : main;
  }

  // Does something to the API, then reads again what the page shows; the answer of the action is given to `then`.
  async function act(fn, done) {
    if (busy) return;
    busy = true;
    problem = '';
    notice = '';
    render();
    try {
      const result = await fn();
      await load();
      done?.(result);
    } catch (e) {
      problem = messageFor(e);
    }
    busy = false;
    render();
  }

  const placeLink = (id) => host.link('place', { id });
  const historyLink = (id) => host.link('history', { id });
  const personLink = (id) => host.link('moderation', { person: id });

  function tabs() {
    return h(
      'nav',
      { class: 'tabs', 'aria-label': 'Moderación' },
      TABS.map((t) =>
        h('a', {
          href: host.link('moderation', { tab: t.tab }),
          'aria-current': t.kind === view.kind ? 'page' : null,
          text: t.kind === 'open' && openCount ? `${t.label} (${openCount})` : t.label,
        }),
      ),
    );
  }

  function reportItem(raw) {
    const r = describeReport(raw);
    const note = h('input', {
      type: 'text',
      id: `note-${r.id}`,
      maxlength: '500',
      placeholder: 'Nota (opcional): qué se ha hecho',
    });
    const close = (ev) => {
      ev.preventDefault();
      const wrong = checkNote(note.value);
      if (wrong) {
        problem = wrong;
        render();
        return;
      }
      act(
        () => host.api('POST', `/moderation/reports/${r.id}/close`, { note: note.value.trim() }),
        () => {
          notice = 'Aviso cerrado.';
        },
      );
    };
    return h(
      'li',
      null,
      h(
        'div',
        { class: 'rev-head' },
        h('a', { href: placeLink(r.placeId) }, h('strong', { text: r.placeName })),
        ' · ',
        h('a', { href: historyLink(r.placeId), text: 'historial' }),
        ` · ${r.when} · `,
        h('a', { href: personLink(r.reporterId), text: r.reporter }),
        r.open && r.others
          ? h('span', { class: 'badge', text: `${r.others} más sobre este lugar` })
          : null,
      ),
      h('p', { class: 'reason', text: r.reason }),
      r.open
        ? h(
            'form',
            { class: 'inline-form', onsubmit: close },
            h('label', { for: `note-${r.id}`, class: 'visually-hidden', text: 'Nota' }),
            note,
            h('button', {
              type: 'submit',
              class: 'secondary',
              disabled: busy,
              text: 'Cerrar aviso',
            }),
          )
        : h('p', {
            class: 'muted',
            text: `Cerrado el ${r.closedWhen} por ${r.closedBy}${r.resolution ? `: «${r.resolution}»` : ''}.`,
          }),
    );
  }

  function changeList(list) {
    if (!list.length) return h('p', { text: 'No hay cambios.' });
    return h(
      'ul',
      { class: 'reports' },
      list.map((raw) => {
        const c = describeChange(raw);
        return h(
          'li',
          null,
          h(
            'div',
            { class: 'rev-head' },
            h('a', { href: placeLink(c.placeId) }, h('strong', { text: c.placeName })),
            ' · ',
            h('a', { href: historyLink(c.placeId), text: 'historial' }),
            ` · ${c.when} · `,
            h('a', { href: personLink(c.authorId), text: c.author }),
            h('span', { class: 'badge', text: c.kind }),
          ),
          c.summary ? h('p', { class: 'reason', text: c.summary }) : null,
        );
      }),
    );
  }

  function personView() {
    const [profile, changes] = data;
    const can = personActions(profile);
    const hours = h(
      'select',
      { id: 'hours' },
      UNDO_WINDOWS.map((w) =>
        h('option', { value: String(w.hours), selected: w.hours === 24, text: w.label }),
      ),
    );
    const reason = h('textarea', {
      id: 'reason',
      rows: '3',
      required: true,
      minlength: '3',
      maxlength: '500',
    });
    const result = undone ? describeUndone(undone.result, undone.hours) : null;
    return [
      h(
        'nav',
        { class: 'crumbs', 'aria-label': 'Migas' },
        h('a', {
          href: host.link('moderation', { tab: 'cambios' }),
          text: 'Volver a los últimos cambios',
        }),
      ),
      h('h1', { text: profile.name }),
      h(
        'p',
        null,
        profile.site
          ? `Cuenta registrada en el sitio${profile.created_at ? ` el ${describeReport({ created_at: profile.created_at, open: true }).when.slice(0, 10)}` : ''}. `
          : 'Esta cuenta no se registró en el sitio: viene de otra organización o se ha eliminado. ',
        profile.moderator ? h('span', { class: 'badge', text: 'moderación' }) : null,
        profile.suspended
          ? h('span', { class: 'badge badge-closed', text: 'cuenta suspendida' })
          : null,
      ),
      profile.suspended
        ? [
            h('p', {
              text: `Cuenta suspendida por ${profile.suspended_by}: «${profile.reason}».`,
            }),
            h('button', {
              type: 'button',
              class: 'secondary',
              disabled: busy,
              text: 'Reactivar la cuenta',
              onclick: () =>
                act(
                  () => host.api('POST', `/moderation/people/${profile.id}/reinstate`),
                  () => {
                    notice = 'Cuenta reactivada.';
                  },
                ),
            }),
          ]
        : null,
      h(
        'section',
        { 'aria-labelledby': 'undo' },
        h('h2', { id: 'undo', text: 'Deshacer sus cambios' }),
        result
          ? h(
              'div',
              { class: 'flash', role: 'status' },
              h('p', { text: result.summary }),
              result.restored.length
                ? h(
                    'ul',
                    null,
                    result.restored.map((p) =>
                      h('li', null, h('a', { href: historyLink(p.placeId), text: p.placeName })),
                    ),
                  )
                : null,
              result.skipped.length
                ? [
                    h('p', { text: 'Hay que mirarlos a mano:' }),
                    h(
                      'ul',
                      null,
                      result.skipped.map((p) =>
                        h(
                          'li',
                          null,
                          h('a', { href: historyLink(p.placeId), text: p.placeName }),
                          `: ${p.why}.`,
                        ),
                      ),
                    ),
                  ]
                : null,
            )
          : null,
        h('p', {
          class: 'muted',
          text: 'Devuelve cada lugar que ha cambiado a como estaba antes de sus cambios, como una versión nueva en el historial (no se borra nada). Un lugar que otra persona ha cambiado después, o que creó ella, se deja como está y se avisa. Los ficheros que añadió en ese periodo se quitan.',
        }),
        h(
          'form',
          {
            class: 'inline-form',
            onsubmit: (ev) => {
              ev.preventDefault();
              const n = Number(hours.value);
              act(
                () => host.api('POST', `/moderation/people/${profile.id}/undo`, { hours: n }),
                (result) => {
                  undone = { result, hours: n };
                },
              );
            },
          },
          h('label', { for: 'hours', text: 'Cambios de las últimas' }),
          hours,
          h('button', { type: 'submit', class: 'danger', disabled: busy, text: 'Deshacer' }),
        ),
      ),
      can.canSuspend
        ? h(
            'section',
            { 'aria-labelledby': 'suspend' },
            h('h2', { id: 'suspend', text: 'Suspender la cuenta' }),
            h('p', {
              class: 'muted',
              text: 'No podrá entrar ni editar. Lo que ha hecho se queda, con su nombre, y se puede reactivar después. Se cierran sus sesiones.',
            }),
            h(
              'form',
              {
                class: 'form',
                onsubmit: (ev) => {
                  ev.preventDefault();
                  const wrong = checkReason(reason.value);
                  if (wrong) {
                    problem = wrong;
                    render();
                    return;
                  }
                  act(
                    () =>
                      host.api('POST', `/moderation/people/${profile.id}/suspend`, {
                        reason: reason.value.trim(),
                      }),
                    () => {
                      notice = 'Cuenta suspendida.';
                    },
                  );
                },
              },
              h('label', { for: 'reason', text: 'Motivo (solo lo ven los moderadores)' }),
              reason,
              h('button', { type: 'submit', class: 'danger', disabled: busy, text: 'Suspender' }),
            ),
          )
        : null,
      h('h2', { text: 'Sus últimos cambios' }),
      changeList(changes),
    ];
  }

  function render() {
    const body =
      view.kind === 'person'
        ? personView()
        : view.kind === 'changes'
          ? [
              h('p', {
                class: 'muted',
                text: 'Los últimos cambios en cualquier lugar, los más recientes primero. Pulsa un nombre para ver todo lo que ha hecho esa persona y, si hace falta, deshacerlo.',
              }),
              changeList(data),
            ]
          : [
              view.kind === 'open'
                ? h('p', {
                    class: 'muted',
                    text: 'Los avisos de las personas registradas, los más antiguos primero. Un aviso se cierra cuando ya se ha mirado, haya hecho falta actuar o no.',
                  })
                : null,
              data.length
                ? h('ul', { class: 'reports' }, data.map(reportItem))
                : h('p', {
                    text:
                      view.kind === 'open'
                        ? 'No hay avisos pendientes.'
                        : 'Todavía no se ha cerrado ningún aviso.',
                  }),
            ];
    fill(
      root,
      view.kind === 'person' ? null : [h('h1', { text: 'Moderación' }), tabs()],
      notice ? h('p', { class: 'flash', role: 'status', text: notice }) : null,
      problem ? h('p', { class: 'error', role: 'alert', text: problem }) : null,
      body,
    );
  }

  try {
    await load();
  } catch (e) {
    fill(root, h('p', { class: 'error', role: 'alert', text: messageFor(e) }));
    return;
  }
  render();
}

export { mountModeration };
