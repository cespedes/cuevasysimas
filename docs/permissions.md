# Who may do what

This is the one place that says how permissions work: the kinds of people, what a place says about
who may see and change it, what it means to *manage* a place, and what each kind of person may do
with each element of the catalogue. The routes are in [`api.md`](api.md), the way a client says who
is asking is in [`contract.md`](contract.md), and the code that decides is `internal/access`
(`Rules.Allows`), `internal/places/visibility.go` (`RulesOf`) and the gates of `internal/auth`.

The catalogue answers two questions every time, and nothing else:

1. **Who is asking?** One of the kinds of people below, from the assertion of a client or from the
   cookie of the site.
2. **What does the thing say?** Each place (and each system) says who may see each of its parts,
   who may change them and who manages it. A route never decides that by itself.

What no rule allows is denied. A place that a person may not know exists is `404 not_found`; one
that they know and may not change is `403 forbidden`.

## 1. The kinds of people

| Kind | Who they are | How they sign in |
|---|---|---|
| **Anonymous** | Anybody who has not signed in | Nothing; only the public routes and pages |
| **Registered** | A person who registered in the site itself; they belong to no group | The cookie of the site session |
| **Member** | A person whom a client (an *issuer*, such as the intranet of a club) vouches for, in at least one group | A signed assertion (`Authorization: Bearer`) |
| **Moderator** | A member of a *trusted* issuer who holds the role `admin` or `board` | The same assertion |
| **Moderator of the site** | A registered person whom the moderators made a moderator; it is `admin` of the issuer `cuevasysimas`, in no group | The cookie |

Things to know about them:

- **A level that says `registered`** is for everybody who is signed in, members and moderators
  included. When this document says *the registered* as a kind, it means the people of the site,
  who are in no group.
- **A client** is an issuer, not a person. It may be *trusted* (it looks after the catalogue with
  the project) or not; trust is set when it is registered and by nothing else. Its people are
  vouched for by it: the catalogue has no table of them and reads nothing from their subject.
- **`admin` and `board`** are the only roles the catalogue reads, and only for a trusted issuer
  (they make a *moderator*) and for the places that the client's own people made (they *manage*
  them, see section 3). Any other role means nothing to the catalogue.
- A person who comes with an assertion but is in no group is nobody for the API of the clients
  (`403 forbidden`); an assertion that says it comes from the catalogue's own issuer is refused.
- A request with the cookie that changes something has to come from the site itself (its `Origin`).
- A moderator may **suspend** a person of the site, who then cannot sign in or act; a moderator
  cannot be suspended, the role has to be taken away first.

### Principals

A person is known by *principals*, which an issuer gives them and which carry the issuer's name, so
that two organizations that call a group the same do not mix:

| Principal | Means |
|---|---|
| `person:<issuer>:<subject>` | The person themselves |
| `org:<issuer>` | Everybody the issuer vouches for |
| `group:<issuer>/<group>` | Each group they belong to |
| `role:<issuer>/<role>` | Each role they hold |

## 2. What a place says

A place has **parts**, each of which may be more or less open than the rest:

| Part | What it is | Open by |
|---|---|---|
| `place` | That it exists: name, type, state, zone | the *place* level |
| `measures` | Depth, horizontal length, geology | the *place* level |
| `coordinates` | The main coordinate (the one that must not leak) | the *location* level |
| `points` | The other points (parking, approach, access) | the *location* level |
| `access` | How to get there | the *location* level |
| `sheet` | Description and technical sheet | the *content* level |
| `files` | Photos and documents; never more open than the coordinates | the *content* level |
| `authors` | Who made and changed it, and when | those granted, and moderators |

Each of the three levels (`place`, `location`, `content`) is `private`, `registered` or `public`.
Besides them a place has:

- **`edit`**: `private` or `registered`. With `registered`, anybody who is signed in may change
  every part but `authors`. With `private`, only who is granted may.
- **`protected`**: locks the place closed (bats, archaeology, private land…): nothing of it may be
  open to anybody but those it is granted to. The levels also keep an order: the location and the
  content cannot be more open than the place.
