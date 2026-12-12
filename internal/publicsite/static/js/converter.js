import {
  formatDecimal,
  formatDegreesMinutes,
  formatDegreesMinutesSeconds,
  formatUtm,
  parseCoordinates,
} from './shared/coordinates.js';

// The converter of coordinates: what is written is read in any of the formats that are known, and it is shown in all of them.
// What is shown goes into the page as text.

const input = document.getElementById('coords');
const status = document.getElementById('converter-status');
const result = document.getElementById('converter-result');
const decimal = document.getElementById('converter-decimal');
const minutes = document.getElementById('converter-dm');
const seconds = document.getElementById('converter-dms');
const utm = document.getElementById('converter-utm');

function show() {
  const text = input.value.trim();
  result.hidden = true;
  status.textContent = '';
  if (!text) return;
  const found = parseCoordinates(text);
  if (!found) {
    status.textContent = 'No entiendo esas coordenadas.';
    return;
  }
  decimal.textContent = formatDecimal(found.lat, found.lon);
  minutes.textContent = formatDegreesMinutes(found.lat, found.lon);
  seconds.textContent = formatDegreesMinutesSeconds(found.lat, found.lon);
  utm.textContent =
    formatUtm(found.lat, found.lon) || 'No hay UTM en esta zona (cerca de los polos).';
  if (found.assumedZone)
    status.textContent = 'Se ha supuesto el huso 30, el de la mayor parte de España.';
  result.hidden = false;
}

if (input && status && result && decimal && minutes && seconds && utm)
  input.addEventListener('input', show);
