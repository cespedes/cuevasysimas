# Architecture

The catalogue is one Go server and one PostgreSQL database. It has three faces:

```
 clients (the intranet of the club…)         everybody │  Authorization: Bearer <signed assertion>
 │ ▼                                              ▼ /api/v1/places, /systems, /areas, /osm
 /api/v1/public/*   and the pages:  /  /lugares/{name}-{id} │  who may see or change what
 │   what a visitor may know, nothing else ▼                                         ▼
 internal/places  ──  internal/access  ──  internal/publicplaces, internal/publicsite │ ▼
 PostgreSQL, schema `catalogue`
```

## What is where

- **`internal/places`**: the catalogue itself. A place has a type (and a subtype for a cavity), a
  main coordinate, a zone, other points, files, an optional system of connected cavities, and a
  visibility. `redact.go` decides what a viewer may know of a place, and nothing else does.
- **`internal/areas`**: the tree of zones (states and their administrative divisions, seeded).
- **`internal/osmmirror`** and `cmd/osmsync`: a local copy of the OpenStreetMap elements that
  matter, kept apart from the places and joined by element type and id (`osm-integration.md`).
- **`internal/access`**: viewers, audiences, parts, actions and rules. A `Viewer` is an assertion by
  an issuer; `Rules.Allows` is the only question about who may do what.
- **`internal/accounts`**: who acts. An account is a person or a service; a service is registered as
  an issuer with its public key, and a person has an identity (issuer and subject) that makes their
  account the first time they change something.
- **`internal/assertion`** and **`internal/auth`**: the signed statement by which a client says who
  is acting, and the middleware that turns it into a viewer.
- **`internal/publicplaces`** and **`internal/publicsite`**: the public face. Every field they say
  is copied by name from a place that has already been redacted, so what is not copied is never
  said. The site is made of pages that the server writes (they say everything with no script, and
  are what search engines read) and a script that adds the map to the home page and a small one to
  each place: `static/js` (ES modules, no build step) and Leaflet, copied into `static/vendor`. The
  scripts only ask the public API, and tiles come from OpenStreetMap, the IGN and Esri, which is
  why a page with a map has its own, wider, content policy than one with none. What a place says
  is only ever put into a page as text. The home page filters by `q`, `zone` and `bbox`
  (`publicplaces.Filter`), the same in the pages and in the API. What the maps have in common
  with the clients that draw the same ones (the layers of tiles, the names and colours of the
  states of a place, the map with its layers and scale) is in `static/js/shared/map-base.js`, which
  asks nothing of the page (Leaflet is given to it) so that a client can keep a copy; a test checks
  that the hosts of its tiles are those that the content policy allows. What the maps draw of a
  place (its marker, the markers and the names of its other points, the popup) is in
  `static/js/shared/map-places.js`, shared the same way; the names of the states and of the kinds
  of point are also written in Go, and a test checks that both say the same. Coordinates are written
  and shown as decimal degrees only; `static/js/shared/coordinates.js` (pure, shared the same way)
  reads and writes the other formats (degrees and minutes, degrees, minutes and seconds, UTM), and
  only the converter page (`/conversor`, a script and no tiles) and the
  place form's link to it use that.

## The people of the site

Anybody can register in the site (`internal/people`, `internal/registrationbot`, `internal/mailer`
and the pages of `internal/publicsite`) when the registration bot is configured; whether *new*
people may register is a setting (`REGISTRATION_OPEN`), so the site can be built, tried and opened
afterwards. There are no passwords:

1. The person gives a **name** (the one shown as the author of what they add), an **email** and a
   **phone**, which is mandatory. The site does not say whether either already has an account.