- **Grants**: the principals it is granted to, each at a level:

  | Level | May |
  |---|---|
  | `see` | See every part, whatever the levels say |
  | `edit` | Also change every part (but `authors`) |
  | `manage` | Also manage the place (see section 3) |

- **Moderators** see, change and manage every place, whatever it says.

Seeing is needed to change: a person cannot change what they cannot see.

### What a place starts with

| Made by | Starts as |
|---|---|
| A person of a client | Everything `private`; granted to **edit** to each group of the person, and to **manage** to the person and to the roles `admin` and `board` of their issuer. An organization sees and edits its own places and not the others' |
| A registered person | Open as the site opens it: the place and the content `public`, the location `registered`, `edit` `registered`; granted to **the person**, to manage |

## 3. Managing a place

**To manage a place** is to do what concerns the place as a whole and who may do what to it. Who
manages a place is whoever has a `manage` grant on it, and the moderators. In practice:

- **whoever made the place**: it is granted to them, to manage, when it is made (a grant to the
  person, not to their groups, so it stays with them), and to nobody else by that;
- a client's own `admin` and `board`, for the places that client's people made;
- the moderators, for every place;
- anybody else to whom the grants of the place say `manage`.

Whoever manages a place can take the grant of its maker away, as any other.

Managing allows:

| Action | Route |
|---|---|
| Change how open the place is (the three levels, `edit`, `protected`) | `PUT /places/{id}/settings/visibility` |
| Read and change who it is granted to | `GET`/`PUT /places/{id}/settings/grants` |
| Delete it, with its points, history and files (not while a client uses it: `409 place_in_use`) | `DELETE /places/{id}` |
| Remove any file attached to it, not only their own | `DELETE /places/{id}/files/{fileId}` |

`GET /places/{id}` says `manageable` when the person manages the place, which is what an
application uses to show the panel of how open it is and the button to delete it. In the site,
whoever manages a place finds «Borrar el lugar» on its page: it leads to a page that asks to be
sure (`/lugares/{slug}/borrar`) and deletes with a form, with no script. The application has the
same button on the page of the place and at the end of the form that edits it.

The permissions are a page of the application, `/app/lugares/{id}/permisos`, offered as
«Permisos» to whoever manages the place (and refused to everybody else). It has the panel of how
open the place is (the levels and `protected`) and the list of who it is granted to: each grant
shows what it is for (a group, a role or a whole organization; the person who made the place is
there as a person) and its level, which can be changed, and can be removed. A grant for a group, a
role or an organization is added by naming the client that vouches for it, as in `GET /me`'s
`issuer`, and what it can do.

## 4. What each kind may do with each element

A dash means no. The signed-in kinds differ in what the places say about them, not in the routes
they may call, except where a row says so.

### Places

| | Anonymous | Registered | Member | Moderator |
|---|---|---|---|---|
| List, read (`GET /places`, `/places/{id}`) | only the public routes: what is `public` | what is open to the registered | what is open to them, or granted to their groups | all |
| Create (`POST /places`) | — | yes, with limits | yes | yes |
| Change (`PUT`, `PATCH`) | — | where `edit` is `registered` | where granted `edit` or `manage`, or `edit` is `registered` | all |
| History (`GET …/history`) | — | where they may see the place | likewise | all |
| Restore a revision (`POST …/revert`) | — | where they may change it | likewise | all |
| Report a problem (`POST …/reports`) | — | where they may see the place | likewise | all |
| Link to OpenStreetMap, review its changes | — | where they may change it | likewise | all |
| Open it more or less, grants | — | their own places, or if granted `manage` | their own places, or if granted `manage` (the `admin` and `board` of the client) | all |
| Delete | — | their own places, or if granted `manage` | their own places, or if they manage it | all |

### Points and files of a place

| | Registered | Member | Moderator |
|---|---|---|---|
| Read points | where the location level lets them | likewise, or granted | all |
| Add, change, remove a point | where they may change `points` | likewise | all |
| Read the files | where they may see `files` | likewise | all |
| Attach a file | where they may change `files`; images and PDFs only, 20 a day | likewise; any file, 10 MiB at most | all |
| Remove a file | their own | their own, or any if they manage the place | all |

