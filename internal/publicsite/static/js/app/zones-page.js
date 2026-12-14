import { createSiteHost } from './site-host.js';
import { mountZones } from './zones-view.js';

// The page of the site that looks after the zones.
const root = document.getElementById('app');
if (root) mountZones(root, createSiteHost());
