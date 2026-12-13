import {
  angleDiff,
  bearingDeg,
  cardinal,
  deviceHeading,
  distanceM,
  formatDistance,
  formatDuration,
} from '../shared/bearing.js';

// What the page that says how far a point is and which way works out, with no page in it: the point asked for, what the
// GPS and the compass say and how much to trust each, and the words and the angles that the dial shows. Every time is in
// milliseconds and is given, so that it can be tested. The page that draws it is compass-view.js.

// How long a reading of the compass, or a direction of movement, is still the one to trust.
const COMPASS_FRESH_MS = 2500;
const GPS_HEADING_FRESH_MS = 8000;
// Below this speed (m/s) the direction the GPS gives is noise, not where the person goes.
const MIN_MOVING_SPEED = 0.7;
// A person this close, or closer than the GPS can tell, is there.
const ARRIVED_M = 15;
// Each reading of the compass shakes: it moves the heading this part of the way.
const SMOOTHING = 0.25;
// How far from the centre of the dial the letter N is drawn.
const LETTER_RADIUS = 52;
// The speed of approach is taken from the first position of the page to the current one, and is not told before this much time
// and progress: sooner, the error of the GPS is as big as what has been walked.
const PACE_MIN_SECONDS = 20;
const PACE_MIN_PROGRESS_M = 10;

const GEOLOCATION_ERRORS = {
  1: 'No se ha dado permiso para usar la ubicación. Actívalo en los ajustes del navegador y vuelve a abrir esta página.',
  2: 'No se ha podido saber dónde estás.',
  3: 'Se tarda demasiado en saber dónde estás. Sal a un sitio abierto.',
};

const SOURCE_TEXT = {
  compass: 'Dirección: la brújula del móvil. El círculo gira con él: arriba es hacia donde apunta.',
  movement:
    'Dirección: la de tu movimiento, como si el móvil apuntara hacia donde caminas. Si te paras, se queda la última.',
  none: 'Sin dirección todavía: camina unos pasos y la tomaré de tu movimiento. Mientras, el norte está arriba.',
};

// The point to go to, from the query of the address (?lat=…&lon=…&nombre=…&lugar=<id>): `valid` says whether there is one.
function readTarget(search) {
  const params = new URLSearchParams(search);
  const lat = Number(params.get('lat'));
  const lon = Number(params.get('lon'));
  const valid =
    params.get('lat') !== null &&
    params.get('lon') !== null &&
    Number.isFinite(lat) &&
    Number.isFinite(lon) &&
    Math.abs(lat) <= 90 &&
    Math.abs(lon) <= 180;
  return {
    valid,
    lat,
    lon,
    name: (params.get('nombre') ?? '').trim(),
    placeId: Number(params.get('lugar')) || null,
  };
}

function newState() {
  return {
    position: null, // { lat, lon, accuracy }
    compass: null, // The smoothed heading of the compass, and when it last came.
    compassAt: 0,
    gps: null, // The last direction of movement that the GPS gave, and when.
    gpsAt: 0,
    start: null, // { distance, at }: how far the point was at the first position, and when it came.
  };
}

// A position of the GPS (`coords` of the browser's answer) at time `now`.
function takePosition(state, target, coords, now) {
  state.position = { lat: coords.latitude, lon: coords.longitude, accuracy: coords.accuracy };
  if (!state.start) {
    state.start = {
      distance: distanceM(coords.latitude, coords.longitude, target.lat, target.lon),
      at: now,
    };
  }
  if (Number.isFinite(coords.heading) && (coords.speed ?? 0) > MIN_MOVING_SPEED) {
    state.gps = coords.heading;
    state.gpsAt = now;
  }
}

