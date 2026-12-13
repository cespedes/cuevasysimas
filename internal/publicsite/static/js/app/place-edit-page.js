import { mountPlaceEditor } from './place-editor.js';
import { createSiteHost } from './site-host.js';

// The page that edits a place in the site: gives the application the host of the site and the place that the page is about.
const root = document.getElementById('app');
if (root)
  mountPlaceEditor(root, createSiteHost(), Number(root.dataset.placeId), root.dataset.placeUrl);
