# Deployment

The catalogue is one binary and one PostgreSQL database, on the machine that suits it (it need not
be the one of any client), behind a reverse proxy that does the HTTPS. This page takes a host from
nothing to **production** (`cuevasysimas.es`) and **testing** (`testing.cuevasysimas.es`) running,
updated from GitHub by `scripts/deploy.sh`. Run the commands as root (or with `sudo`), from a
checkout of this repository on the host, which is only used to copy files from `deploy/` and
`scripts/`; the host builds what it runs by itself.

Everything that differs between the two environments:

| | Production | Testing |
|---|---|---|
| Follows | the highest `MAJOR.MINOR.PATCH` tag | the tip of `main` |
| Directory | `/opt/cuevasysimas` | `/opt/cuevasysimas-testing` |
| Unit | `cuevasysimas.service` | `cuevasysimas-testing.service` |
| Settings | `/opt/cuevasysimas/api.env` | `/opt/cuevasysimas-testing/api.env` |
| Database | `cuevasysimas` | `cuevasysimas_testing` |
| Port (`HTTP_ADDR`) | `127.0.0.1:64711` | `127.0.0.1:64713` |
| Domain | `cuevasysimas.es` | `testing.cuevasysimas.es` |

They are two separate databases and nothing is copied from one to the other: testing has its own
data and its own registered clients. A host can have only one of them: skip what says the other.

## 1. The host

```sh
apt install git curl postgresql caddy        # and Go, at least what go.mod asks for, on the PATH
# osmium-tool too, only if the OpenStreetMap mirror will be loaded here (step 8)
useradd --system --no-create-home --shell /usr/sbin/nologin cuevasysimas
mkdir -p /opt/cuevasysimas/{bin,db,data} /opt/cuevasysimas-testing/{bin,db,data}
chown -R cuevasysimas:cuevasysimas /opt/cuevasysimas /opt/cuevasysimas-testing
```

(`cuevasysimas` is the service user and also the owner that the deployment script runs as: it
writes `bin/` and `db/` of each directory, and the server writes only `data/`.)

## 2. The databases

One role per database, owner of it (so that the migrations can create the schema):

```sh
sudo -u postgres createuser cuevasysimas --pwprompt
sudo -u postgres createdb cuevasysimas --owner cuevasysimas
sudo -u postgres createuser cuevasysimas_testing --pwprompt
sudo -u postgres createdb cuevasysimas_testing --owner cuevasysimas_testing
```

## 3. The settings of each server

```sh
install -m 0640 -o root -g cuevasysimas deploy/systemd/api.env.example \
  /opt/cuevasysimas/api.env
install -m 0640 -o root -g cuevasysimas deploy/systemd/api.env.testing.example \
  /opt/cuevasysimas-testing/api.env
```

Edit each one: at least the password in `DATABASE_URL`. A systemd `EnvironmentFile` has no shell
syntax and no quotes. The settings are:

| Variable | Meaning |
|---|---|
| `DATABASE_URL` | the connection (required) |
| `HTTP_ADDR` | where it listens, `:64711` by default; behind the proxy, `127.0.0.1:64711` |
| `PLACE_FILES_ROOT` | where the photos and documents of the places are written (back it up with the database) |
| `PUBLIC_SITE_URL` | the address of the public site, `https://cuevasysimas.es`; empty: no site |
| `PUBLIC_SITE_LEGAL_NAME`, `_ADDRESS`, `_EMAIL` | who answers for the site, for its legal pages; until the three are given the pages say it is pending and ask search engines to stay out |
| `NOMINATIM_URL` | the instance that proposes the zone of a coordinate; `off` turns it off |
| `TELEGRAM_BOT_TOKEN`, `TELEGRAM_LOG_CHAT_ID` | the project's own bot and channel, for notices of changes and errors; leave out to send nothing |
| `REGISTRATION_BOT_TOKEN`, `REGISTRATION_BOT_USERNAME` | the bot that proves phones (see "Accounts" below), and its name without the `@`. Both or neither; with both (and `PUBLIC_SITE_URL`) the site has accounts |
| `REGISTRATION_OPEN` | `true` lets new people register; the default, `false`, leaves sign-in for those who have an account and says registration is not open yet |
| `PHONE_DEFAULT_COUNTRY` | the calling code of a phone typed with no prefix, `34` (Spain) by default |
| `SMTP_HOST`, `SMTP_PORT`, `SMTP_USERNAME`, `SMTP_PASSWORD`, `SMTP_FROM` | the mail server for the links of the registration and of signing in (port 587 with STARTTLS, or 465); with no host the emails are written to the log |
| `TELEGRAM_API_URL` | another Bot API server than `https://api.telegram.org` (your own, or a fake to try the registration) |

