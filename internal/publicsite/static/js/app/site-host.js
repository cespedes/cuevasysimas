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

// One call to the API: `body` is sent as JSON, and the answer is JSON, or null if there is none. A failure is an ApiError that
// carries the code of the API.
async function api(method, path, body) {
  const init = { method, credentials: 'same-origin', headers: { Accept: 'application/json' } };
  if (body !== undefined) {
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

// The address of a page of the site. `flash` is the word of the notice that the page shows (it knows them).
function link(kind, place, flash) {
  if (kind === 'place') {
    return `/lugares/${place.id}${flash ? `?aviso=${encodeURIComponent(flash)}` : ''}`;
  }
  return '/';
}

function createSiteHost() {
  return { api, link, go: (url) => window.location.assign(url) };
}

export { ApiError, createSiteHost };