// What the compass says, from the two events that carry it: `deviceorientationabsolute` (Chrome on Android: angles with the
// north as reference) and `deviceorientation` with `webkitCompassHeading` (Safari on iPhone). A plain `deviceorientation` has
// angles from an arbitrary start and is no use. Gives whether the event said anything.
function takeOrientation(state, event, now) {
  let degrees = null;
  if (typeof event.webkitCompassHeading === 'number') {
    degrees = event.webkitCompassHeading;
  } else if (
    (event.absolute === true || event.type === 'deviceorientationabsolute') &&
    event.alpha !== null &&
    event.alpha !== undefined
  ) {
    degrees = deviceHeading(event.alpha, event.beta, event.gamma);
  }
  if (degrees === null || Number.isNaN(degrees)) return false;
  // Each reading moves the heading a part of the way, round the short side of the circle.
  state.compass =
    state.compass === null
      ? degrees
      : (state.compass + SMOOTHING * angleDiff(degrees, state.compass) + 360) % 360;
  state.compassAt = now;
  return true;
}

// The way the phone points, and where that comes from: the compass, else the movement, else nobody knows.
function heading(state, now) {
  if (state.compass !== null && now - state.compassAt < COMPASS_FRESH_MS) {
    return { degrees: state.compass, source: 'compass' };
  }
  if (state.gps !== null && now - state.gpsAt < GPS_HEADING_FRESH_MS) {
    return { degrees: state.gps, source: 'movement' };
  }
  return { degrees: 0, source: 'none' };
}

// How the person approaches the point since the page was opened, in words: the average speed at which the distance has shrunk
// and, at that pace, how long is left. Straight lines, so a path that winds takes more.
function paceText(state, distance, now) {
  const seconds = (now - state.start.at) / 1000;
  const progress = state.start.distance - distance;
  if (seconds < PACE_MIN_SECONDS) return 'Calculando a qué velocidad te acercas…';
  if (progress < PACE_MIN_PROGRESS_M) {
    return progress > -PACE_MIN_PROGRESS_M
      ? 'Casi no te has acercado desde que abriste esta página.'
      : 'Te estás alejando del destino.';
  }
  const speed = progress / seconds; // m/s
  return (
    `Te acercas a ${(speed * 3.6).toFixed(1).replace('.', ',')} km/h de media desde que abriste ` +
    `esta página; a ese ritmo llegarás en unos ${formatDuration(distance / speed)}.`
  );
}

// What the page says and draws at time `now`, or null while there is no position. The dial is turned so that its top is the
// way the phone points: the north is where it is minus that, and so is the point; the letter N goes with the mark but stays
// upright, so it is placed and not turned.
function describe(state, target, now) {
  if (!state.position) return null;
  const { lat, lon, accuracy } = state.position;
  const distance = distanceM(lat, lon, target.lat, target.lon);
  const bearing = bearingDeg(lat, lon, target.lat, target.lon);
  const { degrees, source } = heading(state, now);
  const northAngle = (-degrees * Math.PI) / 180;
  const arrived = distance <= Math.max(ARRIVED_M, accuracy);
  return {
    distance: formatDistance(distance),
    northRotation: -degrees,
    letter: {
      x: Number((LETTER_RADIUS * Math.sin(northAngle)).toFixed(1)),
      y: Number((-LETTER_RADIUS * Math.cos(northAngle)).toFixed(1)),
    },
    targetRotation: bearing - degrees,
    direction:
      `${target.name ? `${target.name}: ` : ''}${arrived ? 'ya estás aquí, o muy cerca; ' : ''}` +
      `está al ${cardinal(bearing)} (${Math.round(bearing)}°).`,
    arrived,
    pace: arrived ? '' : paceText(state, distance, now),
    source: SOURCE_TEXT[source],
    accuracy: `Precisión del GPS: unos ${Math.round(accuracy)} m.`,
  };
}

export {
  COMPASS_FRESH_MS,
  GEOLOCATION_ERRORS,
  GPS_HEADING_FRESH_MS,
  SOURCE_TEXT,
  describe,
  heading,
  newState,
  paceText,
  readTarget,
  takeOrientation,
  takePosition,
};
