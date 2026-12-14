import { createSiteHost } from './site-host.js';
import { mountSystem } from './system-view.js';

// The page of a system of the site: the number of the system is the last part of the address (/app/sistemas/12).
const root = document.getElementById('app');
if (root)
  mountSystem(root, createSiteHost(), window.L, Number(window.location.pathname.split('/').pop()));