## 4. The units of the servers

```sh
install -m 0644 deploy/systemd/cuevasysimas.service deploy/systemd/cuevasysimas-testing.service \
  /etc/systemd/system/
systemctl daemon-reload
```

They are not started yet: there is no binary. The server shuts down in an orderly way on SIGTERM (it
waits up to 25 seconds for what it is doing).

## 5. The deployment script

It builds, migrates, installs and starts each server (steps 2 to 4 of the explanation below), so
there is nothing to build or migrate by hand.

```sh
mkdir -p /opt/cuevasysimas-deploy /var/lib/cuevasysimas-deploy/queue /var/lib/cuevasysimas-deploy/notified
chown -R cuevasysimas:cuevasysimas /var/lib/cuevasysimas-deploy

# Root-owned copies, so that what the timer runs is not something the service user (or the code it
# builds) can change. Install them again when these files change.
install -m 0755 scripts/deploy.sh scripts/notify-failure.sh /opt/cuevasysimas-deploy/
# deploy.sh sources the settings, so they and their directory are root's and the service user can
# only read them (it refuses them otherwise). They hold no secrets. Check REPO_URL, the directories
# and the units; delete the lines of an environment that this host does not have.
install -m 0640 -g cuevasysimas deploy/systemd/deploy.env.example \
  /opt/cuevasysimas-deploy/deploy.env
install -m 0644 deploy/systemd/cuevasysimas-deploy.service \
  deploy/systemd/cuevasysimas-deploy.timer deploy/systemd/cuevasysimas-deploy.path \
  deploy/systemd/cuevasysimas-notify-failure@.service /etc/systemd/system/
systemctl daemon-reload
```

The only privileged thing the script does is restart the units. A sudoers rule allows exactly that
(`visudo -f /etc/sudoers.d/cuevasysimas-deploy`):

```
cuevasysimas ALL=(root) NOPASSWD: /usr/bin/systemctl restart cuevasysimas.service, \
  /usr/bin/systemctl restart cuevasysimas-testing.service
```

## 6. First deployment

```sh
run() {
  sudo -u cuevasysimas /opt/cuevasysimas-deploy/deploy.sh \
    --config /opt/cuevasysimas-deploy/deploy.env "$@"
}
run --dry-run       # says what it would deploy to each environment
run testing         # builds, migrates, installs and starts testing
```

Production follows a tag, and the repository has none until you make one:

```sh
git tag v0.1.0 && git push origin v0.1.0       # from your own checkout; the tagged commit must be in main
run production
```

(If an environment already runs exactly what the repository says, `run --adopt <environment>`
records that as deployed without deploying it.) Then make them start at boot and let the timer
look for updates every 15 minutes:

```sh
systemctl enable cuevasysimas cuevasysimas-testing
systemctl enable --now cuevasysimas-deploy.timer cuevasysimas-deploy.path
curl -s http://127.0.0.1:64711/api/v1/health        # {"status":"ok","database":"ok"}
curl -s http://127.0.0.1:64713/api/v1/health
```

## 7. The first client, and the reverse proxy

