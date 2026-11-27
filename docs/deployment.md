# Deployment

The catalogue is one binary and one PostgreSQL database, on the machine that suits it (it need not
be the one of any client). It is built from this repository, reads its settings from the
environment, and is put behind a reverse proxy that does the HTTPS. This page uses
`/opt/cuevasysimas` and the service user `cuevasysimas`; the files it mentions are in `deploy/`.

## 1. PostgreSQL

A database and a role of its own, owner of it (so that the migrations can create the schema):

```sh
sudo -u postgres createuser cuevasysimas --pwprompt
sudo -u postgres createdb cuevasysimas --owner cuevasysimas
```

## 2. Building

```sh
make build      # bin/cuevasysimas, bin/issuer, bin/osmsync
```

or `docker build .` for the image of the server. Copy the binaries to `/opt/cuevasysimas/bin`.

## 3. Migrations and the first client

The schema is applied with [goose](https://github.com/pressly/goose), a tool that is installed
apart:

```sh
export DATABASE_URL='postgres://cuevasysimas:CHANGE-ME@127.0.0.1:5432/cuevasysimas?sslmode=disable'
make migrate-up
```

Nobody can change anything until a client is registered. The client makes its key pair, keeps the
private key and gives the public one (see `contract.md`):

```sh
bin/issuer keygen
bin/issuer register -issuer katiuskas-intranet -name "Club Katiuskas intranet" -public-key <base64>
```

The server takes up a changed key within a minute.

## 4. The service

`deploy/systemd/api.env.example` is the file of settings (`/opt/cuevasysimas/api.env`, readable only
by the service user) and `deploy/systemd/cuevasysimas.service` the unit:

| Variable | Meaning |
|---|---|
| `DATABASE_URL` | the connection (required) |
| `HTTP_ADDR` | where it listens, `:64711` by default; behind the proxy, `127.0.0.1:64711` |
| `PLACE_FILES_ROOT` | where the photos and documents of the places are written (back it up with the database) |
| `PUBLIC_SITE_URL` | the address of the public site, `https://cuevasysimas.es`; empty: no site |
| `PUBLIC_SITE_LEGAL_NAME`, `_ADDRESS`, `_EMAIL` | who answers for the site, for its legal pages; until the three are given the pages say it is pending and ask search engines to stay out |
| `NOMINATIM_URL` | the instance that proposes the zone of a coordinate; `off` turns it off |
| `TELEGRAM_BOT_TOKEN`, `TELEGRAM_LOG_CHAT_ID` | the project's own bot and channel, for notices of changes and errors; leave out to send nothing |

```sh
sudo systemctl enable --now cuevasysimas
```

The server shuts down in an orderly way on SIGTERM (it waits up to 25 seconds for what it is doing).

## 5. The reverse proxy

`deploy/Caddyfile.example`. Caddy looks after the HTTPS and may keep what the server marks as public
(`Cache-Control: public`); it must send the address of the visitor as `X-Forwarded-For`
(`reverse_proxy` does), which is what the limit of requests per address reads (120 a minute). The
site answers only the host of `PUBLIC_SITE_URL`. There are no scripts, no cookies and no maps of
anybody's tiles on its pages, so no consent notice is needed; that has to be said again if one of
them is added. The legal notice and the privacy policy are a standard template that assumes exactly
that, and have to be revised by whoever answers for the site, and again when registration opens.

## 6. The OpenStreetMap mirror

`deploy/systemd/cuevasysimas-osm-sync.service` and its timer load, once a week, the elements of
OpenStreetMap that matter into the mirror (`cmd/osmsync`; it needs `osmium-tool`). Its settings are
in `osm-sync.env.example`; see `osm-integration.md`.

## Pull-based deployment

`scripts/deploy.sh` updates **testing** and **production** from this repository, on the host of the
catalogue. Testing follows the tip of `main`; production follows the highest `MAJOR.MINOR.PATCH`
tag (with an optional `v`), and only if the tagged commit is in the history of `main`. To roll back,
tag a new, higher version. Nothing is pushed to the host: a systemd unit,
`cuevasysimas-deploy.service`, runs the script, started by a timer every 15 minutes and, if you set
up a webhook receiver, within seconds of a push. What the script prints is in
`journalctl -u cuevasysimas-deploy`.

The script never uses what a request says. It asks the repository by itself (`git ls-remote`,
read-only, to the fixed `REPO_URL`) what each environment should run and compares it with what it
last deployed (`STATE_DIR/<environment>/deployed`); if they are the same, a run is that one
question. Otherwise, for each environment that needs it, testing first, it:

1. checks the commit out of its own clone;
2. builds `cuevasysimas`, `issuer` and `osmsync` with Go (the toolchain is never downloaded: the
   installed one has to be at least what `go.mod` asks for), and goose, pinned and built once;
3. applies the migrations with goose, before touching what is installed, so a failed one leaves what
   runs untouched;
4. installs the binaries and `db/migrations/` and restarts the unit (the pages of the public site
   are inside the binary);
5. polls `/api/v1/health` until it answers and, if it does not, puts the previous binary back
   (migrations are forward-only and stay applied);
6. records what it deployed and runs `AFTER_DEPLOY`, if there is one.

A failure in one environment does not stop the other, and a commit that failed is not tried again
for 15 minutes (`RETRY_AFTER`; a new commit or `--force` tries at once). A request that arrives
while a run is going is remembered and makes it run once more, several making one.

The settings (`deploy/systemd/deploy.env.example`) say which environments exist: one is configured
when its `..._INSTALL_DIR` is set, so a host may have only production. Each environment has its own
install directory, `api.env`, database, port (`HTTP_ADDR`) and unit, as production's do in the steps
above; the units for testing are a copy of `cuevasysimas.service` with its own paths. A testing
catalogue is a separate database: it is **not** a copy of production's, so register the clients'
test keys there (`issuer register`) before pointing a testing intranet at it.

**Setting it up** (once, as root; the units of the servers exist already):

```sh
sudo mkdir -p /opt/cuevasysimas-deploy /var/lib/cuevasysimas-deploy/queue
sudo chown -R cuevasysimas:cuevasysimas /var/lib/cuevasysimas-deploy

# Root-owned copies, so that what the timer runs is not something the service user (or the code it
# builds) can change. Install them again when these files change.
sudo install -m 0755 scripts/deploy.sh /opt/cuevasysimas-deploy/
# deploy.sh sources the settings, so they and their directory are root's and the service user can
# only read them (it refuses them otherwise). They hold no secrets.
sudo install -m 0640 -g cuevasysimas deploy/systemd/deploy.env.example \
  /opt/cuevasysimas-deploy/deploy.env
sudo install -m 0644 deploy/systemd/cuevasysimas-deploy.service \
  deploy/systemd/cuevasysimas-deploy.timer deploy/systemd/cuevasysimas-deploy.path \
  /etc/systemd/system/
sudo systemctl daemon-reload
```

The service user needs `git`, Go and `curl` on the `PATH` of the unit (the example sets it), and
write access to each install directory (`bin/`, `db/`). The only privileged thing is restarting the
units, which a sudoers rule allows and nothing else (`sudo visudo -f
/etc/sudoers.d/cuevasysimas-deploy`):

```
cuevasysimas ALL=(root) NOPASSWD: /usr/bin/systemctl restart cuevasysimas.service, \
  /usr/bin/systemctl restart cuevasysimas-testing.service
```

Before starting the timer, say what each environment runs now, so the first run does not deploy
it again:

```sh
run() {
  sudo -u cuevasysimas /opt/cuevasysimas-deploy/deploy.sh \
    --config /opt/cuevasysimas-deploy/deploy.env "$@"
}
run --dry-run      # says what it would deploy to each environment
run --adopt        # "they already run that" (or name one: run --adopt production)
sudo systemctl enable --now cuevasysimas-deploy.timer cuevasysimas-deploy.path
```

`--adopt` records the repository's current answer as deployed: use it only if the environment really
runs that. If one runs something else, skip it for that one and let the first run deploy it.

**A webhook** is optional: with the timer alone an update arrives within 15 minutes. To make it
immediate, a receiver that verifies GitHub's signature and only creates the file
`/var/lib/cuevasysimas-deploy/queue/pending` (which `cuevasysimas-deploy.path` watches) is enough;
[pushhook](https://github.com/cespedes/pushhook) does exactly that with a line like `github
cespedes/cuevasysimas <secret> /usr/bin/touch /var/lib/cuevasysimas-deploy/queue/pending`. Its user
needs write access to the `queue` directory and nothing else. The request decides nothing: the
worst a forged one does is one `git ls-remote`.

Failures are not told by Telegram yet: look at the unit's journal, or add an `OnFailure=` unit.

## Backups

The database (`pg_dump`, which includes the accounts and the issuers) and `PLACE_FILES_ROOT`,
together. A file is created once and never rewritten, so a copy of the directory is consistent with
a dump taken after it.
