import { mountCatalogue } from './catalogue-view.js';
import { createSiteHost } from './site-host.js';

// The page of the site that looks after the types, the classes of cavity and the geologies.
const root = document.getElementById('app');
if (root) mountCatalogue(root, createSiteHost());
