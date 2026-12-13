import { h } from './dom.js';
import { messageFor } from './messages.js';
import { canRestore, describe, restoreBody } from './place-history.js';

// The page that shows the history of a place in the site and restores a version of it, through the API.

async function mountHistory(root, host, placeId, placeUrl) {
  let place;
  let history;
  let notice = '';
  let problem = '';
  let busy = false;

  const load = async () => {
    [place, history] = await Promise.all([
      host.api('GET', `/places/${placeId}`),
      host.api('GET', `/places/${placeId}/history`),
    ]);
  };

  async function restore(number) {
    if (busy) return;
    busy = true;
    notice = '';
    problem = '';
    render();
    try {
      const saved = await host.api(
        'POST',
        `/places/${placeId}/revert`,
        restoreBody(number, history.latest),
      );
      notice =
        saved.revision === history.latest
          ? 'El lugar ya estaba así: no hay nada que restaurar.'
          : `Se ha restaurado la versión ${number}.`;
    } catch (e) {
      problem =
        e.code === 'edit_conflict'
          ? 'El lugar ha cambiado mientras mirabas. Revisa cómo está ahora y vuelve a intentarlo.'
          : messageFor(e);
    }
    try {
      await load();
    } catch (e) {
      problem = messageFor(e);
    }
    busy = false;
    render();
  }

  function render() {
    const mayEdit = (place.editable || []).includes('place');
    const items = history.revisions.map((revision, index) => {
      const d = describe(revision);
      return h(
        'li',
        null,
        h(
          'div',
          { class: 'rev-head' },
          h('strong', { text: d.title }),
          ` · ${d.when} · ${d.author}`,
          d.badge ? h('span', { class: 'badge', text: d.badge }) : null,
        ),
        d.summary ? h('p', { class: 'summary', text: `«${d.summary}»` }) : null,
        d.changes.length
          ? h(
              'dl',
              { class: 'changes' },
              d.changes.map((c) =>
                h(
                  'div',
                  null,
                  h('dt', { text: c.label }),
                  h(
                    'dd',
                    null,
                    c.old ? h('del', { text: c.old }) : null,
                    c.old && c.new ? ' → ' : null,
                    c.new ? h('ins', { text: c.new }) : null,
                  ),
                ),
              ),
            )
          : null,
        canRestore(index, mayEdit)
          ? h('button', {
              type: 'button',
              class: 'secondary',
              disabled: busy,
              text: 'Restaurar esta versión',
              onclick: () => restore(d.number),
            })
          : null,
      );
    });
    root.replaceChildren(
      h(
        'nav',
        { class: 'crumbs', 'aria-label': 'Migas' },
        h('a', { href: placeUrl, text: 'Volver al lugar' }),
      ),
      h('h1', { text: `Historial de «${place.name}»` }),
      h('p', {
        class: 'muted',
        text: 'Cada cambio queda guardado: nada se borra. Si algo está mal, restaura una versión anterior.',
      }),
      notice ? h('p', { class: 'flash', role: 'status', text: notice }) : null,
      problem ? h('p', { class: 'error', role: 'alert', text: problem }) : null,
      h('ol', { class: 'history' }, items),
    );
  }

  try {
    await load();
  } catch (e) {
    root.replaceChildren(h('p', { class: 'error', role: 'alert', text: messageFor(e) }));
    return;
  }
  render();
}

export { mountHistory };
