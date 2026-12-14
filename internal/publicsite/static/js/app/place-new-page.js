import { mountPlaceEditor } from './place-editor.js';
import { createSiteHost } from './site-host.js';

// The page that adds a place in the site: the editor with no place, which starts empty or, with `?osm=node/42`, with what the
// mirror of OpenStreetMap says of that element, or, with `?lat=…&lon=…`, with those coordinates (a point that was clicked on a map).
const root = document.getElementById('app');
if (root) {
  const query = new URLSearchParams(window.location.search);
  const osm = query.get('osm');
  const lat = Number(query.get('lat'));
  const lon = Number(query.get('lon'));
  const at =
    query.get('lat') && query.get('lon') && Math.abs(lat) <= 90 && Math.abs(lon) <= 180
      ? { lat, lon }
      : null;
  mountPlaceEditor(root, createSiteHost(), 0, root.dataset.placeUrl || '/', {
    osm: /^(node|way|relation)\/\d+$/.test(osm || '') ? osm : null,
    at,
  });
}