Nobody can change anything until a client is registered. (A client that brings the places it
already has loads them first: step 10.) The client (the intranet) makes its key
pair, keeps the private key and gives the public one (see `contract.md`). Register it in **each**
database, with the key that belongs to that environment's intranet:

```sh
sudo -u cuevasysimas /opt/cuevasysimas/bin/issuer keygen        # prints a public and a private key
sudo -u cuevasysimas env DATABASE_URL='<production url>' /opt/cuevasysimas/bin/issuer register \
  -issuer katiuskas-intranet -name "Club Katiuskas intranet" -public-key <public key>
# the same with the testing url and the testing intranet's key
```

The intranet of the club is registered like any other client: its people see and edit the places
that are theirs (the ones they make, or that are granted to them), read the reference data and use
the systems (as far as the places they link are theirs) and the OpenStreetMap mirror. `-trusted` is
for an issuer that looks after the catalogue with the project: its admins and board members moderate
(see all and manage all) and its admins manage the reference data. Nobody is trusted unless it is
said, and the people who look after the site are its moderators (step 8). The server takes up a
changed key, or a changed trust, within a minute. The intranet then gets
`CATALOGUE_URL=https://cuevasysimas.es` (testing: `https://testing.cuevasysimas.es`),
`CATALOGUE_ISSUER=katiuskas-intranet` and `CATALOGUE_PRIVATE_KEY=<private key>` in its own
settings.

Caddy looks after the HTTPS and may keep what the server marks as public (`Cache-Control: public`);
it must send the address of the visitor as `X-Forwarded-For` (`reverse_proxy` does), which is what
the limit of requests per address reads (120 a minute). Add the blocks of `deploy/Caddyfile.example`
(one per environment; the domain of each has to be its `PUBLIC_SITE_URL`, because the site answers
only its own host) to `/etc/caddy/Caddyfile` and `systemctl reload caddy`. DNS must point both names
at the host. Caddy sends every path to the server, which answers 404 to what it does not have, so a
page that the site gains needs nothing in the Caddyfile.

The pages have no cookies, and the only scripts that run are the site's own (the maps). The maps
load tiles from OpenStreetMap, the IGN and Esri, which therefore see the address of whoever opens
one: the privacy policy says so, and the content policy that the server sends lets those three
hosts through and nobody else (`tileHosts` in `internal/publicsite/site.go`; add a provider
there and in `static/js/shared/map-base.js`, and in the policy text; a test checks that the two
agree). The legal notice and the privacy policy are a standard template that has to be revised by
whoever answers for the site, and again when registration opens.

## 8. Accounts of the site (optional)

The site has accounts, with sign-in and registration, when the registration bot is configured. Until
then it is read only and has no «Entrar».

