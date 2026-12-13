import { h } from './dom.js';
import { messageFor } from './messages.js';
import { checkReason } from './place-history.js';

// The page that reports a problem in a place, through the API.

async function mountReport(root, host, placeId, placeUrl) {
  let place;
  try {
    place = await host.api('GET', `/places/${placeId}`);
  } catch (e) {
    root.replaceChildren(h('p', { class: 'error', role: 'alert', text: messageFor(e) }));
    return;
  }
  const back = h(
    'nav',
    { class: 'crumbs', 'aria-label': 'Migas' },
    h('a', { href: placeUrl, text: 'Volver al lugar' }),
  );

  function form(problem, reason, busy) {
    const box = h('textarea', { id: 'reason', name: 'reason', rows: 5, maxlength: 1000 }, reason);
    const f = h(
      'form',
      { class: 'form', novalidate: true },
      h('label', { for: 'reason', text: '¿Qué pasa?' }),
      box,
      h('p', {
        class: 'muted',
        text: 'Por ejemplo: un texto que es publicidad, un lugar repetido, algo que no debería ser público. Si puedes corregirlo tú, edita el lugar.',
      }),
      h('button', { type: 'submit', disabled: busy, text: busy ? 'Enviando…' : 'Enviar el aviso' }),
    );
    f.addEventListener('submit', (ev) => {
      ev.preventDefault();
      if (!busy) send(box.value);
    });
    root.replaceChildren(
      back,
      h('h1', { text: 'Avisar de un problema' }),
      h('p', { class: 'lead', text: `«${place.name}»` }),
      problem ? h('p', { class: 'error', role: 'alert', text: problem }) : null,
      f,
    );
  }

  async function send(text) {
    const checked = checkReason(text);
    if (checked.problem) {
      form(checked.problem, text, false);
      return;
    }
    form('', text, true);
    try {
      await host.api('POST', `/places/${placeId}/reports`, { reason: checked.reason });
    } catch (e) {
      form(messageFor(e), text, false);
      return;
    }
    root.replaceChildren(
      back,
      h('h1', { text: 'Gracias' }),
      h('p', { text: 'Hemos recibido tu aviso.' }),
      h('p', {
        class: 'muted',
        text: 'Alguien lo revisará. Mientras tanto, si es algo que puedes corregir tú, puedes editar el lugar.',
      }),
    );
  }

  form('', '', false);
}

export { mountReport };
