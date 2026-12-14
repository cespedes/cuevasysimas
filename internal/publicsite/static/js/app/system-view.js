import { createBaseMap, STATE_LABELS } from '../shared/map-base.js';
import { placeMarker, pointMarker } from '../shared/map-places.js';
import { detailRows } from './details-view.js';
import { fill, h } from './dom.js';
import { mountFiles } from './files-view.js';
import { messageFor } from './messages.js';
import { STATE_HELP, contentSections, detailsOf, textSections } from './place-info.js';
import { canGuide } from './position.js';
import { renderRichText } from './rich-text.js';
import {
  authorship,
  cavityChoices,
  cavityCount,
  checkSystem,
  idsWith,
  idsWithout,
  resolveChoice,
  systemBody,
} from './systems.js';

// The page of a system of cavities, for a person who is signed in: its name and description, all its cavities with what the person may
// see of each, a map of them, and the photos and documents of the system. Whoever may (`can.manage_systems` of /me) changes it,
// puts cavities in and takes them out, and deletes it; the API says if they may do it to this one, which asks that they may edit
// every cavity of it. `L` is Leaflet, which the page loads.

const explain = (e) =>
  e.code === 'not_found'
    ? 'Este sistema ya no está.'
    : e.code === 'forbidden'
      ? 'No puedes cambiar este sistema: tienes que poder editar todas sus cavidades.'
      : messageFor(e);

function drawMap(L, element, system) {
  const { map } = createBaseMap(L, element);
  const points = [];
  for (const p of system.places) {
    placeMarker(L, p, { radius: 9 }).addTo(map).bindTooltip(p.name);
    points.push([p.lat, p.lon]);
    for (const point of p.points || []) {
      pointMarker(L, point).addTo(map);
      points.push([point.lat, point.lon]);
    }
  }
  if (points.length > 1) map.fitBounds(L.latLngBounds(points), { padding: [30, 30], maxZoom: 16 });
  else map.setView(points[0], 14);
}

