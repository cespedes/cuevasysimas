# The contract with the clients

A client of the catalogue is a system that has people of its own (the intranet of the Club de
Espeleología Katiuskas is the first) and wants them to read and change the catalogue. The catalogue
knows nothing of the client's people but what the client says of them in each request.

## Registering a client

A client is an **issuer**: a name (`katiuskas-intranet`), a service account that is shown as its
own, and an Ed25519 public key. It makes its own key pair (`issuer keygen` does, for whoever has no
better tool), keeps the private key and gives the catalogue the public one:

```sh
issuer register -issuer katiuskas-intranet -name "Club Katiuskas intranet" -public-key <base64> [-trusted]
```

Registering again with another key changes it; the catalogue takes the change up within a minute. An
issuer with no key cannot vouch for anybody. The name of an issuer is letters, digits, dots, dashes
and underscores, because it goes in the names of the principals below.

An issuer is **trusted** only if it is one of those that look after the catalogue with the project;
`-trusted` says so and `-untrusted` takes it away, and nothing else is told by asking. None is by
default: the intranet of the first club is a client like any other, and the catalogue is the same
for all of them. What being trusted means is below, in "Who may do what".

## The assertion

Every request that needs to know who is acting carries `Authorization: Bearer <assertion>`. The
client makes the assertion **for each request** (or for a few seconds' worth of them) from what it
knows of the person who is asking; the catalogue checks it with the public key of the issuer it
names, and calls nobody.

```
v1.<payload>.<signature>
```

The payload is JSON, the signature is that of the bytes `v1.<payload>` made with the private key of
the issuer, and both are base64url with no padding.

| Claim | Meaning |
|---|---|
| `iss` | the issuer: the name the client was registered with |
| `sub` | who the person is for the client: opaque, and the same for the same person every time. It is never the person's name or e-mail, and the catalogue never reads anything from it |
| `name` | how the client calls the person: what is shown as the author of a change. The catalogue keeps the last one it was given |
| `groups` | the groups the person belongs to, by the client's own names (the catalogue adds the issuer where it compares them) |
| `roles` | what they are in them. Only `admin` and `board` mean anything to the catalogue, and only for a trusted issuer (moderators) and for the places that the client's people made |
| `iat`, `exp` | when it was made and when it stops holding, in seconds of Unix time. At most ten minutes apart; the clocks may differ by thirty seconds |

A person who registered in the site has no assertion: their browser carries the cookie of their
session, which the routes of the places, of `/me` and the reading of the reference data accept (and
nothing else; see `api.md`). An assertion that says it comes from the catalogue's own issuer is
refused, and an assertion about somebody in no group is never taken for a person of the site.

An assertion that is malformed, signed with another key, expired, or about nobody (no `iss`, `sub`
or `name`) is `401 unauthorized`. One about a person in no group is `403 forbidden` on the routes
for clients: the catalogue's API has nothing to say to them.

A client makes its assertions with a few lines of the standard library (`crypto/ed25519`); the same
lines are in `internal/assertion` (`Sign`), and are copied, not shared.

## Who may do what

The whole of it, with a table of what each kind of person may do with each element, is in
[`permissions.md`](permissions.md); this section is what a client has to know of it.

The catalogue knows no club, no organization and no group by name: a person is what the assertion
says, and each place says to whom it is open.

- **Principals.** The assertion gives a person principals, which are named with the issuer so that
  two organizations that call a group the same do not mix: `person:<issuer>:<subject>` (themselves),
  `org:<issuer>` (everybody the issuer vouches for), `group:<issuer>/<group>` for each group they
  belong to and `role:<issuer>/<role>` for each role they hold.
- **Grants.** A place is granted to principals, each at a level: `see` (every part of the place),
  `edit` (also change it) or `manage` (also change how open it is and who it is granted to, and
  delete it). A place made through the API is granted, to edit, to the groups of whoever makes it
  and, to manage, to the person who makes it and to the roles `admin` and `board` of their issuer;
  whoever manages a place changes the grants (`PUT /places/{id}/settings/grants`). So an
  organization sees and edits its own places and not the others'.
- **Levels.** Besides the grants, a place has three levels of visibility (the place, where it is,
  what is said of it) that are `private`, `registered` (anybody with an account) or `public`, and
  says whether any registered person may edit it.
- **Moderators.** A person of a **trusted** issuer who holds the role `admin` or `board` moderates:
  they see, change and manage every place, and (admins) manage the reference data and the zones. The
  same roles of an issuer that is not trusted are theirs only. The rest of the API is open to any
  person in a group, each place answering for itself (a place that a person may not see is a 404,
  one they see and may not change a 403).
- **Systems.** A system gathers cavities, so it follows them: a person sees the cavities of it that
  they may see (a system with none of them is not there for them) and changes it, its files and its
  cavities only if they may edit every one of its cavities. A cavity joins a system only if its
  person may edit it and the system. Anybody may create a system; deleting one is for admin and
  board, as for a person of a client. The moderators of the site also manage the reference data and
  the zones, as the admins of the clients do. **OpenStreetMap** is open to them: they read the
  mirror and link a place to an element where they may edit the place, like any other change of it.
- **People of the site** are vouched for by the catalogue itself, as the issuer `cuevasysimas`, with
  no group: they are *registered*. Besides the places, they have three more things, each with its
  rule: **(1) Zones.** They read the tree and add a zone below another where it is missing, as a
  person in a group does, except a country and anything in Spain (those are an admin's), and at most
  10 a day. **(2) Systems.** They read the systems (the list, and one with its files), with only the
  systems and the cavities that they may know exist, and put a cavity in a system by editing the
  cavity (its `system_id`): it takes only if they may edit the cavity and every cavity of the
  system, which is the rule of everybody. Creating and changing systems, and the files of a system,
  are open to them as to anybody. **(3) How open a place is.** Whoever manages a place changes it,
  with the rules of everybody; a place that a person of the site makes is granted to them, to
  manage, so they and the moderators manage it; the grants (who a place is granted to) are changed
  by whoever manages the place.

## What the catalogue does with a person

The first time a person **changes** something (never when they only read) the catalogue makes an
account for them, linked to the identity `(iss, sub)`, and shows its name wherever they are the
author. If the client later calls them something else, the name follows from their next change. The
catalogue never deletes an account that made something.

## What a client keeps, and asks

- **The ids of the places it uses**, and nothing else of them. It asks the names, what each is and
  where it is with `GET /places/refs?ids=1,2,3`: a place that the person may not know exists is not
  in the answer.
- **References.** When the client uses a place (the intranet: an activity went there) it says `PUT
  /places/{id}/references/{key}`, with a key of its own that tells this use from its others
  (`activity:123`), and `DELETE` of the same when it stops. The catalogue does not delete a place
  that any client uses (`409 place_in_use`). A reference is idempotent and belongs to its issuer.
- **What the catalogue cannot know**, the client adds: how many activities went to each place, for
  one.

## What the catalogue never does

It never calls a client, never keeps a session **for the people of a client**, never asks a client
whether a person exists, and has no table of the client's people. A client can stop being one by
deleting its key: from then on its assertions are refused and what it made stays.

The people who register in the site itself are another matter: the catalogue is their issuer
(`cuevasysimas`, with no key, so nobody can sign for it) and it does keep their sessions, in the
cookie of the site, with the data that the registration asks (`architecture.md`, "The people of the
site"). They are the group `registered`. A client that wants its people to come in through the
site's own pages as themselves does not need accounts there: it is an issuer, and its people are
the ones it vouches for.

## Routes

The routes are in [`api.md`](api.md) and `openapi/openapi.yaml`. A client uses the API under
`/api/v1` (`/places`, `/systems`, `/areas`, `/osm`, `/places/refs`, the references); everybody uses
the public routes (`/api/v1/public`) and the pages of the site.
