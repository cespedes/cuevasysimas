// «Usar mi ubicación»: asks the browser where the person is, for a field of coordinates.

const LOCATE_ERRORS = {
  1: 'No se ha dado permiso para usar la ubicación.',
  2: 'No se ha podido saber dónde estás.',
  3: 'Se ha tardado demasiado en saber dónde estás.',
};

// Whether the browser can say where the person is: it has the geolocation API and the page is a secure context (https, or
// localhost), which is the only place a browser answers it.
function canLocate() {
  return Boolean(navigator.geolocation) && window.isSecureContext;
}

// Asks the position, as precise as the device can (the altitude is not taken: the browser gives it over the ellipsoid and the forms
// ask for it over the sea). Calls `found({ lat, lon, accuracy })` or `failed(message)`.
function locate(found, failed) {
  navigator.geolocation.getCurrentPosition(
    ({ coords }) =>
      found({ lat: coords.latitude, lon: coords.longitude, accuracy: coords.accuracy }),
    (error) => failed(LOCATE_ERRORS[error.code] ?? LOCATE_ERRORS[2]),
    { enableHighAccuracy: true, timeout: 20000, maximumAge: 0 },
  );
}

// The decimal degrees to write in a field: about a metre of precision.
const degrees = (value) => String(Number(value.toFixed(6)));

export { canLocate, degrees, locate };
