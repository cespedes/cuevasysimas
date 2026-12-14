import { h } from './dom.js';
import { zoneChain, zoneDetail } from './place-form.js';

// A field to choose a zone of the tree of zones: the person types part of a name, the zones that match are looked for as they type, and
// each is shown with what it is in, so that two zones with the same name are told apart ("Valdemanco — Madrid, España"). The element is made
// once and put in the form each time it is drawn, so it keeps what was typed and the choice.
const SEARCH_DELAY_MS = 200;
const SEARCH_LIMIT = 12;

// createZonePicker(host, { id, initial, onChange }) gives { el, area, typing, setArea(area | null), focus() }.
// `initial` is the zone already chosen: { id, name, line } (`line` says where it is, as the place has it), or a whole area.
// `area` is the zone chosen (null while what is typed is not a choice); `typing` is whether there is text that is not a choice.
// onChange(area) is called whenever the choice changes, also when it is set with setArea.
function createZonePicker(host, { id = 'zone_query', initial = null, onChange } = {}) {
  let current = initial;
  let results = [];
  let active = -1;
  let timer = 0;
  let request = 0;

  const input = h('input', {
    id,
    name: 'zone_query',
    type: 'text',
    role: 'combobox',
    autocomplete: 'off',
    'aria-expanded': 'false',
    'aria-controls': `${id}-results`,
    placeholder: 'Escribe un municipio, una provincia, un país…',
  });
  const list = h('ul', {
    class: 'zone-results',
    id: `${id}-results`,
    role: 'listbox',
    hidden: true,
  });
  const line = h('p', { class: 'muted zone-chosen' });
  const el = h(
    'div',
    { class: 'zone-picker' },
    h('div', { class: 'zone-combo' }, input, list),
    line,
  );
  input.value = current?.name ?? '';

  function showChosen() {
    line.textContent = current ? (current.line ?? `${current.kind} · ${zoneChain(current)}`) : '';
  }
  showChosen();

  function close() {
    list.hidden = true;
    input.setAttribute('aria-expanded', 'false');
    active = -1;
  }

  function choose(area) {
    const changed = current?.id !== area?.id;
    current = area;
    input.value = area ? area.name : '';
    showChosen();
    close();
    if (changed) onChange?.(current);
  }

  function render() {
    list.replaceChildren(
      ...(results.length
        ? results.map((area, i) =>
            h(
              'li',
              { role: 'option', 'data-index': String(i), 'aria-selected': String(i === active) },
              h('strong', { text: area.name }),
              ' ',
              h('span', { class: 'muted', text: zoneDetail(area) }),
            ),
          )
        : [h('li', { class: 'zone-none', text: 'No hay ninguna zona con ese nombre.' })]),
    );
    list.hidden = false;
    input.setAttribute('aria-expanded', 'true');
  }

  async function search() {
    const text = input.value.trim();
    if (text.length < 2) {
      close();
      return;
    }
    const mine = ++request;
    try {
      const found = await host.api(
        'GET',
        `/areas?search=${encodeURIComponent(text)}&limit=${SEARCH_LIMIT}`,
      );
      if (mine !== request) return; // A newer search is on its way.
      results = found;
      active = -1;
      render();
    } catch {
      close();
    }
  }

  input.addEventListener('input', () => {
    // Typing is no longer the choice made before.
    if (current && input.value !== current.name) {
      current = null;
      showChosen();
      onChange?.(null);
    }
    clearTimeout(timer);
    timer = setTimeout(search, SEARCH_DELAY_MS);
  });

  input.addEventListener('keydown', (event) => {
    if (list.hidden) {
      // Enter in the field must not send the form while the person is still looking for the zone.
      if (event.key === 'Enter' && !current && input.value.trim()) event.preventDefault();
      return;
    }
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      event.preventDefault();
      if (!results.length) return;
      active = (active + (event.key === 'ArrowDown' ? 1 : -1) + results.length) % results.length;
      render();
    } else if (event.key === 'Enter') {
      event.preventDefault(); // It chooses (or does nothing); it does not send the form.
      if (active >= 0) choose(results[active]);
    } else if (event.key === 'Escape') {
      event.preventDefault();
      close();
    }
  });

  // mousedown, not click: the field loses focus before a click arrives.
  list.addEventListener('mousedown', (event) => {
    event.preventDefault();
    const item = event.target.closest('li[data-index]');
    if (item) choose(results[Number(item.dataset.index)]);
  });
  input.addEventListener('blur', close);

  return {
    el,
    get area() {
      return current;
    },
    get typing() {
      return !current && input.value.trim() !== '';
    },
    setArea: choose,
    focus: () => input.focus(),
  };
}

export { createZonePicker };
