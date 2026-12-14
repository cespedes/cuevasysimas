import { formatDecimal } from '../shared/coordinates.js';

// A click on a map where there is nothing offers to do something there: a small popup with the coordinates and a button, `label`,
// that calls `open({ lat, lon })` (to open the form of a new place with them written in). A click elsewhere only closes it.
function offerOnMapClick(L, map, { label, open }) {
  // Leaflet closes an open popup on a click outside it and then still sends the click: that one only closed the popup, so it must not
  // open another. The close and the click come in the same turn.
  let justClosed = false;
  map.on('popupclose', () => {
    justClosed = true;
    setTimeout(() => {
      justClosed = false;
    }, 0);
  });
  // Likewise a click that closes the list of layers or the box to search a place must only close it. It is told before they close,
  // at "preclick"; a touch screen fakes mouse events first, so whether one was open is noted when the finger goes down.
  const isOpen = () =>
    !!map
      .getContainer()
      .querySelector('.leaflet-control-layers-expanded, .map-search-panel:not([hidden])');
  let openAtPress = false;
  let closingOther = false;
  map.getContainer().addEventListener(
    'pointerdown',
    () => {
      openAtPress = isOpen();
    },
    true,
  );
  map.on('preclick', () => {
    closingOther = openAtPress || isOpen();
    openAtPress = false;
  });
  map.on('click', (event) => {
    if (justClosed) return;
    if (closingOther) {
      closingOther = false;
      return;
    }
    const { lat, lng } = event.latlng;
    const box = document.createElement('div');
    const where = document.createElement('p');
    where.className = 'subtitle';
    where.textContent = formatDecimal(lat, lng);
    const button = document.createElement('button');
    button.type = 'button';
    button.className = 'btn btn-secondary btn-small';
    button.textContent = label;
    button.addEventListener('click', () => {
      map.closePopup();
      open({ lat, lon: lng });
    });
    box.append(where, button);
    L.popup().setLatLng(event.latlng).setContent(box).openOn(map);
  });
}

export { offerOnMapClick };
