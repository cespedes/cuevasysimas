package publicsite_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/cespedes/cuevasysimas/internal/accounts"
	"github.com/cespedes/cuevasysimas/internal/places"
	"github.com/cespedes/cuevasysimas/internal/publicsite"
	"github.com/cespedes/cuevasysimas/internal/testutil"
)

const (
	siteURL = "https://cuevasysimas.es"
	host    = "cuevasysimas.es"
)

var completeLegal = publicsite.Legal{Name: "Proyecto Cuevas y simas", Address: "Calle Falsa 1, Madrid", Email: "hola@cuevasysimas.es"}

type env struct {
	t       *testing.T
	tx      pgx.Tx
	service *places.Service
	by      int64
	typeID  int64
	subtype int64
	area    int64
}

func newEnv(t *testing.T) *env {
	t.Helper()
	tx := testutil.NewTx(t)
	storage, err := places.NewStorage(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	service := places.NewService(places.NewRepository(tx), storage, accounts.NewService(accounts.NewRepository(tx)))
	user := testutil.NewPerson(t)
	e := &env{t: t, tx: tx, service: service, by: testutil.CatalogueAccount(t, tx, user)}
	one := func(sql string) int64 {
		var id int64
		if err := tx.QueryRow(context.Background(), sql).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	e.typeID = one(`SELECT id FROM catalogue.place_types WHERE name = 'Cavidad'`)
	e.subtype = one(`SELECT id FROM catalogue.place_subtypes WHERE name = 'Cueva'`)
	e.area = one(`SELECT id FROM catalogue.areas WHERE name = 'Valdemanco' LIMIT 1`)
	return e
}

func vis(place, location, content places.Audience) places.Visibility {
	return places.Visibility{Place: place, Location: location, Content: content}
}

const club, public = places.AudiencePrivate, places.AudiencePublic

func (e *env) place(name string, v places.Visibility) places.Place {
	e.t.Helper()
	ctx := context.Background()
	lat, lon := 40.85, -3.65
	text := func(s string) *string { return &s }
	depth := 30
	p, err := e.service.CreatePlace(ctx, e.by, places.Input{
		TypeID: e.typeID, SubtypeID: &e.subtype, Name: name, AreaID: e.area, Lat: &lat, Lon: &lon, State: "permit_required",
		DepthM: &depth, Access: text("Por la pista de la derecha"),
		Description: text("Una cueva **estrecha**.\n\n- primera sala\n- segunda sala"), TechnicalSheet: text("P10, P20"),
		AltNames: []string{"La Boca"},
	})
	if err != nil {
		e.t.Fatal(err)
	}
	if _, err := e.service.SetVisibility(ctx, p.ID, e.by, v); err != nil {
		e.t.Fatal(err)
	}
	return p
}

func (e *env) site(legal publicsite.Legal, limit int) http.Handler {
	h, err := publicsite.NewHandler(e.service, siteURL, legal, limit, time.Minute)
	if err != nil {
		e.t.Fatal(err)
	}
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)
	return mux
}

func get(h http.Handler, hostName, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "http://"+hostName+path, nil)
	req.RemoteAddr = "192.0.2.1:1234"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestTheSiteAnswersOnlyItsOwnHost(t *testing.T) {
	e := newEnv(t)
	e.place("Cueva abierta", vis(public, club, club))
	h := e.site(completeLegal, 0)
	if rec := get(h, host, "/"); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Cueva abierta") {
		t.Fatalf("its own host: %d", rec.Code)
	}
	for _, other := range []string{"intranet.katiuskas.es", "localhost:64711", "evil.example"} {
		if rec := get(h, other, "/"); rec.Code != http.StatusNotFound {
			t.Errorf("host %s: %d, want 404", other, rec.Code)
		}
		if rec := get(h, other, "/sitemap.xml"); rec.Code != http.StatusNotFound {
			t.Errorf("host %s sitemap: %d, want 404", other, rec.Code)
		}
	}
}

