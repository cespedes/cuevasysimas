import { mountPlaceEditor } from './place-editor.js';
import { createSiteHost } from './site-host.js';

// The page that adds a place in the site: the editor with no place, which starts empty.
const root = document.getElementById('app');
if (root) mountPlaceEditor(root, createSiteHost(), 0, root.dataset.placeUrl || '/');