2. The page that follows links to the project's Telegram bot. The person opens it and shares
   **their own contact**: whatever they write, the bot answers by asking for it, with a button that
   stays shown (as the club's intranet does), so the link carries no token. The bot accepts the
   contact only if it is the sender's (the user of the contact is the user who wrote) and a
   registration is waiting for its phone; the link in step 3 goes to the email of that
   registration.
3. Then an **email** goes out with a link; opening it shows a button, and pressing it makes the
   account (an account of the catalogue, with an identity of the issuer `cuevasysimas`) and the
   session. The link only shows the button because mail programs open links, and that must not use
   them up. The email carries a **code of six digits** too, for whoever reads it on a device other
   than the browser where they registered: the page of the registration (which says that the bot
   can also be reached from Telegram, by its name) takes it and completes the registration there.
   It is kept as a hash, and five wrong ones leave only the link.
4. To **sign in**: the email, and a link, single use and 15 minutes, goes to it (and to Telegram).
   It carries a code of six digits too, which the page that follows takes with the address, for
   whoever reads the mail on a device other than the browser they are signing in from; five wrong
   ones leave only the link. The answer is the same for an address that has no account, and so is
   that of a code that does not work.
5. A **session** is an opaque token in the cookie `cuevasysimas_session` (`HttpOnly`, `Secure`,
   `SameSite=Lax`), of which only the hash is kept. A page for a person is never kept by a shared
   cache. Every form is checked to come from the site (`Origin`), and the ones that cost an email
   have a limit per address.
6. **My account** shows what is kept, downloads it, and deletes it: email, phone and Telegram
   account go, and what the person made stays with no name.

The viewer of a signed-in person is an assertion like any other: issuer `cuevasysimas`, their
subject and name, and **no group**, which is what *registered* means to the rules of visibility
(`access.KindRegistered`): somebody with an account that belongs to nothing.

## Editing in the site

Anybody who is signed in can add and correct places (`internal/publicsite/editing.go`, forms that
work with no script), as far as the place says:

- **What a place says** (`places.Visibility` and its grants): three levels of who *sees* (the place,
  where it is, what is said of it), each `private`, `registered` or `public`, and who *edits*
  (`private` or `registered`). Those the place is granted to (a person, an organization, a group, a
  role: `permissions.md`) see all of it and edit or manage it by their level; the
  moderators do everything. A person may change a part if a rule says they may write it **and** they
  may see it: the form shows only those parts, and what a
  person may not change stays as it is whatever is sent (`places.Service.Edit`). A place made in
  the site starts public, with where it is for the registered, and editable by them
  (`places.OpenVisibility`: a cave that anybody could find is a cave that anybody could harm); one
  made through the clients' API starts private, granted to the groups of whoever makes it. In both
  cases whoever makes a place manages it (`places.OwnerGrant`, a grant to the person), and so do the
  moderators; whoever manages the place changes it.
- **History**: every change leaves a revision with who made it, when, a note and the whole state
  after it, kept by the database (`database.md`), whoever makes it. Nothing is deleted: a restore
  is a new revision that says which it restored, so the vandal and whoever undid it are both in
  the history. The history is open to the registered, and shows the people that a client vouches
  for by that client (`Club Katiuskas intranet`), not by name, which only the moderators and the
  people of the same client see.
- **Two people editing at once**: the form carries the number of the last revision it saw; if the
  place has changed when it is sent, nothing is written and the person is told, with what they typed
  kept and the new revision in the form, so that saving again is deciding to overwrite.
- **Limits** (for the people of the site, not the club): 30 changes an hour and 10 new places a
  day; texts of at most 30000 characters; 30 other points; 10 reports a day. Writes are checked to
  come from the site and limited per address.
- **Reports**: a registered person can report a place; the notice goes to the project's channel
  of Telegram, like every change, and the report waits in the moderation page until a moderator
  closes it.
- **Photos and files**: a person who may change the content of a place attaches an image (JPEG, PNG,
  GIF or WebP) or a PDF, at most 10 MiB and 20 a day, with an optional caption, from the page of
  the place (`internal/publicsite/files.go`); the type is decided from the bytes, never the name.
  They are shown **only to people who are signed in and may see both the content and the location
  of the place**: a photo says where a place is, and its metadata may say it exactly (the GPS of a
  phone), and the site does not strip it, so a photo is not more open than the location. Whoever
  attached a file removes it, and so does whoever manages the place. Each addition or removal is a
  revision with a note ("Fichero añadido: boca.png") and no change of state: the bytes are not in
  the history, and restoring a version does not bring a file back. Undoing what a person did
  (see "Moderation") removes the files they attached in that period. The files are served from the
  site with the cookie, as images or PDFs only, never as pages.
- **One way of editing**: the API of the places edits the same way as the forms
  (`places.Service.Edit` and `Patch`), for the clients and for the people of the site, so that an
  application over the API works for both. Every edit may carry the revision it was made on
  (`base_revision`) and a note, and the history, the restore, the reports and `GET /me` are routes
  too. The people of the site reach those routes with the cookie of their session
  (`auth.Authenticator.WithSite`, wired in `cmd/cuevasysimas` over `people.Service.Authenticate`),
  checked to come from the site on anything that changes something and limited as above; an
  assertion is never taken for a person of the site, and what is a client's and not a person's
  (the references) and what is for admins (the reference data, changing zones, deleting a system)
  stay for the clients and the moderators of the site; the rest of the routes are open to a
  person of the site as to one of a client (`auth.Authenticator.ProtectPeople`), each as the place
  or the system allows. An edit that changes
  nothing writes no revision.
- **The application** (`static/js/app`, `integration.md`): editing a place, its history (with
  restoring) and reporting it are also made as scripts over the API, at
  `/app/lugares/{slug}/editar`, `/historial` and `/avisar` (the scripts are served under the
  version of the scripts, `/static/js/v<digest>/…`, a digest of all of them that the server
  computes at start-up: what is under it never changes, so it is cached for good, and a page
  never mixes modules of two versions; a shell of the server that carries the
  number of the place, with a policy that lets the script ask the site's own API and nobody else),
  and so is the list of the places with its map, at `/app/lugares` (`places-list.js` is the
  search, filters and order with no page in it, `places-view.js` draws the table and the map; the
  shell loads Leaflet and its policy adds the three tile providers, as the maps of the pages),
  and adding a place, at `/app/lugares/nuevo` (the same editor with no place; the zone is picked
  by a search of the tree, which the people of the site read and add to, and the cavity says its
  system, chosen among those that the person may know), and the page of a place, at
  `/app/lugares/{slug}` (`place-info.js` says which parts there are
  and what each says, from what the API leaves out for the person; `place-view.js` draws it with
  the small map; `files.js` and `files-view.js` are the photos and documents, in the page of the
  place, with the form to attach one and the button to remove those that the API says
  `removable`; the free texts go through `rich-text.js`, which has the rules of the server's
  `richtext.go` and is tested with the same cases, and turns them into nodes, never markup;
  `catalogue.js`, `catalogue-view.js` and `zones-view.js` are the pages that look after the
  reference data (`/app/catalogos`) and the zones (`/app/zonas`);
  `osm.js`, `osm-view.js`, `osm-layer.js` and `map-search.js` (the magnifier) are what the
  application knows of OpenStreetMap (the candidates, the comparison with the place and the copy of
  a value; the section of the page of a place; the points on the map of the list); the editor starts
  from an element with `?osm=`;
  `systems.js`, `systems-view.js` and `system-view.js` are the list of systems, at `/app/sistemas`,
  and the page of one, at `/app/sistemas/{id}` (the same logic with no page in it, and the file box
  of the place for the files of a system; `details-view.js` draws the lines of details that the page
  of a place and the cavities of a system share); `compass.js` and `compass-view.js` are the compass
  page, at `/app/brujula` (the point comes in the address; `compass.js` works out the heading, the
  distance and the words with no page in it, and the view draws the dial and listens to the GPS and
  the compass); `position.js` asks the browser where the person is (only the pages of the
  application do, never the public ones) and draws them on a map, `places-list.js` orders by the
  distance from there using `shared/bearing.js`; `text-edit.js` and `text-edit-view.js` change one
  long text of the place on its own (access, description, sheet) with a PATCH on the revision the
  page has; `visibility.js` and `visibility-view.js` are the panel that says how open a place is,
  and `grants.js` and `grants-view.js` the one that says who it is granted to, both in the page of
  the permissions (`permissions-view.js`, only for whoever manages the place). `place-form.js` and `place-history.js` are
  the logic with no page in it (values, the body of the API, the merge of an edit made on a place
  that changed, what a revision says), `place-editor.js`, `history-view.js` and `report-view.js`
  draw it, `dom.js` builds the page with text only, and `site-host.js` is what the pieces ask of the
  page they run in. `GET /places/{id}` says in `editable` which parts the person may change, so that
  only those fields are drawn. The plain form stays beside it until the application equals the other
  pages that the forms make.
- **Not yet**: systems and the visibility from the site (`roadmap.md`).

## Moderation

The people who look after the site are **moderators** (`internal/publicsite/moderation.go`, page
`/moderacion`). A moderator is a person of the site who holds the role, which only the command
`moderator` gives (`moderator grant -email …`: nobody makes themselves one from the site). For the
rules of the catalogue they are one of the admins of a trusted issuer (the site is its own
issuer), so they see, change and manage every place, closed ones included, and see by name who
made each change. Their pages answer 404 to anybody else, and the header links to them only for
them. They do three things:

- **Read and close the reports.** The open ones, the oldest first, with who sent them, the other
  open reports of the same place, and a note when they are closed; the closed ones stay listed.
- **See what people changed lately**, in any place, and the changes of one person.
- **Act against somebody who abuses the site.** *Undo their changes* of the last hour, day or
  week: each place they changed goes back to how it was before them, as a new revision (a revert
  that says it was moderation), so nothing is lost and it can be undone; the files they attached
  in that period are removed. It only goes back over a
  place where theirs are the latest changes: one that somebody else changed afterwards, or that
  they made, is left and reported, to be looked at by hand. *Suspend* their account with a reason
  only moderators read: they cannot sign in, their sessions and links are closed, what they made
  stays with their name, and it can be taken back. A moderator cannot be suspended.

All three are also routes of the API, `/api/v1/moderation/…` (`internal/moderation`), which only
moderators call (`me.moderator`: with the bearer assertion or the cookie, and also the admins of a
trusted client) and which tell Telegram what the pages tell; they are there only where the site has
accounts. The pages of the server and the routes do the same things, and the moderation page also
exists as a piece of the application, at `/app/moderacion` (`moderation.js` is the logic with no
page in it, `moderation-view.js` draws the reports, the changes and one person over those routes;
its shell answers 404 to whoever is not a moderator, as the pages do; `integration.md`).

A moderator is not shown anybody's email or phone: they need none of it to look after the places,
and the account page of each person is the only place that has them. Moderating the people that a
client vouches for (the club's members) is that organization's, so they are not suspended here;
their changes can be undone like anybody's.

The map of the home page asks for its data to `/lugares.json`, which says to a signed-in person what
they may see (the public API knows no cookie).

## Principles

- **Closed by default.** A place made through the clients' API is private, granted only to the
  groups of whoever makes it, until somebody opens it, at a level of its own. A place that is closed
  does not exist for whoever may not see it: no data, no count, a 404. (What is made in the site
  starts open, as a wiki: see "Editing in the site".)
- **The catalogue never asks the clients.** A person is proved by a signature that can be checked
  alone; it keeps no session and calls nobody. A client keeps the ids of what it uses and asks the
  names (`GET /places/refs`).
- **What is in use is not deleted.** A client says which places it uses (references) and the
  catalogue refuses to delete one that any client uses.
- **No foreign key is ever anything but `ON DELETE RESTRICT`** (but the zone of an element of the
  mirror, which is derived), and every table is in the schema `catalogue`.
- **Tests use a real database**, in a transaction that is rolled back.
