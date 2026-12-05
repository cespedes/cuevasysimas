# Roadmap

What is not done yet, with the order it is expected in. What the board of the club decided when the
catalogue was opened (the site, the domain, the first places, the legal notice, registration with a
phone verified through Telegram) is in the repository of the intranet it comes from
(`docs/roadmap.md`, "Decided by the board"); this page keeps what concerns this project.

## Where this is going

«Cuevas y simas» is a complete web site, not only a catalogue for search engines and for
integrators: a person goes in to read the details of one cave, to look for caves in an area, or to
add what they know, and a good part of the page is a map where the places are seen. It is open like
a wiki: in principle any registered person can see information and create and edit records. What
changes that is **permissions**, which restrict who sees or changes each thing: for a person, for a
group of people or for an organization.

Decided:

- **The club is one group among others and is not special.** Nothing in the code or the rules may
  name it as the only one. Today it is the only one (`access.ClubGroup`, the audience `club`, a
  visibility that is `club` or `public`): that is a starting point to be generalized, not a rule.
- **Other organizations and clubs can do what the club does**: be a client (an issuer), keep their
  own people, edit from their own application, and have groups and rules of their own.
- **The members of the Katiuskas keep editing from the intranet.** The site is another way in, for
  everybody, and the intranet does not stop being a client.
- **Maps**: the tiles of OpenStreetMap, the IGN and Esri, as in the intranet, chosen on the map.
- The site is built as it is: pages made on the server (what search engines read and what works
  with no script), a script that adds the map and, later, editing; Go, PostgreSQL, HTML, CSS and
  JS, no build step and no dependency but the ones that cannot be left out (Leaflet, copied).

## The way there

1. **A map on the home page** (done). The home page is the map with a list at its side that follows
   what is in view, a search by name, type or zone, and a link from each zone of a place to the
   places in it; a place page has a small map with its other points. The public API has the filters
   the map needs (`q`, `zone`, `bbox`). It is read-only and needs no account. With no script the
   pages still say everything. The pages that have a map run the site's own scripts and load tiles
   (the content policy lists the three providers); the privacy policy says that those providers see
   the address of whoever opens a map.
2. **Accounts and sign-in of people of the site** (done, but for entering with an organization). A
   person registers with a name, an email and a **mandatory phone**, proves the phone by sharing
   their own contact with a **Telegram bot of the project's own** (configurable:
   `REGISTRATION_BOT_*`) and the email with a link; signing in is a link, with no passwords and a
   sign-in that does not say whether an address is known; sessions are kept by the catalogue in a
   cookie; the account page shows, downloads and deletes what is kept; forms are checked against
   other sites and the ones that cost an email are limited per address. Whether new people may
   register is a setting (`REGISTRATION_OPEN`), so the site can be tried in testing and opened
   later; the privacy policy speaks of the accounts when there are any (`architecture.md`, "The
   people of the site"). A registered person is in the group `registered`, which no rule uses yet:
   they see what anybody sees until step 4. Still to do here: whoever comes from an organization may
   *enter with it*, its client sending them with a signed assertion that the site exchanges for a
   short session, so that nobody has two accounts.
3. **Editing in the site** (done, but for photos and files). A registered person adds a place,
   changes it, adds and removes points, sees its **history** (who, when, a note, what changed),
   restores an earlier version and reports it. Every change is a revision that the database keeps
   whoever makes it (the clients' API too), nothing is deleted, two people editing at once are told
   rather than overwritten, and what a person may not see or change stays as it is. A person of the
   site is limited to 30 changes an hour and 10 places a day. Where it stands, and the defaults
   chosen, are in `architecture.md`, "Editing in the site": a place made in the site starts public,
   with where it is for the registered and editable by them. Missing: photos and files (their bytes
   are not in the history), systems, the visibility from the site, and a page for whoever looks
   after the catalogue to read the reports and undo what somebody did across many places.
4. **Groups, organizations and permissions.** Done: three audiences (the club, the registered,
   anybody) for each level and for who edits. To do: the audience of a level, and who edits, can
   also be a group, an organization or a person (the table of rules already treats `Group(name)`
   as an audience, and the club is one group among others), and `admin` and `board` stop being the
   club's: who may change the visibility or delete is then a permission of its own. Open: see below.
5. **Working without a connection** in the field, where a cave has no coverage, as the intranet does
   (the pages and the places that were seen, and changes that wait to be sent). The intranet's
   service worker and outbox are the model.

## Open questions

- **Groups**: a group an organization asserts (its client says who belongs) and a group that is made
  in the catalogue (somebody manages its members) are different things. Both probably have to exist.
  A group named in an assertion must be namespaced by its issuer (`katiuskas-intranet/katiuskas`),
  because two organizations may call theirs the same; today the claim is a bare name.
- **Who may edit by default**: today any registered person may edit what is made in the site, with
  the history and the limits as the safeguard, and the club's places only the club. Whether a
  person with no history should have their first changes approved first, as a queue, and who answers
  for a place that an organization closed and somebody else wants to change, are still open.
  The defaults of a new place (`places.OpenVisibility`) are a decision to confirm.
- **What can be restricted** per place and per person: the three levels of visibility (the place,
  where it is, what is said of it) are the ones the club asked for; whether editing needs its own
  levels, and whether a restriction can be attached to a zone and not a single place.
- **The terms of the tile providers** for a public site with its own traffic: the tiles of
  OpenStreetMap ask for light use and have a policy for sites such as this one; the IGN's are free
  with their credit; Esri's imagery has its own terms. If traffic grows, the tiles may have to come
  from a provider with a plan or from a cache of our own.
- **Many places on the map**: the home page loads the list that the viewer may see and clusters it
  in the browser, which is right for thousands. Beyond that the map has to ask by box (`bbox` is
  already there) and have the server group them.
- **Names of people**: two people may have the same name, which is what is shown as the author of
  a change. Whether names must be unique among the registered, and how to tell apart one that
  impersonates somebody, depends on how editing (step 3) is shown.
- **Other ways to prove a phone** than Telegram, for people who do not have it, which the board left
  for later; and what to do with an account whose phone is lost (today: write to the project).
- **Who answers for the site** (`PUBLIC_SITE_LEGAL_*`) and who governs and moderates the project.
  The registration is not to be opened (`REGISTRATION_OPEN`) in production until that is given and
  the privacy policy has been read by whoever answers.

## The cutover from the intranet

The catalogue is born inside the intranet of the club and has to leave it once, without two sources
of truth: edition of places frozen for a short time, the data copied (`pg_dump --data-only
--schema=catalogue` and the directory of the place files), the issuer registered with its key
(`issuer register`), the intranet forwarding its members' requests with signed assertions, and the
schema dropped from the intranet's database. Until then this repository is tried next to the
intranet with a copy of the real data.

## Smaller things

- **Systems, files and points apart from the place** are not in the public routes or pages yet: they
  need their own redaction before they can be opened, one by one.
- **A checklist in testing**, with a copy of the real data, of what an anonymous reader can and
  cannot get, including the sources other than the page: the API, the sitemap, the files by id.
- The documentation of the OpenStreetMap integration (`osm-integration.md`) revised for the
  project, and other clients of the catalogue.
