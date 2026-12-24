import { createBaseMap, STATE_LABELS } from '../shared/map-base.js';
import { placeMarker, pointMarker } from '../shared/map-places.js';
import { detailRows } from './details-view.js';
import { fill, h } from './dom.js';
import { mountFiles } from './files-view.js';
import { mayHaveFiles } from './files.js';
import { messageFor } from './messages.js';
import { pieceOf, runPiece } from './pieces.js';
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
import { mountDelete } from './place-delete-view.js';
import { mountText } from './text-edit-view.js';

// The page of a place, for a person who is signed in: it asks the API for the place and draws what the person may see of
// it, with the small map and the ways to edit it, see its history or report it. `L` is Leaflet, which the page loads. The
// texts that people wrote go in as text, never as markup (rich-text.js).

const ACTIONS = {
  edit: { text: 'Editar', primary: true },
  history: { text: 'Historial' },
  report: { text: 'Avisar de un problema' },
  permissions: { text: 'Permisos' },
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

  // Whoever manages the place (and whoever made it does) may delete it.
  const deleteBox = place.manageable ? h('div', { class: 'delete-box' }) : null;
  // What the home has about a place that the catalogue does not: the activities of a club.
  const activities = pieceOf(host, 'activities');
  const activitiesBox = activities ? h('section', { class: 'activities-box' }) : null;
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
    activitiesBox,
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
  // Not awaited: it is the host's own, and the page does not wait for it.
  if (activitiesBox) {
    runPiece(activities, activitiesBox, place, (e) => {
      console.error(e);
      fill(
        activitiesBox,
        h('p', { class: 'error', role: 'alert', text: 'No se han podido cargar las actividades.' }),
      );
    });
  }
  if (filesBox) await mountFiles(filesBox, host, place);
  if (deleteBox) mountDelete(deleteBox, host, place);
}

export { mountPlace };
