// What the maps draw of a place: the marker of the place, the marker of each of its other points and what
// the popup of a place says.
//
// This file is shared like map-base.js: the catalogue keeps it and the clients that draw the same maps keep a
// copy, so it asks nothing of the page that uses it. It does not load Leaflet (the page gives `L`), nor call
// the network, nor keep anything in the browser; the only thing it does with the page is to make the nodes
// of a popup, which it gives detached, for the page to place. Where a place has its page, what kind of thing
// it is in the words of the page, and which map the marker goes on are the page's own.

import { STATE_LABELS, stateColor } from './map-base.js';

// What the other points of a place are, in the words that people read.
export const POINT_KIND_LABELS = {
  parking: 'Aparcamiento',
  approach: 'Inicio de la aproximación',
  waypoint: 'Punto de paso',
  access: 'Acceso',
  other: 'Otro',
};

// The colour of the markers of the other points of a place.
export const POINT_COLOR = '#6b6f68';

// The marker of a place, `{ lat, lon, state }`: a dot of the colour of its state. `radius` is the size of the
// dot. A click on it is for the place and not for the map under it, which a page may use to offer something
// on a click.
export function placeMarker(L, { lat, lon, state }, { radius = 8 } = {}) {
  return L.circleMarker([lat, lon], {
    bubblingMouseEvents: false,
    radius,
    weight: 2,
    color: '#ffffff',
    fillColor: stateColor(state),
    fillOpacity: 0.95,
  });
}

// The label of what a point is: "Aparcamiento: Junto a la ermita". `of`, the name of the place, goes at the
// end for a map that has the points of several places.
export function pointLabel(point, of = null) {
  const label = [POINT_KIND_LABELS[point.kind] ?? point.kind, point.name]
    .filter(Boolean)
    .join(': ');
  return of ? `${label} (${of})` : label;
}

// The marker of one of the other points of a place (parking, approach…): a smaller grey dot, with its label as
// a tooltip.
export function pointMarker(L, point, { of = null } = {}) {
  return L.circleMarker([point.lat, point.lon], {
    bubblingMouseEvents: false,
    radius: 6,
    weight: 2,
    color: '#ffffff',
    fillColor: POINT_COLOR,
    fillOpacity: 0.95,
  }).bindTooltip(pointLabel(point, of));
}

// What the popup of a place says, as nodes (so that what a person wrote in a name is only ever text): its name
// as a link to `href`, what it is and its state, and where it is. `typeLabel` is what it is; the rest is what
// the place says.
export function placePopup({ name, href, typeLabel, state, where }) {
  const part = (tag, className, text) => {
    const node = document.createElement(tag);
    node.className = className;
    node.textContent = text;
    return node;
  };
  const box = document.createElement('div');
  box.className = 'popup';
  const link = part('a', 'popup-name', name);
  link.href = href;
  box.append(
    link,
    part('div', 'popup-type', [typeLabel, STATE_LABELS[state]].filter(Boolean).join(' · ')),
  );
  if (where) box.append(part('div', 'popup-where', where));
  return box;
}
