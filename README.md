# Cuevas y simas

An open catalogue of caves, shafts, canyons and other underground places: where they are, what they
are and in what state. It is an independent project, with its own domain
(<https://cuevasysimas.es>), API, server and database. Written in Go and PostgreSQL, with HTML and
CSS and no JavaScript on its pages, and no dependency that is not indispensable.

The catalogue was born inside the intranet of the Club de Espeleología Katiuskas, which is its first
client: the members of the club edit the places there, and this project keeps them and shows to
everybody what each place's visibility allows. See [`docs/architecture.md`](docs/architecture.md)
for how it fits together, [`docs/contract.md`](docs/contract.md) for how a client talks to it and
[`docs/permissions.md`](docs/permissions.md) for who may do what.

- **A public site** that search engines can read and that works with no script: the home page is a
  map of the places with a search, a page for each place (with a small map), `sitemap.xml` and
  `robots.txt`. The scripts are the site's own, there is no cookie, and the tiles come from
  OpenStreetMap, the IGN and Esri. Places are written with latitude and longitude in decimal
  degrees; a converter page (`/conversor`) turns coordinates between decimal degrees, degrees and
  minutes, degrees, minutes and seconds, and UTM. Where it is going (an open, wiki-like site with
  accounts, editing and permissions for people, groups and organizations) is in
  [`docs/roadmap.md`](docs/roadmap.md).
- **Accounts for people of the site**, with no passwords: a name, an email and a phone proved with a
  Telegram bot of the project's own and a link; signing in with a link; an account page that
  downloads and deletes what is kept. Off until the registration bot is configured, and
  registration opens with a setting (`docs/deployment.md`, "Accounts of the site").
- **Editing for anybody who is signed in**, as a wiki: add a place, correct it, add points, photos
  and PDFs, see its history, restore an earlier version, report it. Every change is kept by the
  database, whoever makes it. What a place shows and who may edit it is a setting of the place:
  three audiences (the club, the registered, anybody), and the club is one group among others
  (`docs/architecture.md`, "Editing in the site"). Other organizations are clients like the club: a
  place is granted to people, groups and organizations (`docs/permissions.md`).
- **Moderation**: the people made moderators with the command `moderator` read and close the
  reports, see what people changed lately, undo what somebody did across many places and suspend
  an account (`docs/architecture.md`, "Moderation"), in pages and as routes of the API
  (`/api/v1/moderation`).
- **A public API** (`/api/v1/public`), read-only, that says only what a visitor may know.
- **An API for its clients** (`/api/v1/places`, `/systems`, `/areas`, `/osm`…), where a client
  proves who is acting with an assertion it signs (Ed25519), so that nothing is shared with it but a
  public key.
- **Visibility per place**: three levels (the place, its location, its content), each for a group or
  for anybody, and a lock for places that must never be public. A place that is closed does not
  exist for whoever may not see it.

## Quick start

```sh
docker compose up --build            # PostgreSQL and the server, at http://localhost:64721
export DATABASE_URL=postgres://cuevasysimas:cuevasysimas@localhost:64722/cuevasysimas?sslmode=disable
make migrate-up                      # goose, db/migrations/
go run ./cmd/issuer keygen           # a key pair for a client: keep the private key, register the public one
make register-issuer ISSUER=katiuskas-intranet NAME="Club Katiuskas intranet" KEY=<public key>
```

Tests run against a real PostgreSQL, never mocked:

```sh
docker exec <postgres container> psql -U cuevasysimas -d postgres -c "CREATE DATABASE cuevasysimas_test;"
export TEST_DATABASE_URL=postgres://cuevasysimas:cuevasysimas@localhost:64722/cuevasysimas_test?sslmode=disable
go test -race ./...
```

Without `TEST_DATABASE_URL` the tests that need a database skip. After adding a migration, drop and
recreate the test database. Before a commit: `go fmt`, `go build`, `go vet`, `go test -race`,
`staticcheck` and `govulncheck`. The scripts of the site that a client copies
(`internal/publicsite/static/js/shared`) and those of the application over the API
(`internal/publicsite/static/js/app`) have tests that run with Node:
`node --test internal/publicsite/jstest/*.test.mjs`.

## Layout

| Path | What it has |
|---|---|
| `cmd/cuevasysimas` | the server |
| `cmd/issuer` | registers a client and its public key; makes key pairs |
| `cmd/moderator` | gives and takes away the role of moderator of the site |
| `cmd/osmsync` | loads the OpenStreetMap elements that matter into the local mirror (weekly) |
| `internal/places`, `areas`, `osmmirror` | the catalogue: places, zones, the mirror of OpenStreetMap |
| `internal/access`, `accounts` | who may see what, and who acts (accounts, issuers, identities) |
| `internal/assertion`, `auth` | the signed assertions of the clients, and who is asking |
| `internal/publicplaces`, `publicsite` | the public API and the public pages |
| `db/migrations` | the schema (`catalogue`), with goose |
| `docs/` | architecture, contract, permissions, API, database, deployment, roadmap |

## Licence

MIT, see [`LICENSE`](LICENSE).
