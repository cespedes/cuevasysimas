import { formatDecimal, formatUtm, parseCoordinates } from './shared/coordinates.js';

// The converter of coordinates: what is written is read as degrees or as UTM, and both forms are shown.
// What is shown goes into the page as text.

const input = document.getElementById('coords');
const status = document.getElementById('converter-status');
const result = document.getElementById('converter-result');
const decimal = document.getElementById('converter-decimal');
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
  utm.textContent =
    formatUtm(found.lat, found.lon) || 'No hay UTM en esta zona (cerca de los polos).';
  if (found.assumedZone)
    status.textContent = 'Se ha supuesto el huso 30, el de la mayor parte de España.';
  result.hidden = false;
}

if (input && status && result && decimal && utm) input.addEventListener('input', show);
