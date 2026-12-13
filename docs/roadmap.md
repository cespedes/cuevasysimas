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

- **The club is one organization among others and is not special.** Nothing in the code names it:
  it is an issuer like any other, and its places are granted to its group like the places of any
  other organization are to theirs. Moderating is for the site's own moderators and for the issuers
  that are marked trusted.
- **Other organizations and clubs can do what the club does**: be a client (an issuer), keep their
  own people, edit from their own application, and have groups and rules of their own.
- **The members of the Katiuskas keep editing from the intranet.** The site is another way in, for
  everybody, and the intranet does not stop being a client.
- **Maps**: the tiles of OpenStreetMap, the IGN and Esri, as in the intranet, chosen on the map.
- The site is built in two halves. **Documents**, the pages that anybody reads (the home page, a
  place, the legal pages, signing up and in), are made on the server: they are what search engines
  and the previews of a link read, and they work with no script. **The application**, what a
  person does once they are in (editing, systems, files, zones), is HTML, CSS and JS over the
  API, and it is meant to be the same code that the clients use, so that a place is edited the
  same way from the site as from the intranet, and so that it can be a PWA. No interactive page
  is added as a server template any more; the forms that exist go away as the application equals
  them. Go, PostgreSQL, HTML, CSS and JS, no build step and no dependency but the ones that
  cannot be left out (Leaflet, copied). How the application is shared with the intranet, step by
  step, is in `integration.md`.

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
   people of the site"). A registered person is a viewer that belongs to no group, which the rules
   call *registered*: they see the levels that are open to the registered (step 3). Still to do
   here: whoever comes from an organization may *enter with it*, its client sending them with a
   signed assertion that the site exchanges for a short session, so that nobody has two accounts.
3. **Editing in the site** (done, but for what is below). A registered person adds a place,
   changes it, adds and removes points, sees its **history** (who, when, a note, what changed),
   restores an earlier version and reports it. Every change is a revision that the database keeps
   whoever makes it (the clients' API too), nothing is deleted, two people editing at once are told
   rather than overwritten, and what a person may not see or change stays as it is. A person of the
   site is limited to 30 changes an hour and 10 places a day. Where it stands, and the defaults
   chosen, are in `architecture.md`, "Editing in the site": a place made in the site starts public,
   with where it is for the registered and editable by them. Photos and PDFs are attached from the
   page of the place and shown to the people who are signed in and may see where it is. Missing:
   systems, the visibility from the site, photos for anybody (that needs the GPS data of a photo
   stripped, which is not done: until then a photo is not more open than the location), thumbnails
   and the bytes of a file in the history. The moderators, made with the
   command `moderator`, have a page to read and close the reports, see the latest changes, undo
   what somebody did across many places and suspend an account (`architecture.md`, "Moderation").
   Still to do there: moderators that a person can propose and the others confirm, blocking by
   phone or Telegram account (a suspended person could register again with other ones), and a
   way for the person to appeal.
4. **Groups, organizations and permissions** (done, but for what is below). The club is one
   organization among others and nothing in the code names it. A person has principals named with
   their issuer (themselves, their organization, each group, each role), so two organizations that
   call a group the same do not mix; a place is *granted* to principals at a level (`see`, `edit`,
   `manage`) and has three levels of visibility (`private`, `registered`, `public`) and who edits
   it; the places and the people of an organization are its own, and a **trusted** issuer (one that
   looks after the catalogue, a setting of the issuer) has moderators, its admins and board members.
   Every route that is about a place asks the place. See `contract.md`, "Who may do what". Still to
   do: a page in the site for whoever manages a place to say who it is granted to (today it is the
   API, which the intranet calls); groups made in the catalogue itself, with members that somebody
   manages, for the people who registered in the site.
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
(`issuer register`), the intranet forwarding its members' requests with signed assertions,
and the schema dropped from the intranet's database. Until then this repository is tried next to
the intranet with a copy of the real data.

The data is loaded **between the migrations**, because it comes with the audiences of the
intranet's time (`club`, and no grants): migrate the new database to the baseline (`goose up-to 1`),
load the dump, and then `goose up`, which gives the places their first revision, renames `club` to
`private`, gives every place the grants that the club had by code and marks the intranet's issuer
as trusted (`issuer register -untrusted` takes it away). The intranet only has to
change its dialog for how open a place is when it starts forwarding (`private` instead of `club`,
which is still read, and `registered` and who edits are new); its people are the issuer
`katiuskas-intranet` with the group `katiuskas`, which is what the grants say.

## Smaller things

- **Systems, files and points apart from the place** are not in the public routes or pages yet: they
  need their own redaction before they can be opened, one by one.
- **A checklist in testing**, with a copy of the real data, of what an anonymous reader can and
  cannot get, including the sources other than the page: the API, the sitemap, the files by id.
- The documentation of the OpenStreetMap integration (`osm-integration.md`) revised for the
  project, and other clients of the catalogue.
