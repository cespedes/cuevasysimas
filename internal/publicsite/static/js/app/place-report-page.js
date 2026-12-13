import { mountReport } from './report-view.js';
import { createSiteHost } from './site-host.js';

// The page of the site: gives the application the host of the site and the place that the page is about.
const root = document.getElementById('app');
if (root) mountReport(root, createSiteHost(), Number(root.dataset.placeId), root.dataset.placeUrl);