### Systems

A system gathers cavities and has no rules of its own: it follows them.

| | Registered | Member | Moderator |
|---|---|---|---|
| List and read | the systems and the cavities they may know exist; a system with none of them is not there | likewise | all |
| Create | yes | yes | yes |
| Change, set its cavities, attach files | only if they may change **every** one of its cavities | likewise | yes |
| Put a cavity in one (the cavity's `system_id`) | only if they may change the cavity and every cavity of the system | likewise | yes |
| Delete | — | only with the role `admin` or `board` | yes |

### Zones

| | Registered | Member | Admin of a trusted client, or moderator |
|---|---|---|---|
| Read the tree, search, look a place up (`/areas/geocode`, `/areas/locate`) | yes | yes | yes |
| Add a zone below another | yes, 10 a day; **not** a country, **nothing in Spain** | yes, but not a country or in Spain | yes, anywhere |
| Rename, move or delete one (`PUT`, `DELETE /areas/{id}`) | — | — | yes |
| Merge two (`POST /areas/{id}/merge`) | — | — | admins of trusted clients only |

### Reference data (types, subtypes, geologies)

| | Registered | Member | Admin of a trusted client, or moderator |
|---|---|---|---|
| Read | yes | yes | yes |
| Add, rename, delete | — | — | yes |

### OpenStreetMap

Everybody who is signed in reads the mirror of OpenStreetMap (`/osm/…`) and, where they may change
a place, links it to an element, unlinks it or marks its changes as reviewed. Visitors who are not
signed in do not.

### Moderation

Only moderators (`me.moderator`: `admin` or `board` of a trusted issuer, the moderators of the site
among them) use `/moderation/…`: read and close the reports, read the changes, see the profile of a
person, suspend or reinstate people of the site, and undo what a person changed (up to a limit back
in time). Anybody else, even in a group, gets `403 forbidden`.

### What belongs to a client, not to a person

| What | Who |
|---|---|
| `GET /places/refs?ids=…`: the names of the places a client uses | members (a client) only |
| `PUT`/`DELETE /places/{id}/references/{key}`: that a client uses a place | members (a client) only; a reference belongs to its issuer |

A place with a reference cannot be deleted. Registered people never reach these routes.

### Public routes

`GET /public/places` and `/public/places/{id}` need no sign-in: they give only what each place
leaves `public`, rate-limited by address. A visitor who is signed in gets, from the same route,
what they may see. The public pages of the site are built from the same rules.

## 5. The limits of the registered

Anybody may register, so what a registered person does is limited, and `GET /me` says the numbers
(`limits`). Members, who come with the word of a client, have none of these.

| Limit | Value | Error |
|---|---|---|
| Changes of places | 30 an hour | `429 too_many_changes` |
| Places created | 10 a day | `429 too_many_changes` |
| Reports sent | 10 a day | `429 too_many_reports` |
| Files attached | 20 a day, images and PDFs only | `429 too_many_uploads`, `400 file_type_not_allowed` |
| Zones added | 10 a day | `429 too_many_zones` |
| Points in a place | 30 | `400 too_many_points` |
| Text in a field | 30,000 characters | `400 text_too_long` |

## 6. Where it is decided

| What | Where |
|---|---|
| The kinds of people, principals, moderators | `internal/access` (`Viewer`, `Kind`, `Moderator`) |
| What a place says: levels, grants, who manages | `internal/places/visibility.go` (`RulesOf`, `CreatorGrants`) |
| Whether a request may touch a place or a system | `Handler.guard`, `Handler.guardSystem` in `internal/places` |
| Who may call a route at all | The gates of `internal/auth`: `Protect` (members), `ProtectPeople` (people of the site and members), `ProtectTrusted` (admins of trusted clients), `ProtectTrustedOrModerators` (also moderators of the site) |
| That no route is left without its gate | `TestEveryRouteHasItsGate` in `internal/places/access_test.go` |
| What the application shows | `GET /me` (`can`, `limits`), and `manageable` and `editable` in `GET /places/{id}` |

An application shows only what works by asking `GET /me` and those fields; the answer to whether
something is allowed is always the server's, never the frontend's.
