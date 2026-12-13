import { mountPlaces } from './places-view.js';
import { createSiteHost } from './site-host.js';

// The page of the site that lists the places: gives the application the host of the site and Leaflet, which the page loads.
const root = document.getElementById('app');
if (root) mountPlaces(root, createSiteHost(), window.L);