// A site on another port, such as a local one, answers to its name whatever the port.
func TestASiteOnAPort(t *testing.T) {
	e := newEnv(t)
	h, err := publicsite.NewHandler(e.service, "http://localhost:64720", completeLegal, 0, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)
	if rec := get(mux, "localhost:64720", "/"); rec.Code != http.StatusOK {
		t.Errorf("the site on its port: %d", rec.Code)
	}
	if rec := get(mux, "other.example:64720", "/"); rec.Code != http.StatusNotFound {
		t.Errorf("another host on the same port: %d, want 404", rec.Code)
	}
}

func TestTheSiteIsOffWithoutAnAddressAndRefusesABadOne(t *testing.T) {
	e := newEnv(t)
	off, err := publicsite.NewHandler(e.service, "", completeLegal, 0, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	off.RegisterRoutes(mux)
	if rec := get(mux, host, "/"); rec.Code != http.StatusNotFound {
		t.Errorf("a site with no address answers nothing: %d", rec.Code)
	}
	for _, bad := range []string{"cuevasysimas.es", "ftp://cuevasysimas.es", "https://cuevasysimas.es/ruta", "https://"} {
		if _, err := publicsite.NewHandler(e.service, bad, completeLegal, 0, time.Minute); err == nil {
			t.Errorf("%q must be refused", bad)
		}
	}
}

// What a visitor sees is what the public routes say: a closed place is not in the list, the sitemap or the
// pages (it is the same page as one that is not there), and each part appears with its level.
func TestPagesShowOnlyWhatIsPublic(t *testing.T) {
	e := newEnv(t)
	closed := e.place("Cueva cerrada", vis(club, club, club))
	onlyPlace := e.place("Cueva a medias", vis(public, club, club))
	located := e.place("Cueva con localización", vis(public, public, club))
	open := e.place("Cueva abierta", vis(public, public, public))
	h := e.site(completeLegal, 0)
	path := func(p places.Place) string { return "/lugares/" + slugAndID(p) }

	home := get(h, host, "/").Body.String()
	for _, name := range []string{"Cueva a medias", "Cueva con localización", "Cueva abierta"} {
		if !strings.Contains(home, name) {
			t.Errorf("the home page must list %q", name)
		}
	}
	if strings.Contains(home, "Cueva cerrada") {
		t.Error("a closed place is not in the list")
	}
	sitemap := get(h, host, "/sitemap.xml").Body.String()
	if strings.Contains(sitemap, "cerrada") || !strings.Contains(sitemap, siteURL+path(open)) || !strings.Contains(sitemap, "<loc>"+siteURL+"/</loc>") {
		t.Errorf("the sitemap has the open places and not the closed one: %s", sitemap)
	}

	rec, missing := get(h, host, path(closed)), get(h, host, "/lugares/no-existe-987654")
	if rec.Code != http.StatusNotFound || missing.Code != http.StatusNotFound || rec.Body.String() != missing.Body.String() {
		t.Errorf("a closed place is the page of one that is not there: %d vs %d", rec.Code, missing.Code)
	}
	if strings.Contains(rec.Body.String(), "cerrada") {
		t.Error("the page of a closed place says nothing of it")
	}

	body := get(h, host, path(onlyPlace)).Body.String()
	for _, want := range []string{"Cueva a medias", "Hace falta permiso", "Valdemanco", "30 m", "La Boca"} {
		if !strings.Contains(body, want) {
			t.Errorf("the place itself must say %q", want)
		}
	}
	for _, not := range []string{"40.85", "openstreetmap.org/?mlat", "Por la pista", "estrecha", "P10"} {
		if strings.Contains(body, not) {
			t.Errorf("a place open only at the level of the place must not say %q", not)
		}
	}

	body = get(h, host, path(located)).Body.String()
	if !strings.Contains(body, "40.85000, -3.65000") || !strings.Contains(body, "https://www.openstreetmap.org/?mlat=40.85000&amp;mlon=-3.65000") || !strings.Contains(body, "Por la pista de la derecha") {
		t.Errorf("an open location has the coordinates, a link to OpenStreetMap and the way there: %s", body)
	}
	if strings.Contains(body, "estrecha") || strings.Contains(body, "P10") {
		t.Error("the content is closed")
	}

	body = get(h, host, path(open)).Body.String()
	if !strings.Contains(body, "<strong>estrecha</strong>") || !strings.Contains(body, "<li>primera sala</li>") || !strings.Contains(body, "P10, P20") {
		t.Errorf("an open content, formatted: %s", body)
	}
	for _, not := range []string{"created", "updated", "activity", "katiuskas", "visibility", "osm_"} {
		if strings.Contains(strings.ToLower(body), not) {
			t.Errorf("a page must not have %q", not)
		}
	}
	if bad := foreignScripts(body); bad != "" {
		t.Errorf("only the scripts of the site may run: %s", bad)
	}
}

// foreignScripts is the first <script> of a page that is inline or comes from anywhere but the site's own
// static directory, or "" if there is none.
func foreignScripts(body string) string {
	for rest := body; ; {
		i := strings.Index(rest, "<script")
		if i < 0 {
			return ""
		}
		rest = rest[i:]
		tag := rest[:strings.Index(rest, ">")+1]
		if !strings.Contains(tag, ` src="/static/`) {
			return tag
		}
		rest = rest[len(tag):]
	}
}

// slugAndID is how the site addresses a place: its name and, at the end, its number.
func slugAndID(p places.Place) string {
	return strings.TrimPrefix(placeAddress(p), "/lugares/")
}

func placeAddress(p places.Place) string {
	slug := strings.ToLower(p.Name)
	r := strings.NewReplacer(" ", "-", "ó", "o", "á", "a", "é", "e", "í", "i", "ú", "u", "ñ", "n")
	return "/lugares/" + r.Replace(slug) + "-" + itoa(p.ID)
}

func itoa(id int64) string {
	const digits = "0123456789"
	if id == 0 {
		return "0"
	}
	var b []byte
	for id > 0 {
		b = append([]byte{digits[id%10]}, b...)
		id /= 10
	}
	return string(b)
}

// The address says the name, but it is the number that finds the place: another spelling of the name goes,
// permanently, to the current one.
func TestAPlaceHasOneAddress(t *testing.T) {
	e := newEnv(t)
	p := e.place("Sima de la Peña", vis(public, club, club))
	h := e.site(completeLegal, 0)
	canonical := "/lugares/sima-de-la-pena-" + itoa(p.ID)
	if rec := get(h, host, canonical); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `<link rel="canonical" href="`+siteURL+canonical+`">`) {
		t.Fatalf("the canonical address: %d", rec.Code)
	}
	for _, other := range []string{"/lugares/" + itoa(p.ID), "/lugares/nombre-antiguo-" + itoa(p.ID), "/lugares/SIMA-de-la-pena-" + itoa(p.ID)} {
		rec := get(h, host, other)
		if rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != canonical {
			t.Errorf("%s: %d %q, want a permanent redirect to %s", other, rec.Code, rec.Header().Get("Location"), canonical)
		}
	}
	// The notice of what was just done goes along (the pages of the application link by number).
	if rec := get(h, host, "/lugares/"+itoa(p.ID)+"?aviso=guardado"); rec.Header().Get("Location") != canonical+"?aviso=guardado" {
		t.Errorf("the notice is lost: %q", rec.Header().Get("Location"))
	}
	for _, bad := range []string{"/lugares/sima", "/lugares/sima-0", "/lugares/sima-abc"} {
		if rec := get(h, host, bad); rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d, want 404", bad, rec.Code)
		}
	}
}

