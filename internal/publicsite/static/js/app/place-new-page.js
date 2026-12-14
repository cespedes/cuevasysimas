import { mountPlaceEditor } from './place-editor.js';
import { createSiteHost } from './site-host.js';

// The page that adds a place in the site: the editor with no place, which starts empty or, with `?osm=node/42`, with what the
// mirror of OpenStreetMap says of that element.
const root = document.getElementById('app');
if (root) {
  const osm = new URLSearchParams(window.location.search).get('osm');
  mountPlaceEditor(root, createSiteHost(), 0, root.dataset.placeUrl || '/', {
    osm: /^(node|way|relation)\/\d+$/.test(osm || '') ? osm : null,
  });
}
