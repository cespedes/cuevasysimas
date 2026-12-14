import { fill, h } from './dom.js';
import { mountGrants } from './grants-view.js';
import { messageFor } from './messages.js';
import { mountVisibility } from './visibility-view.js';

// The page of the permissions of a place, for whoever manages it: how open it is and who it is granted to.

async function mountPermissions(root, host, placeId, placeUrl) {
  let place;
  let me = null;
  try {
    [place, me] = await Promise.all([
      host.api('GET', `/places/${placeId}`),
      host.api('GET', '/me').catch(() => null),
    ]);
  } catch (e) {
    fill(root, h('p', { class: 'error', role: 'alert', text: messageFor(e) }));
    return;
  }
  const back = h(
    'nav',
    { class: 'crumbs', 'aria-label': 'Migas' },
    h('a', { href: placeUrl, text: 'Volver al lugar' }),
  );
  if (!place.manageable) {
    fill(
      root,
      back,
      h('p', {
        class: 'error',
        role: 'alert',
        text: 'Solo quien gestiona el lugar puede cambiar sus permisos. Quien lo ha creado lo gestiona.',
      }),
    );
    return;
  }
  const visibilityBox = h('div', { class: 'visibility-box' });
  const grantsBox = h('div', { class: 'grants-box' });
  fill(root, back, h('h1', { text: `Permisos de «${place.name}»` }), visibilityBox, grantsBox);
  mountVisibility(visibilityBox, host, place);
  await mountGrants(grantsBox, host, place, me);
}

export { mountPermissions };
