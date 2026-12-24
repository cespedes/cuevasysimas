# Integration roadmap: one application for the site and the intranet

Where the code of the site and the code of the intranet of the club (`katiuskas-intranet`) are
going to meet, step by step. The aim, decided: **what a person can do with the places in the
intranet is what a person of the catalogue can do in the site**, with the same code, the same calls
to the API and the same behaviour, without copying files by hand and without the two projects
depending on each other's releases. The general decisions are in `roadmap.md`; this page is the
detail of how to get there and in what order.

## The idea

The site is built in two halves:

- **Documents** (the home page, a place, the legal pages, signing up and in) are written by the
  server. Search engines, the previews of a link and people with no script read them. They stay
  as they are.
- **The application** (adding and editing places, their points and files, the history, the
  moderation, later systems and zones) is HTML, CSS and JS over the API. It is **owned by this
  repository** and used by two hosts: the pages of the site, and the intranet.

The application never talks to a fixed place. It is given a **host**, an object that the page
that loads it builds, with what changes from one home to the other:

| The host gives | In the site | In the intranet |
|---|---|---|
| `api(method, path, body)` | `fetch` to `/api/v1` with the session cookie | its own `api.js`, to its proxy, which signs an assertion |
| `me` | `GET /api/v1/me` | the same, through the proxy |
| `link(kind, id)` | the addresses of the site | the addresses of `/lugares` |
| `pieces` (optional) | none | activities of a place, the outbox of changes, its modal and layout |

What the application needs from outside is only that. The API is the contract: the calls are the
same in both homes (`api.md`), and the rules of who may do what are applied by the server, never
by the application, which only hides what `GET /api/v1/me` says does not work.

### Pieces

