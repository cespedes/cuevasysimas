import { createSiteHost } from './site-host.js';
import { mountSystems } from './systems-view.js';

// The list of systems of the site: gives the application the host of the site.
const root = document.getElementById('app');
if (root) mountSystems(root, createSiteHost());
