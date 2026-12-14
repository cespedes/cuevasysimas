// The host of the pages of the site: what the application (static/js/app) needs from the place where it runs. It talks to the
// API of the site with the cookie of the session, and says where its pages are. The intranet gives the same things in
// its own way (docs/integration.md).

class ApiError extends Error {
  constructor(status, code, message) {
    super(message);
    this.status = status;
    this.code = code;
  }
}

// One call to the API: `body` is sent as JSON (or as it is, if it is a FormData: the upload of a file), and the answer is
// JSON, or null if there is none. A failure is an ApiError that carries the code of the API.
async function api(method, path, body) {
  const init = { method, credentials: 'same-origin', headers: { Accept: 'application/json' } };
  if (body instanceof FormData) {
    init.body = body;
  } else if (body !== undefined) {
    init.body = JSON.stringify(body);
    init.headers['Content-Type'] = 'application/json';
  }
  let response;
  try {
    response = await fetch(`/api/v1${path}`, init);
  } catch {
    throw new ApiError(0, 'network', 'No se ha podido conectar. Comprueba la conexión.');
  }
  const answer = response.status === 204 ? null : await response.json().catch(() => null);
  if (!response.ok) {
    const error = answer?.error || {};
    throw new ApiError(
      response.status,
      error.code || 'error',
      error.message || 'Ha habido un problema.',
    );
  }
  return answer;
}

// The address that gives the bytes of a file of a place (or of a system, `kind` 'systems') (an image is shown with it, a document is opened with it).
const fileUrl = (ownerId, fileId, kind = 'places') =>
  `/api/v1/${kind}/${ownerId}/files/${fileId}/file`;

// The address of a page of the site: `kind` is `place` (the page that anybody reads), `list`, `new` (a new place, from an element of OpenStreetMap or not), `catalogue` (the reference data) and `zones`, `systems`, `system` (`place` is then { id }), `moderation`, `compass` (the point to go to), or one of the pages of the
// application about a place: `edit`, `history`, `report` and `permissions`. `flash` is the word of the notice that the page of a
// place shows (it knows them).
function link(kind, place, flash) {
  const app = (suffix) => `/app/lugares/${place.id}${suffix}`;
  switch (kind) {
    case 'place':
      return `/lugares/${place.id}${flash ? `?aviso=${encodeURIComponent(flash)}` : ''}`;
    case 'edit':
      return app('/editar');
    case 'history':
      return app('/historial');
    case 'report':
      return app('/avisar');
    case 'permissions':
      return app('/permisos');
    case 'list':
      return '/app/lugares';
    case 'new': {
      // `place` is here { osm: 'node/42' } when the new place starts from an element of OpenStreetMap, or { lat, lon } when it starts
      // at a point of a map.
      if (place?.osm) return `/app/lugares/nuevo?osm=${encodeURIComponent(place.osm)}`;
      if (place?.lat != null && place?.lon != null) {
        return `/app/lugares/nuevo?lat=${place.lat.toFixed(6)}&lon=${place.lon.toFixed(6)}`;
      }
      return '/app/lugares/nuevo';
    }
    case 'catalogue':
      return '/app/catalogos';
    case 'zones':
      return '/app/zonas';
    case 'systems':
      return '/app/sistemas';
    case 'system':
      return `/app/sistemas/${place.id}`;
    case 'compass': {
      // `place` is here the point to go to: { lat, lon, name, id } (the place it belongs to, which the page goes back to).
      const query = new URLSearchParams({ lat: place.lat, lon: place.lon });
      if (place.name) query.set('nombre', place.name);
      if (place.id) query.set('lugar', place.id);
      return `/app/brujula?${query}`;
    }
    case 'moderation': {
      // `place` is here what the page is about: { person: id } or { tab: 'cerrados' | 'cambios' }, nothing for the open reports.
      const query = place?.person
        ? `?persona=${place.person}`
        : place?.tab
          ? `?ver=${place.tab}`
          : '';
      return `/app/moderacion${query}`;
    }
    default:
      return '/';
  }
}

function createSiteHost() {
  return { api, link, fileUrl, go: (url) => window.location.assign(url) };
}

export { ApiError, createSiteHost };