// A name that is HTML is text.
func TestWhatPeopleTypeIsEscaped(t *testing.T) {
	e := newEnv(t)
	p := e.place(`<script>alert("x")</script>`, vis(public, public, public))
	h := e.site(completeLegal, 0)
	for _, path := range []string{"/", "/lugares/script-alert-x-script-" + itoa(p.ID), "/?q=%3Cscript%3E"} {
		body := get(h, host, path).Body.String()
		if strings.Contains(body, "<script>") || strings.Contains(body, `alert("x")`) {
			t.Errorf("%s: markup got through", path)
		}
	}
}

func TestSearch(t *testing.T) {
	e := newEnv(t)
	e.place("Sima de la Peña", vis(public, club, club))
	e.place("Cueva del Agua", vis(public, club, club))
	h := e.site(completeLegal, 0)
	body := get(h, host, "/?q=pena").Body.String()
	if !strings.Contains(body, "Sima de la Peña") || strings.Contains(body, "Cueva del Agua") || !strings.Contains(body, "1 de 2 lugares") {
		t.Errorf("a search ignores accents and case and finds one: %s", body)
	}
	if !strings.Contains(body, `<meta name="robots" content="noindex">`) {
		t.Error("a search is not a page to index")
	}
	if body := get(h, host, "/?q=zzz").Body.String(); !strings.Contains(body, "No hay ningún lugar") {
		t.Errorf("nothing found: %s", body)
	}
	if body := get(h, host, "/").Body.String(); strings.Contains(body, `content="noindex"`) {
		t.Error("the home page is indexed once the legal data is complete")
	}
}