1. **A bot.** In Telegram, talk to `@BotFather`: `/newbot`, a name, and a username that ends in
   `bot`. It gives a token. It can be the bot of the notices (`TELEGRAM_BOT_TOKEN`: sending and
   listening do not get in each other's way), but not one that another program polls: a bot can be
   polled by one process only. In BotFather, `/setprivacy` does not matter (the bot is only written
   to in private), and `/setdescription` can say what it is for.
2. **Mail.** Fill `SMTP_*` (the links of the registration and of signing in go by email; without
   them they only reach the log, which is for trying it out). `SMTP_FROM` should be an address of the
   domain, with SPF and DKIM set up, or the links go to spam.
3. **The settings** of the table above in `api.env`: `REGISTRATION_BOT_TOKEN`,
   `REGISTRATION_BOT_USERNAME`, the `SMTP_*`, and `REGISTRATION_OPEN=false` for now. Restart.
4. **Try it**: with the registration closed `/entrar` works and `/registro` says it is not open.
   Set `REGISTRATION_OPEN=true` in testing, register with your own email and phone, and check the
   whole way (the bot, the email, the account page, signing out and in, deleting the account).
5. **Moderators.** Before opening the registration somebody has to be able to read the reports and
   stop whoever abuses the site. Make one or two people who registered (register them first, as
   anybody): `sudo -u cuevasysimas env DATABASE_URL='<url>' /opt/cuevasysimas/bin/moderator grant
   -email someone@example.org` (`revoke` takes it away, `list` says who they are). They see
   «Moderación» in the header of the site. A moderator sees every place and who made each change,
   so give it to few people who answer for it. In testing the database is a copy of production's:
   grant it again after each copy if it is needed there.
6. **Open it** in production when the legal data is complete and the privacy policy (which now
   speaks of the accounts) has been read by whoever answers for the site: `REGISTRATION_OPEN=true`
   and restart.

A phone can have one account, and so can a Telegram account and an email. The bot runs inside the
server, by long polling: it needs no address of its own, only to reach `api.telegram.org`.

## 9. The OpenStreetMap mirror (optional)

`deploy/systemd/cuevasysimas-osm-sync.service` and its timer load, once a week, the elements of
OpenStreetMap that matter into the mirror (`cmd/osmsync`; it needs `osmium-tool`). Its settings are
in `osm-sync.env.example`; see `osm-integration.md`. The timer runs it once a week. `osmsync` tries
a download again by itself when the network fails or the server is busy (four attempts, a minute,
five and fifteen minutes apart); a run that still fails is started again by systemd six hours later,
twice at most, and if the third also fails the unit stays failed and is told by Telegram (see
"Alerts when something fails").

Testing does not run its own timer and nothing is copied to it from production: put its
`DATABASE_URL` in `OSM_ALSO_DATABASE_URLS` of the same `osm-sync.env` and each run loads the same
extract into both databases (it is downloaded once). A copy of the tables would not do: the zone
of each element is an id of the zones of its own database, and the places of testing point at
elements by type and id. The first load of testing can be made at once with
`systemctl start cuevasysimas-osm-sync`, since an extract that is already loaded into the main
database is still loaded into one that does not have it yet.

```sh
install -m 0640 -o root -g cuevasysimas deploy/systemd/osm-sync.env.example \
  /opt/cuevasysimas/osm-sync.env                       # and edit DATABASE_URL
install -m 0644 deploy/systemd/cuevasysimas-osm-sync.service \
  deploy/systemd/cuevasysimas-osm-sync.timer /etc/systemd/system/
systemctl daemon-reload && systemctl enable --now cuevasysimas-osm-sync.timer
```

## 10. Loading the catalogue of an existing client

A client that already keeps its places in a `catalogue` schema of its own (the intranet of the
club does, up to its migration `00083`) moves them here once. The data comes with the audiences of
its time (`club`, no grants, no history), and the migrations after the baseline convert it: `00005`
renames `club` to `private`, grants every place to the groups and roles of the client's issuer
(`katiuskas-intranet`) and marks that issuer trusted, and the revision history starts with what
is loaded. The conversion only reaches the rows that exist when the migration runs, so the data is
loaded **between** the baseline and the rest: `goose up-to 1` applies the migrations up to version
1 and stops, and `goose up` then applies the others (2 and onwards) over the loaded data. Loading
it into a database that is already at the latest version fails on the audiences or leaves places
that nobody is granted.

Do it for one environment at a time, testing first. The database of the environment is **emptied**:
what it holds (accounts of the site, issuers, changes) is lost, so this is for a catalogue that has
nothing yet that has to be kept. The names below are the production ones; testing has the ones in
the table at the top.

1. **Freeze both sides.** In the client, stop the edition of places. Here, stop the unit and the
   units that would deploy while the database is half loaded:

   ```sh
   systemctl stop cuevasysimas-deploy.timer cuevasysimas-deploy.path cuevasysimas.service
   ```

2. **Take the data from the client**: the schema `catalogue` with no structure, and its place
   files. The client's database must have the schema of the baseline (the client's migration
   `00083` or later).

   ```sh
   pg_dump --data-only --schema=catalogue '<url of the client database>' > catalogue-data.sql
   rsync -a '<client files directory>/' /opt/cuevasysimas/data/place-files/
   chown -R cuevasysimas:cuevasysimas /opt/cuevasysimas/data/place-files
   ```

