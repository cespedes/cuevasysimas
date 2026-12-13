// Where the person is, for the pages that use it (the distance in the list, the dot on the map). It is the browser that asks the
// person, and it is asked only by a page of the application, never by the public ones.

let asked = null;

// Where the person is, as { lat, lon, accuracy } (accuracy in metres), or null if the browser cannot say or the person does not
// let it (no geolocation API, no secure context, no permission, no signal). It asks once per page, however many maps and lists
// want to know.
function userPosition() {
  asked ??= new Promise((resolve) => {
    if (!navigator.geolocation || !window.isSecureContext) {
      resolve(null);
      return;
    }
    navigator.geolocation.getCurrentPosition(
      ({ coords }) =>
        resolve({ lat: coords.latitude, lon: coords.longitude, accuracy: coords.accuracy }),
      () => resolve(null),
      { enableHighAccuracy: false, timeout: 15000, maximumAge: 5 * 60 * 1000 },
    );
  });
  return asked;
}

// Puts the person on the map: a blue dot with a white edge, unlike the round markers of the places, and the circle of what the
// position may be off by when that is small enough to mean something. Neither takes clicks, so a click on them is a click on
// the map.
function showPosition(L, map, position) {
  const here = [position.lat, position.lon];
  if (position.accuracy < 2000) {
    L.circle(here, {
      radius: position.accuracy,
      interactive: false,
      weight: 1,
      color: '#1a73e8',
      fillColor: '#1a73e8',
      fillOpacity: 0.12,
    }).addTo(map);
  }
  L.marker(here, {
    interactive: false,
    keyboard: false,
    zIndexOffset: 1000,
    icon: L.divIcon({ className: 'user-position', iconSize: [18, 18], iconAnchor: [9, 9] }),
  }).addTo(map);
}

// Whether the browser is on a phone that can say where the person is: it has the geolocation API, the page is a secure context (the
// only place a browser answers it) and its main way of pointing is a finger. A laptop has the API too, but nobody walks to a cave
// with it: the compass is offered only where it is of use.
function canGuide() {
  return (
    Boolean(navigator.geolocation) &&
    window.isSecureContext &&
    window.matchMedia('(pointer: coarse)').matches
  );
}

export { canGuide, showPosition, userPosition };