// Until somebody answers for the site, the pages say so and keep the search engines out.
func TestLegalDataPending(t *testing.T) {
	e := newEnv(t)
	e.place("Cueva abierta", vis(public, club, club))
	pending := e.site(publicsite.Legal{Name: "Proyecto"}, 0)
	home := get(pending, host, "/").Body.String()
	if !strings.Contains(home, `<meta name="robots" content="noindex">`) {
		t.Error("with the legal data incomplete the site asks the engines to stay out")
	}
	if robots := get(pending, host, "/robots.txt").Body.String(); !strings.Contains(robots, "Disallow: /\n") || strings.Contains(robots, "Sitemap") {
		t.Errorf("robots.txt: %q", robots)
	}
	if notice := get(pending, host, "/aviso-legal").Body.String(); !strings.Contains(notice, "pendientes de completar") {
		t.Errorf("the legal notice says it is pending: %s", notice)
	}

	done := e.site(completeLegal, 0)
	robots := get(done, host, "/robots.txt").Body.String()
	if !strings.Contains(robots, "Sitemap: "+siteURL+"/sitemap.xml") || !strings.Contains(robots, "Disallow: /api/") || strings.Contains(robots, "Disallow: /\n") {
		t.Errorf("robots.txt: %q", robots)
	}
	for path, want := range map[string]string{"/aviso-legal": "Calle Falsa 1, Madrid", "/privacidad": "hola@cuevasysimas.es"} {
		body := get(done, host, path).Body.String()
		if !strings.Contains(body, want) || strings.Contains(body, "pendientes de completar") || strings.Contains(body, `content="noindex"`) {
			t.Errorf("%s with the legal data: %s", path, body)
		}
	}
	if body := get(done, host, "/privacidad").Body.String(); !strings.Contains(body, "no usa cookies") {
		t.Error("the privacy policy says there are no cookies")
	}
}

