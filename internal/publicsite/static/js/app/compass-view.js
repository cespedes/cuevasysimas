import { formatDecimal } from '../shared/coordinates.js';
import {
  GEOLOCATION_ERRORS,
  describe,
  newState,
  readTarget,
  takeOrientation,
  takePosition,
} from './compass.js';
import { fill, h } from './dom.js';

// The page that says how far a point is and which way: it watches the GPS for where the person is, and for which way the phone
// points it takes the compass, if the browser gives it, and else the direction the GPS says the person is moving in (assuming the
// phone is pointed where they walk). A dial shows two things, turned so that its top is the way the phone points: where the north
// is and where the point is. The logic is compass.js.

// How long without a reading of the compass before the button that asks for it is shown.
const COMPASS_ASK_AFTER_MS = 1500;
const SVG = 'http://www.w3.org/2000/svg';

// An element of the dial (SVG): the attributes are numbers and words of ours, never what a person wrote.
function svg(tag, attrs, ...children) {
  const el = document.createElementNS(SVG, tag);
  for (const [k, v] of Object.entries(attrs || {})) el.setAttribute(k, v);
  el.append(...children);
  return el;
}

function mountCompass(root, host, search) {
  const target = readTarget(search);
  const title = target.name ? `Hacia ${target.name}` : 'Ir a un punto';
  document.title = `${title} — Cuevas y simas`;
  const back = target.placeId
    ? h('a', {
        href: host.link('place', { id: target.placeId }),
        text: '← Volver al lugar',
      })
    : h('a', { href: host.link('list'), text: '← Volver a los lugares' });

  if (!target.valid) {
    fill(
      root,
      h('p', null, back),
      h('h1', { text: 'Ir a un punto' }),
      h('p', {
        class: 'muted',
        role: 'alert',
        text: 'Falta el punto al que ir. Abre esta página desde el botón «Rumbo» que hay junto a las coordenadas de un lugar, en un móvil.',
      }),
    );
    return;
  }

  const message = h('p', { class: 'muted', role: 'status', text: 'Buscando tu posición…' });
  const distance = h('p', { class: 'compass-distance', 'aria-live': 'polite', text: '—' });
  const direction = h('p', { id: 'compass-direction', class: 'compass-direction' });
  const pace = h('p', { class: 'compass-pace', 'aria-live': 'off' });
  const source = h('p', { class: 'muted' });
  const accuracy = h('p', { class: 'muted' });
  const northMark = svg(
    'g',
    null,
    svg('path', { class: 'compass-north', d: 'M0 -90 L9 -72 L-9 -72 Z' }),
  );
  const letter = svg('text', {
    class: 'compass-north-letter',
    y: -52,
    'text-anchor': 'middle',
    'dominant-baseline': 'central',
  });
  letter.textContent = 'N';
  const targetMark = svg(
    'g',
    null,
    svg('line', { class: 'compass-target-line', x1: 0, y1: 0, x2: 0, y2: -76 }),
    svg('circle', { class: 'compass-target', cy: -90, r: 11 }),
  );
  const dial = svg(
    'svg',
    {
      class: 'compass-dial',
      viewBox: '-110 -110 220 220',
      role: 'img',
      'aria-labelledby': 'compass-direction',
    },
    svg('circle', { class: 'compass-ring', r: 90 }),
    svg('path', { class: 'compass-notch', d: 'M0 -100 L7 -112 L-7 -112 Z' }),
    northMark,
    letter,
    targetMark,
    svg('circle', { class: 'compass-center', r: 4 }),
  );
  const enable = h('button', {
    type: 'button',
    class: 'button secondary small',
    text: 'Activar la brújula',
    hidden: true,
  });
  const panel = h(
    'section',
    { class: 'compass-panel', hidden: true },
    distance,
    dial,
    direction,
    h(
      'ul',
      { class: 'compass-legend', 'aria-hidden': 'true' },
      h('li', null, h('span', { class: 'compass-key compass-key-north' }), ' Norte'),
      h('li', null, h('span', { class: 'compass-key compass-key-target' }), ' Destino'),
    ),
    pace,
    source,
    accuracy,
    h('p', {
      class: 'muted',
      text: `Coordenadas del destino: ${formatDecimal(target.lat, target.lon)}.`,
    }),
    enable,
  );
  fill(root, h('p', null, back), h('h1', { text: title }), message, panel);

  const state = newState();
  let frame = 0;

  function render() {
    frame = 0;
    const view = describe(state, target, performance.now());
    if (!view) return;
    distance.textContent = view.distance;
    northMark.setAttribute('transform', `rotate(${view.northRotation})`);
    letter.setAttribute('x', view.letter.x);
    letter.setAttribute('y', view.letter.y);
    targetMark.setAttribute('transform', `rotate(${view.targetRotation})`);
    direction.textContent = view.direction;
    pace.textContent = view.pace;
    source.textContent = view.source;
    accuracy.textContent = view.accuracy;
  }
  const schedule = () => {
    if (!frame) frame = requestAnimationFrame(render);
  };

  if (!navigator.geolocation || !window.isSecureContext) {
    message.textContent =
      'Este navegador no puede decir dónde estás (hace falta GPS y una conexión segura).';
    return;
  }
  navigator.geolocation.watchPosition(
    ({ coords }) => {
      takePosition(state, target, coords, performance.now());
      message.hidden = true;
      panel.hidden = false;
      schedule();
    },
    (error) => {
      // A failure while there already is a position (a tunnel, a cave mouth) leaves what was last known.
      if (!state.position)
        message.textContent = GEOLOCATION_ERRORS[error.code] ?? GEOLOCATION_ERRORS[2];
    },
    { enableHighAccuracy: true, maximumAge: 1000, timeout: 20000 },
  );

  // The compass is listened to at once. Safari (and the Chrome that has followed it) asks for permission to it, and only from a
  // tap: if the function that asks exists and no reading has come in a moment, a button offers to ask. The listeners are already
  // there when the permission is given.
  if (typeof DeviceOrientationEvent !== 'undefined') {
    const listen = (event) => {
      if (takeOrientation(state, event, performance.now())) schedule();
    };
    window.addEventListener('deviceorientationabsolute', listen, true);
    window.addEventListener('deviceorientation', listen, true);
    if (typeof DeviceOrientationEvent.requestPermission === 'function') {
      setTimeout(() => {
        if (state.compass !== null) return;
        enable.hidden = false;
        enable.addEventListener('click', async () => {
          try {
            if ((await DeviceOrientationEvent.requestPermission()) === 'granted')
              enable.hidden = true;
          } catch {
            enable.hidden = true;
          }
        });
      }, COMPASS_ASK_AFTER_MS);
    }
  }
  // The compass and the movement go stale with time, and the page has to notice it by itself.
  setInterval(schedule, 1000);
}

export { mountCompass };
