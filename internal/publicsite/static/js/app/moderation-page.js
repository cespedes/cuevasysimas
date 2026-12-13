import { mountModeration } from './moderation-view.js';
import { createSiteHost } from './site-host.js';

// The moderation page of the site: gives the application the host of the site and the query of the address.
const root = document.getElementById('app');
if (root) mountModeration(root, createSiteHost(), window.location.search);