func TestHeadersAndStylesheet(t *testing.T) {
	e := newEnv(t)
	e.place("Cueva abierta", vis(public, club, club))
	h := e.site(completeLegal, 0)
	rec := get(h, host, "/")
	for header, want := range map[string]string{
		"X-Content-Type-Options": "nosniff",
		"Referrer-Policy":        "strict-origin-when-cross-origin",
		"Cache-Control":          "public, max-age=60, stale-while-revalidate=300",
		"Content-Type":           "text/html; charset=utf-8",
	} {
		if got := rec.Header().Get(header); got != want {
			t.Errorf("%s: %q, want %q", header, got, want)
		}
	}
	csp := rec.Header().Get("Content-Security-Policy")
	// A page with a map runs the site's own scripts and loads tiles from the three providers, nothing else.
	for _, want := range []string{"default-src 'none'", "script-src 'self'", "connect-src 'self'", "https://tile.openstreetmap.org", "https://www.ign.es", "https://server.arcgisonline.com"} {
		if !strings.Contains(csp, want) {
			t.Errorf("the policy of a page with a map lacks %q: %q", want, csp)
		}
	}
	if strings.Contains(csp, "unsafe") || strings.Contains(csp, "*") {
		t.Errorf("the policy is too open: %q", csp)
	}
	// A page with no map runs nothing and loads nothing from elsewhere.
	plain := get(h, host, "/aviso-legal").Header().Get("Content-Security-Policy")
	if strings.Contains(plain, "script-src") || strings.Contains(plain, "https://") || strings.Contains(plain, "connect-src") {
		t.Errorf("a page with no map runs no script: %q", plain)
	}
	if !strings.Contains(rec.Body.String(), "<html lang=\"es\">") || !strings.Contains(rec.Body.String(), "OpenStreetMap") {
		t.Error("the page is in Spanish and credits OpenStreetMap")
	}
	if bad := foreignScripts(rec.Body.String()); bad != "" || strings.Contains(strings.ToLower(rec.Header().Get("Set-Cookie")), "=") {
		t.Errorf("no foreign script and no cookie: %q", bad)
	}
	css := get(h, host, "/static/site.css")
	if css.Code != http.StatusOK || !strings.HasPrefix(css.Header().Get("Content-Type"), "text/css") || !strings.Contains(css.Body.String(), "--accent") {
		t.Errorf("the stylesheet: %d %q", css.Code, css.Header().Get("Content-Type"))
	}
}

// What is embedded is served as it is, with its type, and nothing else is.
func TestStaticFiles(t *testing.T) {
	e := newEnv(t)
	h := e.site(completeLegal, 0)
	for path, kind := range map[string]string{
		"/static/js/site-map.js":                                        "javascript",
		"/static/js/shared/map-base.js":                                 "javascript",
		"/static/js/shared/coordinates.js":                              "javascript",
		"/static/js/shared/map-places.js":                               "javascript",
		"/static/js/converter.js":                                       "javascript",
		"/static/vendor/leaflet/leaflet.js":                             "javascript",
		"/static/vendor/leaflet/leaflet.css":                            "text/css",
		"/static/vendor/leaflet/images/marker-icon.png":                 "image/png",
		"/static/vendor/leaflet-markercluster/MarkerCluster.css":        "text/css",
		"/static/vendor/leaflet-markercluster/leaflet.markercluster.js": "javascript",
	} {
		rec := get(h, host, path)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), kind) || rec.Body.Len() == 0 {
			t.Errorf("%s: %d %q", path, rec.Code, rec.Header().Get("Content-Type"))
		}
		if rec.Header().Get("Cache-Control") != "public, max-age=3600" {
			t.Errorf("%s is kept an hour: %q", path, rec.Header().Get("Cache-Control"))
		}
	}
	for _, path := range []string{"/static/", "/static/js", "/static/js/", "/static/vendor", "/static/nothing.js", "/static/../templates/home.html", "/static/%2e%2e/templates/home.html", "/static/js/../../site.go"} {
		if rec := get(h, host, path); rec.Code == http.StatusOK {
			t.Errorf("%s must not be served: %d", path, rec.Code)
		}
	}
}