3. **Start the database again from the baseline**:

   ```sh
   sudo -u postgres dropdb cuevasysimas
   sudo -u postgres createdb cuevasysimas --owner cuevasysimas
   export GOOSE_DRIVER=postgres GOOSE_DBSTRING='<DATABASE_URL of this environment>'
   goose=/var/lib/cuevasysimas-deploy/bin/goose
   $goose -dir /opt/cuevasysimas/db/migrations up-to 1
   ```

4. **Load the data, and then the other migrations**:

   ```sh
   psql "$GOOSE_DBSTRING" -v ON_ERROR_STOP=1 --single-transaction -f catalogue-data.sql
   $goose -dir /opt/cuevasysimas/db/migrations up
   ```

5. **Give the client its key**, as in step 7. The issuer comes with the data and has no key until
   this; its name has to be the one the client's places are granted to (`katiuskas-intranet`). Say
   `-untrusted`: the migration has marked it trusted, and the intranet is a client like any other.

6. **Check, and start.**

   ```sh
   psql "$GOOSE_DBSTRING" -c "select count(*) from catalogue.places" \
     -c "select count(*) from catalogue.place_grants" \
     -c "select count(*) from catalogue.place_revisions" \
     -c "select issuer, trusted, public_key is not null as has_key from catalogue.issuers"
   systemctl start cuevasysimas.service
   systemctl start cuevasysimas-deploy.timer cuevasysimas-deploy.path
   curl -s http://127.0.0.1:64711/api/v1/health
   ```

   The counts of places have to be the client's, every place has its grants and a first revision,
   and the issuer is not trusted and has its key. Then the client points its settings at this
   environment (`CATALOGUE_URL`, `CATALOGUE_ISSUER`, `CATALOGUE_PRIVATE_KEY`, step 7), starts
   forwarding its people's requests, and tells this catalogue which places its activities use.

The client keeps its own copy of the data until it has checked that everything works: nothing in
the steps above changes it.

## How the deployment script works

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
2. builds `cuevasysimas`, `issuer`, `moderator` and `osmsync` with Go (the toolchain is never
   downloaded: the installed one has to be at least what `go.mod` asks for), and goose, pinned and
   built once;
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

**A webhook** is optional: with the timer alone an update arrives within 15 minutes. To make it
immediate, a receiver that verifies GitHub's signature and only creates the file
`/var/lib/cuevasysimas-deploy/queue/pending` (which `cuevasysimas-deploy.path` watches) is enough;
[pushhook](https://github.com/cespedes/pushhook) does exactly that with a line like `github
cespedes/cuevasysimas <secret> /usr/bin/touch /var/lib/cuevasysimas-deploy/queue/pending`. Its user
needs write access to the `queue` directory and nothing else. The request decides nothing: the
worst a forged one does is one `git ls-remote`.

## Alerts when something fails

The units that nobody would otherwise look at (the deployment and the load of the OpenStreetMap
mirror) name `cuevasysimas-notify-failure@%n.service` in `OnFailure=`, which runs
`scripts/notify-failure.sh`: it tells by Telegram, in the channel of production's `api.env`
(`TELEGRAM_BOT_TOKEN` and `TELEGRAM_LOG_CHAT_ID`), which unit failed, where, and the last lines of
its journal. A unit that keeps failing is told once every six hours (`NOTIFY_EVERY`), and the next
failure after a run that works is told at once (`ExecStartPost=` removes what the script remembers
in `/var/lib/cuevasysimas-deploy/notified`). For the journal to be in the message the service user
has to be in the `systemd-journal` group (`usermod -aG systemd-journal cuevasysimas`). With no bot
configured the script fails and says why in its own journal.

## Backups

The database (`pg_dump`, which includes the accounts and the issuers) and `PLACE_FILES_ROOT`,
together. A file is created once and never rewritten, so a copy of the directory is consistent with
a dump taken after it.
