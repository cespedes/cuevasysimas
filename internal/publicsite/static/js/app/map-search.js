import { formatDecimal } from '../shared/coordinates.js';
import { h } from './dom.js';
import { messageFor } from './messages.js';
import { CATEGORY_LABELS } from './osm.js';

// The magnifier on the map of the places: a box to look for a cave in the OpenStreetMap mirror that is not a place yet (to make one of
// it) and for a town, a valley or a peak by asking the geocoder, and move the map there. The geocoder is slow and has a limit, so it is
// asked when the text is sent, not as it is typed. The found place is marked with a ring that stays until the next search. Choosing an
// element of the mirror also fires `osmfocus` on the map, which the layer of its category (osm-layer.js) answers by showing it and
// opening its popup. Whatever comes from the API goes in as text, never as markup.

const ICON =
  '<svg viewBox="0 0 24 24" width="16" height="16" aria-hidden="true"><circle cx="10" cy="10" r="6" fill="none" stroke="currentColor" stroke-width="2"/><path d="M15 15l6 6" stroke="currentColor" stroke-width="2"/></svg>';

function addSearchControl(L, map, host) {
  let ring = null;

  // Where a search takes the map: a ring at the place, and the view on it (on its box if it has one).
  function show(place, zoom = 14) {
    ring?.remove();
    ring = L.circleMarker([place.lat, place.lon], {
      radius: 14,
      weight: 3,
      color: '#c0392b',
      fill: false,
      interactive: false,
    }).addTo(map);
    const b = place.bounds;
    if (b) {
      map.fitBounds(
        [
          [b.south, b.west],
          [b.north, b.east],
        ],
        { maxZoom: 16 },
      );
    } else {
      map.setView([place.lat, place.lon], zoom);
    }
  }

  const Search = L.Control.extend({
    options: { position: 'topleft' },
    onAdd() {
      const input = h('input', {
        type: 'search',
        maxlength: '200',
        placeholder: 'Cueva, pueblo, valle, pico…',
        'aria-label': 'Buscar un sitio',
      });
      const go = h('button', { type: 'submit', class: 'secondary', text: 'Buscar' });
      const results = h('ul', { class: 'map-search-results' });
      const panel = h(
        'div',
        { class: 'map-search-panel', hidden: true },
        h('form', { class: 'map-search-form' }, input, go),
        results,
      );
      const button = h('a', {
        class: 'map-search-button',
        href: '#',
        role: 'button',
        title: 'Buscar un sitio',
        'aria-label': 'Buscar un sitio',
      });
      button.innerHTML = ICON; // A fixed icon of ours, no text from anywhere.
      const container = h(
        'div',
        { class: 'map-search leaflet-control' },
        h('div', { class: 'leaflet-bar' }, button),
        panel,
      );
      L.DomEvent.disableClickPropagation(container);
      L.DomEvent.disableScrollPropagation(container);

      const say = (text) => results.replaceChildren(h('li', { class: 'muted', text }));
      // Escape closes the box, and only that.
      const onKey = (ev) => {
        if (ev.key !== 'Escape') return;
        ev.stopPropagation();
        setOpen(false);
      };
      function setOpen(open) {
        panel.hidden = !open;
        if (open) {
          document.addEventListener('keydown', onKey, true);
          input.focus();
        } else {
          document.removeEventListener('keydown', onKey, true);
        }
      }
      L.DomEvent.on(button, 'click', (ev) => {
        L.DomEvent.stop(ev);
        setOpen(panel.hidden);
      });
      map.on('click', () => setOpen(false));

      const item = (label, detail, choose) =>
        h(
          'li',
          null,
          h(
            'button',
            {
              type: 'button',
              onclick: () => {
                choose();
                setOpen(false);
              },
            },
            label,
            detail ? h('span', { class: 'muted', text: ` ${detail}` }) : null,
          ),
        );
      const heading = (label) => h('li', { class: 'map-search-heading muted', text: label });

      panel.querySelector('form').addEventListener('submit', async (ev) => {
        ev.preventDefault();
        const text = input.value.trim();
        if (!text) return;
        go.disabled = true;
        say('Buscando…');
        // The elements of the mirror with that name and the places the geocoder knows: either may fail or find nothing without the other
        // being lost. (The geocoder is for the members of the clients: for anybody else it is just not there.)
        const [elements, sites] = await Promise.allSettled([
          host.api('GET', `/osm/search?q=${encodeURIComponent(text)}`),
          host.api('GET', `/areas/geocode?q=${encodeURIComponent(text)}`),
        ]);
        const fromOsm = elements.status === 'fulfilled' ? elements.value.elements : [];
        const places = sites.status === 'fulfilled' ? sites.value : [];
        const lines = [];
        if (fromOsm.length) {
          lines.push(heading('En OpenStreetMap, sin añadir todavía al catálogo'));
          for (const element of fromOsm) {
            lines.push(
              item(
                element.name || 'Sin nombre',
                `${CATEGORY_LABELS[element.category] ?? element.category} · ${element.where || formatDecimal(element.lat, element.lon)}`,
                () => {
                  show(element, 17);
                  map.fire('osmfocus', {
                    elementType: element.type,
                    elementId: element.id,
                    category: element.category,
                  });
                },
              ),
            );
          }
        }
        if (places.length) {
          if (fromOsm.length) lines.push(heading('Otros sitios'));
          for (const place of places) lines.push(item(place.name, '', () => show(place)));
        }
        if (lines.length) results.replaceChildren(...lines);
        else {
          // The geocoder refusing a person who may not use it is not worth telling.
          const failed = [elements, sites].find(
            (r) => r.status === 'rejected' && r.reason?.code !== 'forbidden',
          );
          say(failed ? messageFor(failed.reason) : 'No se ha encontrado nada.');
        }
        go.disabled = false;
      });
      return container;
    },
  });
  new Search().addTo(map);
}

export { addSearchControl };