// The home page is the map, and says the places without it; a place has a small map of its own only where
// the viewer may know where it is.
func TestMaps(t *testing.T) {
	e := newEnv(t)
	located := e.place("Cueva con \"mapa\" <b>", vis(public, public, public))
	hidden := e.place("Cueva sin mapa", vis(public, club, club))
	h := e.site(completeLegal, 0)

	home := get(h, host, "/").Body.String()
	for _, want := range []string{`id="map"`, `id="home"`, "/static/js/site-map.js", "/static/vendor/leaflet/leaflet.js", "Cueva sin mapa", `id="results-fallback"`} {
		if !strings.Contains(home, want) {
			t.Errorf("the home page lacks %q", want)
		}
	}

	// The address of a place says its name, which here has characters that are slugged away: ask by number
	// and follow the redirect to the current one.
	moved := get(h, host, "/lugares/"+itoa(located.ID))
	page := get(h, host, moved.Header().Get("Location")).Body.String()
	if !strings.Contains(page, `id="place-map"`) || !strings.Contains(page, "data-map=") || !strings.Contains(page, "/static/js/site-map.js") {
		t.Fatalf("a place that is located has a map: %s", page)
	}
	// What the place says goes into the attribute escaped: it cannot close the attribute or the tag.
	attr := page[strings.Index(page, `data-map="`)+len(`data-map="`):]
	attr = attr[:strings.Index(attr, `"`)]
	if strings.Contains(page, "<b>") || strings.Contains(attr, "<") || !strings.Contains(attr, `\u003cb\u003e`) {
		t.Errorf("the name of the place is escaped in the page: %s", attr)
	}
	if !strings.Contains(page, "?zone=") {
		t.Error("each zone of a place leads to the places in it")
	}

	other := get(h, host, placeAddress(hidden)).Body.String()
	if strings.Contains(other, "place-map") || strings.Contains(other, "leaflet") || strings.Contains(other, "<script") {
		t.Errorf("a place whose location is closed has no map, and loads nothing: %s", other)
	}

	// A zone is a filter of the page that has no script.
	if rec := get(h, host, "/?zone=999999"); !strings.Contains(rec.Body.String(), "No hay ningún lugar") && strings.Contains(rec.Body.String(), "Cueva sin mapa") {
		t.Error("a zone nobody is in leaves the list empty")
	}
	if rec := get(h, host, "/?zone=x"); rec.Code != http.StatusOK {
		t.Errorf("a bad zone is ignored: %d", rec.Code)
	}
}

func TestRateLimit(t *testing.T) {
	e := newEnv(t)
	h := e.site(completeLegal, 2)
	get(h, host, "/")
	get(h, host, "/")
	if rec := get(h, host, "/"); rec.Code != http.StatusTooManyRequests {
		t.Errorf("the third request of an address: %d, want 429", rec.Code)
	}
}

// The servers that the layers of the maps ask for tiles are exactly those that the content policy lets the
// images of a page with a map come from: a layer added without the policy would be a blank map, and a host left
// in the policy that no layer uses would be a door that nothing needs.
func TestTheTilesOfTheLayersAreWhatThePolicyAllows(t *testing.T) {
	e := newEnv(t)
	h := e.site(completeLegal, 0)
	script := get(h, host, "/static/js/shared/map-base.js").Body.String()
	used := map[string]bool{}
	for _, m := range regexp.MustCompile("(?:url: '|`)(https://[^/'`]+)").FindAllStringSubmatch(script, -1) {
		used[m[1]] = true
	}
	if len(used) != 3 {
		t.Fatalf("the layers ask for tiles of %v, want the three providers", used)
	}
	allowed := map[string]bool{}
	for _, directive := range strings.Split(get(h, host, "/").Header().Get("Content-Security-Policy"), ";") {
		fields := strings.Fields(directive)
		if len(fields) > 0 && fields[0] == "img-src" {
			for _, source := range fields[1:] {
				if strings.HasPrefix(source, "https://") {
					allowed[source] = true
				}
			}
		}
	}
	for host := range used {
		if !allowed[host] {
			t.Errorf("a layer asks %s for tiles and the policy does not allow it", host)
		}
	}
	for host := range allowed {
		if !used[host] {
			t.Errorf("the policy allows %s and no layer uses it", host)
		}
	}
}

