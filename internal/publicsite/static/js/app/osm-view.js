import { fill, h } from './dom.js';
import { messageFor } from './messages.js';
import { candidateLine, categoriesOf, changeLines, compare, copyBody, elementUrl } from './osm.js';

// The OpenStreetMap part of the page of a place, for whoever may look at the mirror (`can.manage_osm` of /me): which element of
// OpenStreetMap the place is (to link it, or let go of it), what OpenStreetMap says of it next to what the place says, a button to
// copy each value that differs into the place, and, when the element changed after the place was linked, what changed. The elements
// come from the local mirror of the API, never from OpenStreetMap. `place` is the one of the page and is updated.

const TYPE_NAMES = { node: 'nodo', way: 'vía', relation: 'relación' };
const RADII = [
  ['500', '500 m'],
  ['1000', '1 km'],
  ['2000', '2 km'],
];

// With `into(field, element)` (the editor) a value is not saved: it goes into the form, which the person saves.
function mountOsm(box, host, place, { into = null } = {}) {
  let linking = false;
  let busy = false;
  let problem = '';
  let notice = '';
  let element = null; // What the mirror says of the element the place is, for the key `shown`.
  let shown = null;
  let candidates = null; // The answer of the last search ({ list } or { error }), null while it goes on.
  let radius = '500';
  let asked = 0; // The newest search: an older answer is dropped.
  const may = (part) => (place.editable || []).includes(part);
  const linked = () => Boolean(place.osm_type && place.osm_id);
  const key = () => (linked() ? `${place.osm_type}/${place.osm_id}` : null);
  // The links are changed by who may change the place itself.
  const manage = () => may('place');

  async function act(label, run) {
    busy = true;
    problem = '';
    notice = '';
    render();
    try {
      await run();
      notice = label;
    } catch (e) {
      problem = messageFor(e);
    }
    busy = false;
    render();
  }

  // The answers of the links are the place, with its new revision and its OpenStreetMap data.
  function take(saved) {
    for (const k of ['osm_type', 'osm_id', 'osm_changes', 'osm_changed', 'revision']) {
      if (k in saved) place[k] = saved[k];
      else delete place[k];
    }
    place.revision = saved.revision ?? place.revision;
  }

  async function loadElement() {
    const k = key();
    if (k === shown) return;
    shown = k;
    element = null;
    if (!k) return;
    try {
      const got = await host.api('GET', `/osm/elements/${k}`);
      if (shown === k) element = got;
    } catch (e) {
      if (shown === k) element = { error: messageFor(e) };
    }
    render();
  }

  async function search() {
    const mine = ++asked;
    candidates = null;
    render();
    const query = new URLSearchParams({
      lat: place.lat,
      lon: place.lon,
      radius,
      name: place.name,
      category: categoriesOf(place),
    });
    try {
      const { elements } = await host.api('GET', `/osm/nearby?${query}`);
      if (mine === asked) candidates = { list: elements };
    } catch (e) {
      if (mine === asked) candidates = { error: messageFor(e) };
    }
    if (mine === asked) render();
  }

  const link = (c) =>
    act('Vinculado con OpenStreetMap.', async () => {
      take(
        await host.api('PUT', `/places/${place.id}/links/osm`, {
          osm_type: c.type,
          osm_id: c.id,
        }),
      );
      linking = false;
    });
  const unlink = () =>
    act('Desvinculado de OpenStreetMap.', async () => {
      take(await host.api('DELETE', `/places/${place.id}/links/osm`));
    });
  const review = () =>
    act('Marcado como revisado.', async () => {
      take(await host.api('POST', `/places/${place.id}/links/osm/review`));
    });
  const copy = (field) => {
    if (into) {
      into(field, element);
      notice = 'Copiado al formulario: se guarda cuando pulses «Guardar».';
      render();
      return;
    }
    return copyToPlace(field);
  };
  const copyToPlace = (field) =>
    act('Copiado al lugar.', async () => {
      const body = copyBody(place, element, field);
      if (!body) throw new Error('No hay nada que copiar.');
      const saved = await host.api('PATCH', `/places/${place.id}`, body);
      for (const k of [
        'name',
        'alt_names',
        'lat',
        'lon',
        'altitude_m',
        'description',
        'revision',
      ]) {
        if (k in saved) place[k] = saved[k];
      }
    });

  function candidateList() {
    if (!linking) return null;
    let body;
    if (candidates === null) body = h('p', { class: 'muted', role: 'status', text: 'Buscando…' });
    else if (candidates.error)
      body = h('p', { class: 'error', role: 'alert', text: candidates.error });
    else if (candidates.list.length === 0)
      body = h('p', {
        class: 'muted',
        text: 'No hay elementos de OpenStreetMap libres a esa distancia. Prueba con un radio mayor.',
      });
    else
      body = h(
        'ul',
        { class: 'osm-candidates' },
        candidates.list.map((c) => {
          const line = candidateLine(c);
          return h(
            'li',
            null,
            h(
              'div',
              null,
              line.name ? h('strong', { text: line.name }) : h('em', { text: 'Sin nombre' }),
              h('br'),
              h('span', { class: 'muted', text: line.details }),
            ),
            h('button', {
              type: 'button',
              class: 'secondary',
              disabled: busy,
              text: 'Vincular',
              onclick: () => link(c),
            }),
          );
        }),
      );
    const radiusId = 'osm-radius';
    return h(
      'div',
      { class: 'osm-link' },
      h('p', {
        class: 'muted',
        text: `Elementos de OpenStreetMap cerca de «${place.name}» que todavía no son un lugar del catálogo. Elige el que es.`,
      }),
      h(
        'p',
        null,
        h('label', { for: radiusId, text: 'Buscar a menos de ' }),
        h(
          'select',
          {
            id: radiusId,
            onchange: (ev) => {
              radius = ev.target.value;
              search();
            },
          },
          RADII.map(([value, text]) => h('option', { value, text, selected: value === radius })),
        ),
      ),
      body,
      h('button', {
        type: 'button',
        class: 'secondary',
        text: 'Cancelar',
        onclick: () => {
          linking = false;
          asked++;
          render();
        },
      }),
    );
  }

  function data() {
    if (!linked()) return null;
    if (element === null) return h('p', { class: 'muted', role: 'status', text: 'Cargando…' });
    if (element.error) return h('p', { class: 'error', role: 'alert', text: element.error });
    const gone = element.deleted_at
      ? h('p', {
          class: 'muted warning',
          text: `Este elemento ya no está en OpenStreetMap desde el ${element.deleted_at.slice(0, 10)}: lo han borrado o ya no tiene las etiquetas que buscamos. Conviene vincular el lugar con otro elemento o desvincularlo.`,
        })
      : null;
    return [
      gone,
      h(
        'dl',
        { class: 'details osm-data' },
        compare(place, element).flatMap((r) => [
          h('dt', { text: r.label }),
          h(
            'dd',
            null,
            r.href
              ? h('a', { href: r.href, target: '_blank', rel: 'noopener noreferrer', text: r.text })
              : r.text,
            r.differs
              ? [' ', h('span', { class: 'badge', text: 'no coincide con el lugar' })]
              : null,
            r.copy
              ? [
                  ' ',
                  h('button', {
                    type: 'button',
                    class: 'secondary small',
                    disabled: busy,
                    text: r.copyText,
                    onclick: () => copy(r.copy),
                  }),
                ]
              : null,
          ),
        ]),
      ),
    ];
  }

  function changes() {
    const lines = changeLines(place);
    if (!lines.length) return null;
    return h(
      'div',
      { class: 'osm-changes', role: 'status' },
      h(
        'p',
        null,
        h('strong', { text: 'OpenStreetMap ha cambiado este elemento' }),
        ' desde que se vinculó o se revisó por última vez:',
      ),
      h(
        'ul',
        null,
        lines.map((t) => h('li', { text: t })),
      ),
      h('p', {
        class: 'muted',
        text: 'Copia al lugar lo que quieras; no se cambia nada solo.',
      }),
      manage()
        ? h('button', {
            type: 'button',
            class: 'secondary',
            disabled: busy,
            text: 'Marcar como revisado',
            onclick: review,
          })
        : null,
    );
  }

  function render() {
    const status = linked()
      ? [
          `Este lugar está vinculado con un elemento de OpenStreetMap (${TYPE_NAMES[place.osm_type] ?? place.osm_type} ${place.osm_id}). `,
          h('a', {
            href: elementUrl(place.osm_type, place.osm_id),
            target: '_blank',
            rel: 'noopener noreferrer',
            text: 'Ver en OpenStreetMap',
          }),
        ]
      : 'Este lugar no está vinculado con ningún elemento de OpenStreetMap.';
    fill(
      box,
      h('h2', { text: 'OpenStreetMap' }),
      h('p', null, status),
      changes(),
      data(),
      manage() && !linking
        ? h(
            'p',
            { class: 'actions' },
            h('button', {
              type: 'button',
              class: 'secondary',
              disabled: busy || place.lat == null,
              text: linked() ? 'Cambiar el vínculo' : 'Vincular con OpenStreetMap',
              onclick: () => {
                linking = true;
                search();
              },
            }),
            linked()
              ? h('button', {
                  type: 'button',
                  class: 'secondary',
                  disabled: busy,
                  text: 'Desvincular',
                  onclick: unlink,
                })
              : null,
          )
        : null,
      candidateList(),
      problem ? h('p', { class: 'error', role: 'alert', text: problem }) : null,
      notice ? h('p', { class: 'muted', role: 'status', text: notice }) : null,
    );
    loadElement();
  }

  render();
}

export { mountOsm };
