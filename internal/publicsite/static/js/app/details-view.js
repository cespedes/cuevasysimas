import { h } from './dom.js';

// The lines of details of a place (what place-info.js says of it): a label and its value, which may be text, the zones that the
// place is in (each a link), a link to OpenStreetMap, the system it is in (a link to its page), and the way to the compass,
// which is drawn only if `guide` says the person may use it.
function detailRows(host, rows, guide) {
  return rows.map((row) =>
    h(
      'div',
      null,
      h('dt', { text: row.label }),
      h(
        'dd',
        null,
        row.zones
          ? row.zones.flatMap((z, i) => [i ? ' › ' : null, h('a', { href: z.href, text: z.name })])
          : row.system
            ? h('a', { href: host.link('system', row.system), text: row.system.name })
            : row.text,
        row.href
          ? [
              ' · ',
              h('a', {
                href: row.href,
                target: '_blank',
                rel: 'noopener noreferrer nofollow',
                text: row.hrefText,
              }),
            ]
          : null,
        guide && row.guide
          ? [' · ', h('a', { href: host.link('compass', row.guide), text: 'Rumbo' })]
          : null,
      ),
    ),
  );
}

export { detailRows };
