# Architecture

The catalogue is one Go server and one PostgreSQL database. It has three faces:

```
 clients (the intranet of the club…)         everybody
   │  Authorization: Bearer <signed assertion>    │
   ▼                                              ▼
 /api/v1/places, /systems, /areas, /osm     /api/v1/public/*   and the pages:  /  /lugares/{name}-{id}
   │  who may see or change what             │   what a visitor may know, nothing else
   ▼                                         ▼
 internal/places  ──  internal/access  ──  internal/publicplaces, internal/publicsite
   │
   ▼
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
  (`publicplaces.Filter`), the same in the pages and in the API.

## The people of the site

Anybody can register in the site (`internal/people`, `internal/registrationbot`, `internal/mailer`
and the pages of `internal/publicsite`) when the registration bot is configured; whether *new*
people may register is a setting (`REGISTRATION_OPEN`), so the site can be built, tried and opened
afterwards. There are no passwords:

1. The person gives a **name** (the one shown as the author of what they add), an **email** and a
   **phone**, which is mandatory. The site does not say whether either already has an account.
2. The page that follows links to the project's Telegram bot (its own, not the one of the
   notices) with a token. The person opens it and shares **their own contact**. The bot accepts it
   only if the contact is the sender's (the user of the contact is the user who wrote) and its phone
   is the one that was typed.
3. Then an **email** goes out with a link; opening it shows a button, and pressing it makes the
   account (an account of the catalogue, with an identity of the issuer `cuevasysimas`) and the
   session. The link only shows the button because mail programs open links, and that must not use
   them up.
4. To **sign in**: the email, and a link, single use and 15 minutes, goes to it (and to Telegram).
   The answer is the same for an address that has no account.
5. A **session** is an opaque token in the cookie `cuevasysimas_session` (`HttpOnly`, `Secure`,
   `SameSite=Lax`), of which only the hash is kept. A page for a person is never kept by a shared
   cache. Every form is checked to come from the site (`Origin`), and the ones that cost an email
   have a limit per address.
6. **My account** shows what is kept, downloads it, and deletes it: email, phone and Telegram
   account go, and what the person made stays with no name.

The viewer of a signed-in person is an assertion like any other: issuer `cuevasysimas`, their
subject and name, and the group `registered`. The rules of visibility do not know that group yet,
so a registered person sees what anybody sees until permissions are generalized (`roadmap.md`).

## Principles

- **Closed by default.** Every place is for the club's group alone until somebody opens it, at a
  level of its own. A place that is closed does not exist for whoever may not see it: no data, no
  count, a 404.
- **The catalogue never asks the clients.** A person is proved by a signature that can be checked
  alone; it keeps no session and calls nobody. A client keeps the ids of what it uses and asks the
  names (`GET /places/refs`).
- **What is in use is not deleted.** A client says which places it uses (references) and the
  catalogue refuses to delete one that any client uses.
- **No foreign key is ever anything but `ON DELETE RESTRICT`** (but the zone of an element of the
  mirror, which is derived), and every table is in the schema `catalogue`.
- **Tests use a real database**, in a transaction that is rolled back.
