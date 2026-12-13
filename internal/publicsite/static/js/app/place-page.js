import { mountPlace } from './place-view.js';
import { createSiteHost } from './site-host.js';

// The page of the site that shows a place: gives the application the host of the site, Leaflet, which the page loads, and the
// place that the page is about.
const root = document.getElementById('app');
if (root) mountPlace(root, createSiteHost(), window.L, Number(root.dataset.placeId));
