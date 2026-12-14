import { createBaseMap, STATE_LABELS } from '../shared/map-base.js';
import { placeMarker, pointMarker } from '../shared/map-places.js';
import { detailRows } from './details-view.js';
import { fill, h } from './dom.js';
import { mountFiles } from './files-view.js';
import { mountVisibility } from './visibility-view.js';
import { mayHaveFiles } from './files.js';
import { messageFor } from './messages.js';
import {
  STATE_HELP,
  actionsOf,
  contentSections,
  detailsOf,
  leadOf,
  mapOf,
  pointRows,
  textSections,
} from './place-info.js';
import { canGuide } from './position.js';
import { mountOsm } from './osm-view.js';
import { mountText } from './text-edit-view.js';

// The page of a place, for a person who is signed in: it asks the API for the place and draws what the person may see of
// it, with the small map and the ways to edit it, see its history or report it. `L` is Leaflet, which the page loads. The
// texts that people wrote go in as text, never as markup (rich-text.js).

const ACTIONS = {
  edit: { text: 'Editar', primary: true },
  history: { text: 'Historial' },
  report: { text: 'Avisar de un problema' },
};

function drawMap(L, element, data) {
  const { map } = createBaseMap(L, element);
  placeMarker(L, data, { radius: 9 }).addTo(map).bindTooltip(data.name);
  const points = [[data.lat, data.lon]];
  for (const point of data.points) {
    pointMarker(L, point).addTo(map);
    points.push([point.lat, point.lon]);
  }
  if (points.length > 1) map.fitBounds(L.latLngBounds(points), { padding: [30, 30], maxZoom: 16 });
  else map.setView(points[0], 14);
}

async function mountPlace(root, host, L, placeId) {
  fill(root, h('p', { class: 'muted', role: 'status', text: 'Cargando…' }));
  let place;
  try {
    place = await host.api('GET', `/places/${placeId}`);
  } catch (e) {
    fill(root, h('p', { class: 'error', role: 'alert', text: messageFor(e) }));
    return;
  }

  const map = mapOf(place);
  const mapBox = map
    ? h('div', { class: 'map small', role: 'region', 'aria-label': 'Mapa del lugar' })
    : null;

  // The compass is offered only on a phone, where somebody can walk with it.
  const guide = canGuide();
  const details = detailRows(host, detailsOf(place), guide);

  // Whoever manages the place (the moderators, for what the people of the site made) says how open it is.
  const visibilityBox = place.manageable ? h('div', { class: 'visibility-box' }) : null;
  // Whoever manages the place, or made it and nobody else has changed it, may delete it (`deletable`).
  const deleteBox = place.deletable ? h('div', { class: 'delete-box' }) : null;
  const filesBox = mayHaveFiles(place) ? h('div', { class: 'files-box' }) : null;
  // OpenStreetMap, for whoever may look at its mirror (`can.manage_osm`).
  const manageOsm = Boolean((await host.api('GET', '/me').catch(() => null))?.can?.manage_osm);
  const osmBox = manageOsm && place.lat != null ? h('section', { class: 'osm-box' }) : null;
  const points = pointRows(place);
  const section = (title, body) => h('section', null, h('h2', { text: title }), body);
  // The long texts are each in a box of their own, which shows it and lets whoever may change it do so there.
  const texts = (list) =>
    list.map((spec) => ({ spec, box: h('section', { class: 'text-block' }) }));
  const before = texts(textSections(place));
  const after = texts(contentSections(place));

  fill(
    root,
    h(
      'nav',
      { class: 'crumbs', 'aria-label': 'Migas' },
      h('a', { href: host.link('list'), text: 'Todos los lugares' }),
    ),
    h('h1', { text: place.name }),
    h('p', { class: 'lead', text: leadOf(place) }),
    place.state
      ? h(
          'p',
          null,
          h('span', { class: `badge badge-${place.state}`, text: STATE_LABELS[place.state] || '' }),
          ' ',
          h('span', { class: 'muted', text: STATE_HELP[place.state] || '' }),
        )
      : null,
    mapBox,
    h('dl', { class: 'details' }, details),
    before.map((t) => t.box),
    points.length
      ? section(
          'Otros puntos',
          h(
            'table',
            { class: 'points' },
            h(
              'thead',
              null,
              h(
                'tr',
                null,
                ['Tipo', 'Nombre', 'Coordenadas'].map((t) => h('th', { scope: 'col', text: t })),
              ),
            ),
            h(
              'tbody',
              null,
              points.map((p) =>
                h(
                  'tr',
                  null,
                  h('td', { text: p.kind }),
                  h('td', { text: p.name }),
                  h(
                    'td',
                    null,
                    `${p.coordinates} · `,
                    h('a', {
                      href: p.href,
                      target: '_blank',
                      rel: 'noopener noreferrer nofollow',
                      text: 'ver',
                    }),
                    guide
                      ? [
                          ' · ',
                          h('a', {
                            href: host.link('compass', {
                              lat: p.lat,
                              lon: p.lon,
                              name: p.name || place.name,
                              id: place.id,
                            }),
                            text: 'Rumbo',
                          }),
                        ]
                      : null,
                  ),
                ),
              ),
            ),
          ),
        )
      : null,
    after.map((t) => t.box),
    osmBox,
    filesBox,
    visibilityBox,
    deleteBox,
    h(
      'p',
      { class: 'actions place-actions' },
      actionsOf(place).map((a) =>
        h('a', {
          class: ACTIONS[a].primary ? 'button' : 'button secondary',
          href: host.link(a, place),
          text: ACTIONS[a].text,
        }),
      ),
    ),
    h('p', {
      class: 'muted warning',
      text: 'La información es orientativa y puede haber cambiado. Visitar cuevas, simas y cañones tiene riesgos: hágalo con la preparación y el material adecuados, y respete los permisos de acceso y la conservación del lugar.',
    }),
  );
  for (const t of [...before, ...after]) mountText(t.box, host, place, t.spec);
  if (map && mapBox) drawMap(L, mapBox, map);
  if (osmBox) mountOsm(osmBox, host, place);
  if (filesBox) await mountFiles(filesBox, host, place);
  if (visibilityBox) mountVisibility(visibilityBox, host, place);
  if (deleteBox) mountDelete(deleteBox, host, place);
}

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

export { mountPlace };