`host.pieces` is optional, and so is each piece in it: without them the pages are as in the site.
A piece is a function, which may be `async`, that draws inside the element it is given, with its own
heading, and asks only its host for what it needs (the catalogue's `api` knows nothing of it). If it
throws or its promise fails, the application says so in its place and the page goes on; the page
does not wait for it.

| Piece | Called | Given | Draws |
|---|---|---|---|
| `activities(box, place)` | on the page of a place, after its files | an empty element and the place as `GET /places/{id}` gives it | the activities of the club that went, or are to go, to the place |

The other pieces that the table above names are added when a slice needs them.

## What is already done

- **One way of editing.** The API of the places edits through the same service as the forms of the
  site: revisions with a note and a base revision, limits for the registered, an edit that changes
  nothing writes nothing. History, restoring, reports and `GET /api/v1/me` are routes. The people
  of the site use them with the cookie of their session, checked to come from the site.
- **Shared modules**, in plain JS with tests in Node: the map base (`map-base.js`), the markers and
  popup of a place (`map-places.js`) and the reading and writing of coordinates
  (`coordinates.js`), used by the home page, the pages of a place and the forms.
- **Both homes already use the catalogue.** The intranet forwards `/api/v1/places…` with signed
  assertions; systems and the mirror of OpenStreetMap are open to any client (and, to change a
  system, to the moderators of the site).

## Where it stands

The slices of step 1 are made, each next to the plain page that it is to replace, which
stays until the application is as good:

| Slice | Application | Plain page |
|---|---|---|
| Editing a place | `/app/lugares/{slug}/editar` | `/lugares/{slug}/editar` |
| History, restoring, reporting | `/app/lugares/{slug}/historial`, `/avisar` | `/lugares/{slug}/historial`, `/avisar` |
| The list with its map | `/app/lugares` | the home page (a document, which stays) |
| The page of a place, with its photos and files | `/app/lugares/{slug}` | `/lugares/{slug}` (a document, which stays) |
| Adding a place (the editor with no place, and the zone picked by a search) | `/app/lugares/nuevo` | `/lugares/nuevo` |
| Moderation (reports, latest changes, one person) | `/app/moderacion` | `/moderacion` |
| Systems of cavities (list, one system, its cavities and files) | `/app/sistemas`, `/app/sistemas/{id}` | none |
| The compass: how far a point is and which way | `/app/brujula?lat=…&lon=…` | none |

With the zones open to read for the people of the site, the editor also changes the zone of a
place, so the slices above are the whole of step 1: what is left before the plain
forms can go is to delete them. The pages of the site now link to the application for whoever is
signed in (the buttons of a place, «Añadir un lugar» and «Moderación»); the page of the
application sends to the plain one if the browser has no script, so the plain pages and their
routes stay until that fallback is no longer wanted. The list (`/app/lugares`) is for people who
are signed in and reads `GET /api/v1/places`; nothing links to it yet, since the home page has its
own list for everybody.

The host that the pieces take is `{api, link, fileUrl, go}`, plus the optional `pieces` (above);
`me` is added to it when a slice needs it.

## Steps

Each step leaves everything working and can be stopped there. A step is not started until the
one before it has been used for a while.

### 1. The core of the application, in this repository

Build the application inside the site, one **vertical slice** at a time, each used by people of
the site with the cookie and compared against the form that it replaces:

1. **Editing a place**: the form (fields that depend on the type, the coordinates in any of the
   formats that are read, the other points), its note, the base revision and what to do on
   `409 edit_conflict` (show what changed and let the person decide), and the limits that
   `/me` gives.
2. **History and restoring**, and the report of a place.
3. **The list and the map** with their filters (the home page, in its application form: the
   documents keep their static version for the ones with no script).
4. **The view of a place**, with its points, files and what the person may do.
5. **Photos and files**: attaching, the caption, removing.

How it is built:

- A folder of its own (`static/js/app`, with what it shares with the maps in `static/js/shared`),
  served by the site under a path that has a version in it, with no build step: ES modules, one
  file per piece. The version is a digest of every script (`publicsite.JSVersion`, computed when
  the process starts from what is embedded in it), and the pages carry it:
  `/static/js/v<digest>/app/place-page.js`. The modules import each other by relative paths, so
  the browser never runs modules of two versions together, and the files under a version never
  change, so they are cached for good (`immutable`); a digest that is not the current one is
  `404`. Leaflet stays copied, as now.
- The pieces take the `host` and nothing global. Calls to the API go only through `host.api`.
- Strict content policy kept: no inline script, no inline style, the same three tile providers.
- Tests in Node for the logic (what to show for a `me`, how a conflict is merged, how a body is
  made from a form) and a test in Go that every page that loads the application keeps the policy.
- The forms of the server stay **until the slice that replaces each one is equal to it**; then
  the form, its route and its tests are deleted in the same change.

### 2. Moderation through the API

Moderation was pages of the server. **The routes are made** (`/api/v1/moderation/…`, see
`api.md`): the queue of reports and closing one, the latest changes, undoing what a person did
across places, suspending and reinstating an account. Only moderators (`me.moderator`) may call
them. **The page is made too**, as one more piece of the application (`/app/moderacion`, whose shell
is only for moderators, as the page of the server is), next to the pages of the server, which stay
until it is compared with them; the host gives it the address of its views with
`link('moderation', {tab | person})`. What is left is to delete the pages of the server and
their routes. It is the last server-written interactive page.

### 3. Systems, zones and the rest, for the people of the site

The three decisions about permissions are made, each with its rule in `contract.md`, its tests
of refusal and its piece in the application:

- **Zones**: the registered read the tree and add a zone below another (not a country, nothing in
  Spain, ten a day). The editor has a field that looks for the zones that match as the person
  types, each shown with what it is in, as the intranet does, and «¿Falta tu zona?» to add one,
  offered only where the person may (not in Spain, unless `can.add_zones_anywhere` of `/me` is
  true).
- **Systems**: they read the list (only what they may know exists) and put a cavity in a system by
  editing it, which takes only if they may edit it and the whole system. The editor has the
  selector. Making and changing a system is open to them too, as to anybody (block B, below).
- **How open a place is**: whoever manages the place changes it; whoever made a place
  manages it, and so do the moderators, and the page of a place has the panel for whoever
  `manageable` says. The grants are changed by whoever manages the place. A place is deleted
  (button «Borrar el lugar», by `manageable` too) by whoever manages it.

What stays for clients (the references that each keeps of a place) never reaches the application
of the site.
The mirror and the links to OpenStreetMap are open to them too (block C, below).

### 3b. The application grows until it does what the intranet does with the places

The intranet is not adopted piece by piece yet. Before that, the catalogue's own application
takes on what the intranet has for the places and the application does not, so that the day the
intranet uses it nothing is lost. The blocks, in the order they are done:

| Block | What it is | Permissions |
|---|---|---|
| A. Texts | Access, description and sheet edited one at a time | already in the API |
| D. List and map | Distance from here, sort by column, filters by type and state | none |
| E. Compass | Bearing and distance to a place | none (in the browser) |
| B. Systems | List, page of a system, its cavities and files | decided: everybody signed in |
| F. Reference data | Types, subtypes, geologies and zones, for admins | decided: admins and moderators |
| C. OpenStreetMap | Link a place to an element, layer of points | decided: everybody signed in |
| G. Activities | Outings of the club that went to a place | belong to the intranet |
| H. Offline use | Service worker, local copy, queue of changes | none; the largest |

The quick edit of the intranet («Corregir datos») only exists for a page loaded in part with no
connection, so it belongs to block H. Whatever is built from A on must be able to queue its
changes later: each one is a change on a `base_revision`, which is what a queue needs.

Done: **A**, in the page of a place (each long text has its own button and form, and changes
only that text), and **D**: the list has search, filters, sort and map, and, when the browser says
where the person is, a column with the distance (and the order by it), the person on the map and
the map starting on them. The maths of distance and bearing is in `static/js/shared/bearing.js`,
used by the compass too.

**F** is done: `/app/catalogos` (the types of place, the classes of cavity and the geologies:
rename, delete if fixed or in use allows it, add) and `/app/zonas` (look a zone up, rename it or
change its kind, move it, add one inside, delete it if empty). The routes that change them are
for the admins of the trusted clients, as before, and now also for the moderators of the site,
who are not members of a group (`ProtectTrustedOrModerators`); `can.manage_reference_data` of
`/me` says who, and the list of places shows the two buttons only to them. Merging zones is not in
the pages, on purpose (it cannot be undone), as in the intranet.

**C** is done. The mirror (`GET /osm/…`) is open to every person who is signed in, and so are the
links of a place (`PUT`, `DELETE` and `POST …/review` of `/places/{id}/links/osm`), which, like any
change of a place, take only where the person may edit it and count in their limit of changes.
`can.manage_osm` of `/me` is true for everybody. The page of a place has an OpenStreetMap section
with the link (or the way to make one, with the candidates near the place), what OpenStreetMap says
next to what the place says, a button to copy each value that differs (only if the person may change
that part of the place) and, when the element changed after it was linked, what changed and the way
to mark it as reviewed. The same section is in the editor of a place (`/app/lugares/{id}/editar`),
where a copied value goes into the form, not to the server, and is saved with the rest. The map of
the list, and that of the home page for a person who is signed in (`data-osm` in the page; a visitor
never asks for them), has a magnifier that looks for an element of the mirror by name (and, for the
members of the clients, for a town or a peak through the geocoder) and a layer for each category of
element, from a zoom where a few kilometres are on screen; choosing a result turns its layer on and
opens its popup. The popup has «Añadir al catálogo», which opens the form of a new place
(`/app/lugares/nuevo?osm=node/42`) filled with what the element says; the place is made as that
element.

A click on an empty spot of those two maps offers «Crear un lugar aquí», with the coordinates of
the spot: it opens `/app/lugares/nuevo?lat=40.5&lon=-3.25` with them written in. The editor, for
a new place or an existing one, has «Usar mi ubicación» (where the browser can say where the
person is: https and permission) under the coordinates and in each extra point.

When the coordinates of the editor change (typed, from a click on the map or from the device),
it asks `GET /areas/locate` and proposes the zone they are in, as the intranet does: only if the
zone is empty or still holds an earlier proposal, never over one the person chose or is looking
for, and a failed lookup says nothing.

**B** is done: `/app/sistemas` (the list, with a search and, for whoever may, the form to make
one) and `/app/sistemas/{id}` (description, map, every cavity with what the person may see of
it, its files, and, for whoever may, editing, putting cavities in and out, and deleting). Who
may is in `can.manage_systems` of `/me`, which is true for everybody who is signed in: a system
follows its cavities, so what a person may change is what they may edit in every one of them, and
deleting one is for admin and board, as for a person of a client. The page of a place links to its
system. The same call that the intranet makes (`PUT /systems/{id}/places` with the cavities whole)
is the one the page makes.

**E** is done: `/app/brujula` takes the point in the address (`lat`, `lon`, `nombre`, `lugar`),
watches the GPS and the phone's compass (or, with no compass, the direction of movement) and
shows the distance, a dial and the speed of approach. The page of a place offers «Rumbo» for its
coordinates and for each other point, only on a phone (a touch screen; the application also asks
for a GPS and a secure connection), in the page of the application and in the page of the site
for whoever is signed in (there it is hidden by the stylesheet unless the screen is touched). It
needs no API, so nothing else is asked of the host.

### 4. The intranet uses the application

The only step that touches the other repository, and so it is done by its owner or with their
express permission, one slice at a time:

1. **Vendoring.** The intranet receives the application as a folder pinned to a version, copied
   by a command (`make sync` or similar) that writes the version into a file; it is committed
   there. It is **not** loaded from the site at run time: that would break the offline use,
   make the intranet depend on a site it does not control, and make a release of one a release of
   the other. The intranet decides when to take a new version.
2. **The host of the intranet**: its `api.js` and its proxy are the `host.api`; its links are
   `link`; activities and the outbox are `pieces`. What the intranet has that the application
   does not (activities, its layout, its modal) stays in the intranet and plugs in through
   `pieces`.
3. **Replace by slices**: for each page of `/lugares` the application's piece takes the place of
   the intranet's own, in the order of step 1, and the old file is deleted in the same change.
   The intranet's own tests of that page are kept as the evidence that nothing was lost.
4. **Homogenize** what differs: if the intranet had a behaviour that the application lacks and
   it is wanted, it goes into the application (and so into the site); if it is not wanted, it
   goes. The same API calls in both are the rule, and a call that only one of them makes is
   either added to the API or removed.

The result: the 5,300 lines of JS and the CSS of `/lugares` of the intranet shrink to the host
and the pieces that are the club's own.

### 5. Place pages in the intranet that read with no script (optional)

A place of the intranet could show its information even with no script (with the parts that need
JS, such as activities, completed by it). It needs two things that the intranet does not have: an
HttpOnly cookie session instead of a token in the page, and one generator of the HTML of a place.
The preferred way is that the catalogue gives the view of a place as an HTML fragment (`Accept:
text/html`) that the intranet embeds, so that there is **one** generator. It has little value for
an intranet (no search engines, and offline use is better covered by step 6), so it is done only
if somebody asks for it and after the others.

### 6. Progressive web app

On top of the application, in both homes:

- A manifest and a **service worker** that keeps the pieces of the application, the places that
  were seen and the map tiles of an area chosen for the field, where a cave has no coverage.
- An **outbox** for changes made without a connection, sent when it comes back. The intranet's
  service worker and outbox are the model, and the outbox is the one thing that needs the API to
  be safe to repeat: every change that waits carries its `base_revision`, so that sending it late
  is a conflict that the person resolves, never a silent overwrite.
- The shared pieces ask nothing of the host about this beyond `pieces.outbox`.

## Rules that keep the two homes together

- **The API only grows.** A field or a route is added, never changed under a client; a change that
  cannot be additive is a new version of the path. The application tolerates a field it does not
  know and reads `me` instead of guessing the permissions.
- **One version of the application at a time per home**, written in the file that the intranet
  copies. The site always runs the latest one; the intranet runs the one it took, so the API has
  to keep serving it for as long as the intranet has not moved.
- **No logic of permissions in the application.** If a button depends on a rule, the rule is
  in `/me` or in the answer of the server.
- **Documents never need the application.** A page that is read by a search engine or a link
  preview is complete with no script.
- **Language**: code, comments and docs in English, texts for people in Spanish, as now.

## Open questions

- **The shape of the host** is a sketch until step 1 makes the first two slices; it is expected to
  change there, before the intranet depends on it.
- **How the application is shared with other clients** (other clubs): the same vendored folder, or
  a published package. Not decided until a second client asks.
- **Entering the site from an organization** (`roadmap.md`, step 2) changes who is `me` for the
  people of a client; it should be solved before the application is shown to them in the site.
- **The size of the application** and what is loaded on a page that only needs to read: the pieces
  have to be loadable one by one.
