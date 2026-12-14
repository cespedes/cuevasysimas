import { fill, h } from './dom.js';
import { messageFor } from './messages.js';

// «Borrar el lugar»: asks to be sure, deletes the place with its points and files, and goes to the list. A place that a client uses
// is not deleted, and the page says so.
function mountDelete(box, host, place) {
  const say = h('p', { class: 'error', role: 'alert' });
  const button = h('button', {
    type: 'button',
    class: 'danger',
    text: 'Borrar el lugar',
    onclick: async () => {
      if (!window.confirm(`¿Borrar «${place.name}», con sus puntos y sus ficheros?`)) return;
      button.disabled = true;
      say.textContent = '';
      try {
        await host.api('DELETE', `/places/${place.id}`);
        host.go(host.link('list'));
      } catch (e) {
        say.textContent = messageFor(e);
        button.disabled = false;
      }
    },
  });
  fill(box, h('p', { class: 'actions' }, button), say);
}

export { mountDelete };