// The converter of coordinates is a page of its own, for whoever has coordinates in another format than the one
// that the forms take: it runs the script of the site and asks nobody for anything, tiles included; it is not
// in the map of the site, and it asks the search engines to stay out.
func TestTheConverterOfCoordinates(t *testing.T) {
	e := newEnv(t)
	h := e.site(completeLegal, 0)
	rec := get(h, host, "/conversor")
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, `id="coords"`) || !strings.Contains(body, `src="/static/js/converter.js"`) ||
		!strings.Contains(body, `content="noindex"`) || strings.Contains(body, "leaflet") {
		t.Fatalf("the page: %d %s", rec.Code, body)
	}
	csp := rec.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "script-src 'self'") || strings.Contains(csp, "https://") || strings.Contains(csp, "connect-src") {
		t.Errorf("a script of the site, and nothing from anywhere else: %q", csp)
	}
	if strings.Contains(get(h, host, "/sitemap.xml").Body.String(), "conversor") {
		t.Error("the converter is not in the map of the site")
	}
	if !strings.Contains(get(h, host, "/robots.txt").Body.String(), "Disallow: /conversor") {
		t.Error("robots.txt asks to stay out of the converter")
	}
	for _, path := range []string{"/", "/aviso-legal"} {
		if strings.Contains(get(h, host, path).Body.String(), "/conversor") {
			t.Errorf("%s does not link to the converter: the forms do", path)
		}
	}
}

// The scripts of the application are asked for under a version that is a digest of the scripts: what is under it is
// kept for good, its modules import each other (and the shared ones) within it, and any other version is not there.
func TestTheApplicationIsServedUnderTheVersionOfTheScripts(t *testing.T) {
	e := newEnv(t)
	h := e.site(completeLegal, 0)
	version := publicsite.JSVersion()
	if !regexp.MustCompile(`^v[0-9a-f]{10}$`).MatchString(version) {
		t.Fatalf("the version: %q", version)
	}
	base := "/static/js/" + version
	for path, kind := range map[string]string{base + "/app/place-view.js": "javascript", base + "/shared/map-base.js": "javascript"} {
		rec := get(h, host, path)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), kind) {
			t.Errorf("%s: %d %q", path, rec.Code, rec.Header().Get("Content-Type"))
		}
		if cc := rec.Header().Get("Cache-Control"); !strings.Contains(cc, "immutable") || !strings.Contains(cc, "max-age=31536000") {
			t.Errorf("%s is kept for good: %q", path, cc)
		}
	}
	// The same module under the version is the one of the path without it.
	if a, b := get(h, host, base+"/app/place-view.js").Body.String(), get(h, host, "/static/js/app/place-view.js").Body.String(); a != b || a == "" {
		t.Error("the versioned address gives the same script")
	}
	if cc := get(h, host, "/static/js/app/place-view.js").Header().Get("Cache-Control"); strings.Contains(cc, "immutable") {
		t.Errorf("an address with no version is not kept for good: %q", cc)
	}
	for _, path := range []string{"/static/js/v0000000000/app/place-view.js", base + "/app/nothing.js", base + "/", "/static/js/vABCDEF0123/app/place-view.js"} {
		if rec := get(h, host, path); rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d, want 404", path, rec.Code)
		}
	}
	// The relative imports of a module stay within the version: no module of the application imports by an absolute address.
	for _, name := range []string{"place-view.js", "places-view.js", "place-info.js"} {
		for _, line := range strings.Split(get(h, host, base+"/app/"+name).Body.String(), "\n") {
			if strings.HasPrefix(line, "import") && strings.Contains(line, "from '/") {
				t.Errorf("%s imports by an absolute address: %s", name, line)
			}
		}
	}
}
