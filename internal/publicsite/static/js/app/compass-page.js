import { mountCompass } from './compass-view.js';
import { createSiteHost } from './site-host.js';

// The compass page of the site: gives the application the host of the site and the query of the address.
const root = document.getElementById('app');
if (root) mountCompass(root, createSiteHost(), window.location.search);