async function mountSystem(root, host, L, systemId) {
  fill(root, h('p', { class: 'muted', role: 'status', text: 'Cargando…' }));
  let system;
  let manage = false;
  let places = [];
  try {
    system = await host.api('GET', `/systems/${systemId}`);
    manage = Boolean((await host.api('GET', '/me').catch(() => null))?.can?.manage_systems);
    if (manage) places = await host.api('GET', '/places').catch(() => []);
  } catch (e) {
    fill(root, h('p', { class: 'error', role: 'alert', text: explain(e) }));
    return;
  }
  const guide = canGuide();
  let editing = false;
  let busy = false;
  let notice = '';
  let problem = '';
  const filesBox = h('div', { class: 'files-box' });

  async function run(action, done) {
    if (busy) return;
    busy = true;
    problem = '';
    notice = '';
    render();
    try {
      await action();
      notice = done;
    } catch (e) {
      problem = explain(e);
    }
    busy = false;
    render();
  }

  const reload = async () => {
    system = await host.api('GET', `/systems/${systemId}`);
    if (manage) places = await host.api('GET', '/places').catch(() => places);
  };
  const setCavities = (ids, done) =>
    run(async () => {
      await host.api('PUT', `/systems/${systemId}/places`, { place_ids: ids });
      await reload();
    }, done);

  function editForm() {
    const name = h('input', {
      id: 'system-name',
      type: 'text',
      maxlength: '200',
      required: true,
      disabled: busy,
    });
    name.value = system.name;
    const description = h('textarea', { id: 'system-description', rows: 10, disabled: busy });
    description.value = system.description ?? '';
    return h(
      'form',
      {
        class: 'place-form',
        novalidate: true,
        onsubmit: (event) => {
          event.preventDefault();
          const values = { name: name.value, description: description.value };
          const wrong = checkSystem(values);
          if (wrong) {
            problem = wrong;
            render();
            return;
          }
          run(async () => {
            system = {
              ...system,
              ...(await host.api('PUT', `/systems/${systemId}`, systemBody(values))),
            };
            await reload();
            editing = false;
          }, 'Guardado.');
        },
      },
      h('label', { for: 'system-name', text: 'Nombre' }),
      name,
      h('label', { for: 'system-description', text: 'Descripción (opcional)' }),
      description,
      h('p', {
        class: 'muted',
        text: 'Admite enlaces, **negrita**, *cursiva*, listas con «- », títulos con «# » y «---».',
      }),
      h(
        'p',
        { class: 'actions' },
        h('button', {
          type: 'submit',
          class: 'button',
          disabled: busy,
          text: busy ? 'Guardando…' : 'Guardar',
        }),
        ' ',
        h('button', {
          type: 'button',
          class: 'button secondary',
          disabled: busy,
          text: 'Cancelar',
          onclick: () => {
            editing = false;
            problem = '';
            render();
          },
        }),
      ),
    );
  }

  function cavityCard(p) {
    const texts = [...textSections(p), ...contentSections(p)].filter((s) => s.text);
    return h(
      'article',
      { class: 'cavity' },
      h(
        'h3',
        null,
        h('a', { href: host.link('place', p), text: p.name }),
        ' ',
        h('span', { class: 'badge', text: p.subtype || p.type_name }),
        p.state
          ? [' ', h('span', { class: `badge badge-${p.state}`, text: STATE_LABELS[p.state] || '' })]
          : null,
        manage
          ? [
              ' ',
              h('button', {
                type: 'button',
                class: 'secondary small',
                disabled: busy,
                text: 'Quitar',
                'aria-label': `Quitar ${p.name} del sistema`,
                onclick: () =>
                  setCavities(idsWithout(system, p.id), 'Cavidad quitada del sistema.'),
              }),
            ]
          : null,
      ),
      p.state ? h('p', { class: 'muted', text: STATE_HELP[p.state] || '' }) : null,
      h('dl', { class: 'details' }, detailRows(host, detailsOf({ ...p, system: null }), guide)),
      texts.map((s) => h('section', null, h('h4', { text: s.title }), renderRichText(s.text))),
      p.files?.length
        ? h(
            'section',
            null,
            h('h4', { text: 'Fotos y documentos' }),
            h(
              'ul',
              { class: 'gallery' },
              p.files.map((f) =>
                h(
                  'li',
                  null,
                  String(f.content_type || '').startsWith('image/')
                    ? h(
                        'a',
                        { href: host.fileUrl(p.id, f.id) },
                        h('img', {
                          src: host.fileUrl(p.id, f.id),
                          alt: f.title || f.file_name,
                          loading: 'lazy',
                        }),
                      )
                    : h('a', {
                        class: 'doc',
                        href: host.fileUrl(p.id, f.id),
                        text: f.title || f.file_name,
                      }),
                ),
              ),
            ),
          )
        : null,
    );
  }

  function cavityPicker() {
    const choices = cavityChoices(places, system);
    const input = h('input', {
      type: 'text',
      id: 'cavity-search',
      list: 'cavity-options',
      autocomplete: 'off',
      placeholder: 'Escribe el nombre de una cavidad…',
      'aria-label': 'Cavidad',
    });
    const add = () => {
      const choice = resolveChoice(choices, input.value);
      if (!choice) {
        problem = 'Escribe el nombre de una cavidad de la lista.';
        render();
        return;
      }
      if (
        choice.system &&
        !window.confirm(
          `«${choice.name}» está en el sistema «${choice.system}»: pasará a este. ¿Seguir?`,
        )
      )
        return;
      setCavities(idsWith(system, choice.id), 'Cavidad añadida.');
    };
    return h(
      'form',
      {
        class: 'add-cavity',
        onsubmit: (event) => {
          event.preventDefault();
          add();
        },
      },
      input,
      h(
        'datalist',
        { id: 'cavity-options' },
        choices.map((c) => h('option', { value: c.label })),
      ),
      ' ',
      h('button', { type: 'submit', class: 'secondary small', disabled: busy, text: '+ Cavidad' }),
    );
  }

  function render() {
    document.title = `${system.name} — Cuevas y simas`;
    const located = system.places.filter((p) => !(p.withheld || []).includes('coordinates'));
    const mapBox = located.length
      ? h('div', { class: 'map small', role: 'region', 'aria-label': 'Mapa del sistema' })
      : null;
    fill(
      root,
      h(
        'nav',
        { class: 'crumbs', 'aria-label': 'Migas' },
        h('a', { href: host.link('systems'), text: 'Todos los sistemas' }),
      ),
      h('h1', { text: system.name }),
      h('p', { class: 'lead', text: cavityCount(system) }),
      notice ? h('p', { class: 'flash', role: 'status', text: notice }) : null,
      problem ? h('p', { class: 'error', role: 'alert', text: problem }) : null,
      editing ? editForm() : system.description ? renderRichText(system.description) : null,
      manage && !editing
        ? h(
            'p',
            { class: 'actions' },
            h('button', {
              type: 'button',
              class: 'button secondary small',
              disabled: busy,
              text: 'Editar sistema',
              onclick: () => {
                editing = true;
                notice = '';
                problem = '';
                render();
              },
            }),
            ' ',
            h('button', {
              type: 'button',
              class: 'button secondary small',
              disabled: busy,
              text: 'Borrar sistema',
              onclick: () => {
                if (
                  !window.confirm(
                    `¿Borrar el sistema «${system.name}»? Sus cavidades no se borran: solo dejan de estar en él.`,
                  )
                )
                  return;
                run(async () => {
                  await host.api('DELETE', `/systems/${systemId}`);
                  host.go(host.link('systems'));
                }, '');
              },
            }),
          )
        : null,
      mapBox,
      h(
        'section',
        null,
        h('h2', { text: 'Cavidades' }),
        h('p', {
          class: 'muted',
          text: 'Las bocas y cavidades que forman el sistema, con todo lo que se sabe de cada una. Una cavidad está como mucho en un sistema.',
        }),
        system.places.length
          ? system.places.map(cavityCard)
          : h('p', { class: 'muted', text: 'Todavía no tiene cavidades.' }),
        manage ? cavityPicker() : null,
      ),
      filesBox,
      h('p', { class: 'muted', text: authorship(system) }),
    );
    if (mapBox) drawMap(L, mapBox, { places: located });
    mountFiles(filesBox, host, system, {
      kind: 'systems',
      canAttach: manage,
      heading: 'Fotos y documentos del sistema',
    });
  }

  render();
}

export { mountSystem };
