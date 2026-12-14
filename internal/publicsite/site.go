// Package publicsite is the public site of the catalogue of places, «Cuevas y simas»: pages that a search
// engine can read, made on the server from the same projection as the public routes
// (internal/publicplaces), so that they say what those say and nothing more. It shows the places as
// anybody may see them: there is no session here, and a member of the club sees the same as anybody.
//
// The site answers only the host of its own address (PUBLIC_SITE_URL, https://cuevasysimas.es): the
// routes are registered for that host (the router ignores the port), so on the intranet's they do not
// exist. With no address the
// site is off. The pages say everything with no script: the home page lists the places and a place page
// says where it is. A script (static/js, with Leaflet copied into static/vendor) only adds the map of the
// places and, on a place, a small one; it keeps nothing and there is no cookie. The maps ask for tiles from
// OpenStreetMap, the IGN and Esri, which therefore see the address of whoever opens one (the privacy policy
// says so).
package publicsite

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cespedes/cuevasysimas/internal/access"
	"github.com/cespedes/cuevasysimas/internal/areas"
	"github.com/cespedes/cuevasysimas/internal/httpapi"
	"github.com/cespedes/cuevasysimas/internal/people"
	"github.com/cespedes/cuevasysimas/internal/places"
	"github.com/cespedes/cuevasysimas/internal/publicplaces"
)

//go:embed templates/*.html static
var files embed.FS

// SiteName is what the site is called.
const SiteName = "Cuevas y simas"

// Legal is who answers for the site, which the legal notice and the privacy policy say. Until it is
// complete the pages say it is pending and the site asks the search engines to stay out.
type Legal struct {
	Name    string
	Address string
	Email   string
}

// Complete says whether the three are given.
func (l Legal) Complete() bool {
	return strings.TrimSpace(l.Name) != "" && strings.TrimSpace(l.Address) != "" && strings.TrimSpace(l.Email) != ""
}

// Catalogue is what the site asks of the places.
type Catalogue = publicplaces.Catalogue

type Handler struct {
	catalogue Catalogue
	base      *url.URL
	legal     Legal
	limiter   *httpapi.IPRateLimiter
	pages     map[string]*template.Template
	now       func() time.Time

	// The accounts of the people of the site (accounts.go); nil people means the site has none.
	people           People
	registrationOpen bool
	botUsername      string
	signup, signin   *httpapi.IPRateLimiter

	// Editing (editing.go): the places, the zones, who is told, and a limit for the forms that write.
	editor   Editor
	zones    Zones
	notifier httpapi.MutationNotifier
	edits    *httpapi.IPRateLimiter

	// Moderation (moderation.go).
	moderation Moderation
	moderators Moderators
}

// NewHandler makes the site at the address given, such as https://cuevasysimas.es: with none the site is
// off, and it is an error if it is not an address with a scheme and a host. Each address of a visitor may
// ask at most `limit` times per `window`.
func NewHandler(catalogue Catalogue, siteURL string, legal Legal, limit int, window time.Duration) (*Handler, error) {
	h := &Handler{catalogue: catalogue, legal: legal, now: time.Now, limiter: httpapi.NewIPRateLimiter(limit, window)}
	if strings.TrimSpace(siteURL) == "" {
		return h, nil
	}
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(siteURL), "/"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Path != "" {
		return nil, fmt.Errorf("the address of the public site must be like https://cuevasysimas.es, not %q", siteURL)
	}
	h.base = u
	funcs := template.FuncMap{
		"rich":        renderRichText,
		"stateLabel":  stateLabel,
		"stateHelp":   stateHelp,
		"pointKind":   pointKindLabel,
		"placeURL":    func(id int64, name string) string { return placePath(id, name) },
		"osmLink":     osmLink,
		"compassLink": compassLink,
		"coordinates": formatCoordinates,
	}
	h.pages = map[string]*template.Template{}
	for _, name := range []string{"home", "place", "notice", "privacy", "notfound", "register", "registration", "confirm", "signin", "signin_sent", "converter", "account", "delete", "message", "place_form", "app_place", "app_places", "history", "report", "place_delete", "moderation", "moderation_person"} {
		parts := []string{"templates/layout.html", "templates/" + name + ".html"}
		if strings.HasPrefix(name, "moderation") {
			parts = append(parts, "templates/moderation_changes.html") // The list of changes the two pages share.
		}
		t, err := template.New("layout").Funcs(funcs).ParseFS(files, parts...)
		if err != nil {
			return nil, err
		}
		h.pages[name] = t
	}
	return h, nil
}

// RegisterRoutes registers the pages for the host of the site, and nothing if the site is off.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	if h.base == nil {
		return
	}
	// The router matches the host without its port, so a site on another port (a local one, for trying it)
	// answers to the name alone.
	host := h.base.Hostname()
	mux.Handle("GET "+host+"/{$}", h.route(h.home, true))
	mux.Handle("GET "+host+"/lugares/{slug}", h.route(h.place, true))
	mux.Handle("GET "+host+"/lugares.json", h.route(h.placesJSON, false))
	mux.Handle("GET "+host+"/sitemap.xml", h.route(h.sitemap, false))
	mux.Handle("GET "+host+"/robots.txt", h.route(h.robots, false))
	mux.Handle("GET "+host+"/aviso-legal", h.route(h.page("notice", "Aviso legal"), false))
	mux.Handle("GET "+host+"/privacidad", h.route(h.page("privacy", "Política de privacidad"), false))
	mux.Handle("GET "+host+"/static/{path...}", h.route(h.static, false))
	mux.Handle("GET "+host+"/conversor", h.routeWith(h.converter, toolPolicy))
	h.registerAccountRoutes(mux, host)
}

// flashes are the notices that a page shows after a change, by the word in its address.
var flashes = map[string]string{
	"guardado": "Cambios guardados.", "fichero": "Fichero añadido.", "quitado": "Fichero quitado.", "creado": "El lugar se ha añadido. Gracias.", "creado-sin-puntos": "El lugar se ha añadido, pero sus otros puntos no se han podido guardar: añádelos editándolo.", "igual": "No habías cambiado nada.",
}

// tileHosts are the servers the maps ask for tiles (OpenStreetMap, the IGN and Esri).
const tileHosts = "https://tile.openstreetmap.org https://www.ign.es https://server.arcgisonline.com"

const (
	// A page with no map loads nothing from elsewhere and runs nothing.
	plainPolicy = "default-src 'none'; style-src 'self'; img-src 'self' data:; form-action 'self'; base-uri 'none'; frame-ancestors 'none'"
	// A page with a map runs the scripts of the site (nobody else's) and loads tiles, which are images; the
	// script asks only the site itself for data.
	mapPolicy = "default-src 'none'; style-src 'self'; script-src 'self'; connect-src 'self'; img-src 'self' data: blob: " + tileHosts +
		"; form-action 'self'; base-uri 'none'; frame-ancestors 'none'"
	// A page with a tool runs the scripts of the site and needs nothing from anybody else, not even tiles.
	toolPolicy = "default-src 'none'; style-src 'self'; script-src 'self'; img-src 'self' data:; form-action 'self'; " +
		"base-uri 'none'; frame-ancestors 'none'"
	// A page of the application that draws a map is that, with the tiles.
	appMapPolicy = "default-src 'none'; style-src 'self'; script-src 'self'; connect-src 'self'; img-src 'self' data: blob: " + tileHosts +
		"; form-action 'self'; base-uri 'none'; frame-ancestors 'none'"
	// A page of the application runs the scripts of the site and asks the API of the site for data, and nobody else.
	appPolicy = "default-src 'none'; style-src 'self'; script-src 'self'; connect-src 'self'; img-src 'self' data:; " +
		"form-action 'self'; base-uri 'none'; frame-ancestors 'none'"
)

// route wraps a handler with the limit of requests and the headers of every page; maps says whether the
// page may run the script of the maps.
func (h *Handler) route(next http.HandlerFunc, maps bool) http.Handler {
	policy := plainPolicy
	if maps {
		policy = mapPolicy
	}
	return h.routeWith(next, policy)
}

// routeWith is route with the content policy that the page is given.
func (h *Handler) routeWith(next http.HandlerFunc, policy string) http.Handler {
	return h.limiter.Limit(func(w http.ResponseWriter, r *http.Request) {
		hd := w.Header()
		hd.Set("X-Content-Type-Options", "nosniff")
		// The tiles of OpenStreetMap are only served to a request that says where it comes from.
		hd.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		hd.Set("Content-Security-Policy", policy)
		if h.people != nil {
			// What a page says in its header depends on the cookie of the session.
			hd.Add("Vary", "Cookie")
			r = h.withPerson(r)
		}
		next(w, r)
	})
}

// canonical is the address of a path of the site.
func (h *Handler) canonical(path string) string { return h.base.String() + path }

// page is what every template is given.
type page struct {
	SiteName    string
	Title       string
	Description string
	Canonical   string
	// NoIndex asks the search engines to stay out, while the legal data is not complete.
	NoIndex bool
	Legal   Legal
	Year    int

	// Map is set on a page that has a map: it loads Leaflet and the script of the maps, and Wide gives the
	// page the whole width of the window.
	Map  bool
	Wide bool
	// Script is the script of the site that a page with a tool runs (a module).
	Script string
	// AppMap says that the page of the application draws a map: it loads Leaflet, and none of the maps of the pages.
	AppMap bool
	// PlaceID and PlaceURL are the place that a page of the application is about, and the address of its page.
	PlaceID  int64
	PlaceURL string
	// PlainURL is the page of the server that does what the page of the application does.
	PlainURL string

	// Home.
	Query  string
	Places []row
	Total  int

	// Place. MapData is what the small map of the place needs, as JSON for the script.
	Place   *publicplaces.Place
	MapData string

	// The legal pages.
	LegalComplete bool

	// The accounts. AccountsOn says that the site has them (the header offers to sign in), Person is who is
	// signed in, if somebody is, and Private that the page is for whoever asked and no cache may keep it.
	AccountsOn       bool
	RegistrationOpen bool
	Person           *people.Person
	Private          bool
	// Moderator says that the person looks after the site (the header links to the moderation) and
	// OpenReports how many reports wait; Mod is what the pages of moderation show.
	Moderator   bool
	OpenReports int
	Mod         *moderationView
	// Form is what an account page shows in its form, and Error what is wrong with it, in Spanish; Message and
	// Details are the text of a page that only says something; Token is the secret a confirmation page sends
	// back; BotLink is where the bot is opened.
	Form    map[string]string
	Error   string
	Message string
	Details []string
	Token   string
	BotLink string
	// BotUsername is the name of the bot, without the @, for the person who looks for it in Telegram.
	BotUsername string
	Status      people.Status
	// Action and Button are the form of a page that asks to confirm (the link of an email), and Refresh asks
	// the browser to load the page again in a few seconds, for the one that waits for the phone.
	Action, Button string
	Refresh        bool

	// Editing: the form of a place, its history (with the name of the place, the address of its page and the
	// last revision, which a restoring says it was made against), what the page of a place offers, and the
	// notice that follows a change.
	Edit         *formView
	History      []revisionView
	HistoryPlace string
	HistoryLink  string
	Base         int
	CanEdit      bool
	// CanManage says that the person manages the place (who made it, the moderators…): they may open it, say who it is granted
	// to and delete it, in the application.
	CanManage bool
	CanReport bool
	// Files are the photos and documents of the place that the person may see, and CanAttach says they may
	// add one.
	Files     []fileView
	CanAttach bool
	Flash     string
	PlaceLink string
	EditingOn bool
}

// row is a place of the list of the home page.
type row struct {
	Name, Type, Where, URL string
	State                  places.State
}

func (h *Handler) newPage(r *http.Request, title, description, path string) page {
	if !strings.HasPrefix(title, SiteName) {
		title += " — " + SiteName
	}
	data := page{
		SiteName: SiteName, Title: title, Description: description, Canonical: h.canonical(path),
		NoIndex: !h.legal.Complete(), Legal: h.legal, LegalComplete: h.legal.Complete(), Year: h.now().Year(),
		AccountsOn: h.people != nil, RegistrationOpen: h.registrationOpen, EditingOn: h.editor != nil,
	}
	if p, ok := personOf(r); ok {
		data.Person = &p
		if p.Moderator && h.moderation != nil {
			data.Moderator = true
			if n, err := h.moderation.CountOpenReports(r.Context()); err == nil {
				data.OpenReports = n
			}
		}
	}
	return data
}

// render writes a page with the status given. Pages may be kept by a cache for a minute.
func (h *Handler) render(w http.ResponseWriter, status int, name string, data page) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	switch {
	case status == http.StatusOK && data.Person == nil && !data.Private:
		w.Header().Set("Cache-Control", "public, max-age=60, stale-while-revalidate=300")
	case data.Person != nil || data.Private:
		// For whoever asked: no cache that is shared may keep it.
		w.Header().Set("Cache-Control", "private, no-store")
	default:
		w.Header().Set("Cache-Control", "no-store")
	}
	var b strings.Builder
	if err := h.pages[name].ExecuteTemplate(&b, "layout", data); err != nil {
		http.Error(w, "could not show the page", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(status)
	_, _ = w.Write([]byte(b.String()))
}

func (h *Handler) notFound(w http.ResponseWriter, r *http.Request) {
	// The page says nothing of the address asked for, so that the page of a place that is closed and that of
	// one that is not there are the same.
	data := h.newPage(r, "No encontrado", "", "")
	data.Canonical = ""
	data.NoIndex = true
	h.render(w, http.StatusNotFound, "notfound", data)
}

// visible is the places that anybody may know exist.
func (h *Handler) visible(ctx context.Context, viewer access.Viewer) ([]publicplaces.ListItem, error) {
	items, err := h.catalogue.ListPlaces(ctx)
	if err != nil {
		return nil, err
	}
	return publicplaces.ViewList(items, viewer, h.now()), nil
}

func typeLabel(p publicplaces.ListItem) string {
	if p.Subtype != nil && *p.Subtype != "" {
		return *p.Subtype
	}
	return p.Type
}

func (h *Handler) home(w http.ResponseWriter, r *http.Request) {
	list, err := h.visible(r.Context(), viewerOf(r))
	if err != nil {
		http.Error(w, "could not list the places", http.StatusInternalServerError)
		return
	}
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	filter := publicplaces.Filter{Query: query}
	if z, err := strconv.ParseInt(r.URL.Query().Get("zone"), 10, 64); err == nil && z > 0 {
		filter.Zone = z
	}
	data := h.newPage(r, SiteName+": cuevas, simas y otros lugares", "Mapa y catálogo abierto de cuevas, simas y otros lugares subterráneos: dónde están, qué son y en qué estado.", "/")
	data.Map, data.Wide = true, true
	data.Query = query
	data.Total = len(list)
	for _, it := range filter.Apply(list) {
		data.Places = append(data.Places, row{Name: it.Name, Type: typeLabel(it), Where: it.Where, State: it.State, URL: placePath(it.ID, it.Name)})
	}
	if !filter.Empty() {
		// A search is not a page to index.
		data.NoIndex = true
		data.Canonical = ""
	}
	h.render(w, http.StatusOK, "home", data)
}

func (h *Handler) place(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	id, ok := placeIDOf(slug)
	if !ok {
		h.notFound(w, r)
		return
	}
	p, err := h.catalogue.GetPlace(r.Context(), id)
	if err != nil {
		if errors.Is(err, places.ErrNotFound) {
			h.notFound(w, r)
			return
		}
		http.Error(w, "could not read the place", http.StatusInternalServerError)
		return
	}
	// A place that is closed and one that is not there are the same page.
	seen, ok := publicplaces.ViewPlace(p, viewerOf(r), h.now())
	if !ok {
		h.notFound(w, r)
		return
	}
	// The address says the name, which may change: any other spelling of it goes to the current one.
	if want := strings.TrimPrefix(placePath(seen.ID, seen.Name), "/lugares/"); slug != want {
		// The notice of what was just done (?aviso=) goes with it: the pages of the application link by number.
		target := placePath(seen.ID, seen.Name)
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, target, http.StatusMovedPermanently)
		return
	}
	description := typeLabel(seen.ListItem) + " en " + seen.Where + "."
	if label := stateLabel(seen.State); label != "" {
		description += " " + label + "."
	}
	data := h.newPage(r, seen.Name, description, placePath(seen.ID, seen.Name))
	data.Place = &seen
	if h.editor != nil {
		if full, err := h.catalogue.GetPlace(r.Context(), id); err == nil {
			data.CanEdit = h.canEdit(full, r)
			data.CanManage = full.CanManage(viewerOf(r), h.now())
			data.Files, data.CanAttach = h.fileViews(r, full)
		}
		_, data.CanReport = personOf(r)
		data.PlaceLink = placePath(seen.ID, seen.Name)
		data.Flash = flashes[r.URL.Query().Get("aviso")]
	}
	if seen.Coordinates != nil {
		data.Map = true
		data.MapData = mapData(seen)
	}
	h.render(w, http.StatusOK, "place", data)
}

// page is a page that has only text, such as the legal notice.
// converter is the page that turns coordinates from one format to the other. It is a tool for whoever has them
// in another format than the one that the pages take, and stays out of the search engines.
func (h *Handler) converter(w http.ResponseWriter, r *http.Request) {
	data := h.newPage(r, "Conversor de coordenadas", "", "")
	data.Canonical, data.NoIndex, data.Script = "", true, "/static/js/converter.js"
	h.render(w, http.StatusOK, "converter", data)
}

func (h *Handler) page(name, title string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		h.render(w, http.StatusOK, name, h.newPage(r, title, "", r.URL.Path))
	}
}

// mapData is what the small map of a place needs: where it is, its state and its other points, which are
// there only if the viewer may see the location.
func mapData(p publicplaces.Place) string {
	type point struct {
		Kind string  `json:"kind"`
		Name string  `json:"name,omitempty"`
		Lat  float64 `json:"lat"`
		Lon  float64 `json:"lon"`
	}
	data := struct {
		Name   string  `json:"name"`
		State  string  `json:"state,omitempty"`
		Lat    float64 `json:"lat"`
		Lon    float64 `json:"lon"`
		Points []point `json:"points"`
	}{Name: p.Name, State: string(p.State), Lat: p.Coordinates.Lat, Lon: p.Coordinates.Lon, Points: []point{}}
	if p.Location != nil {
		for _, pt := range p.Location.Points {
			name := ""
			if pt.Name != nil {
				name = *pt.Name
			}
			data.Points = append(data.Points, point{Kind: pt.Kind, Name: name, Lat: pt.Lat, Lon: pt.Lon})
		}
	}
	b, _ := json.Marshal(data)
	return string(b)
}

// JSVersion is the version of the scripts of the site: a short digest of every file below static/js, computed once
// when the process starts, from what is embedded in it. The application is served under it (/static/js/<version>/app/…),
// so that the browser never runs modules of two versions together, and can keep each one for good.
var JSVersion = sync.OnceValue(func() string {
	sum := sha256.New()
	_ = fs.WalkDir(files, "static/js", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		body, err := fs.ReadFile(files, name)
		if err != nil {
			return err
		}
		fmt.Fprintf(sum, "%s\x00%d\x00", name, len(body))
		sum.Write(body)
		return nil
	})
	return "v" + hex.EncodeToString(sum.Sum(nil))[:10]
})

// versionedPrefix is how the scripts are asked for with their version: js/v<digest>/…
var versionedPrefix = regexp.MustCompile(`^js/(v[0-9a-f]{10})/`)

// appScript is the address of a script of the application (static/js/app) with the version of the scripts in it.
func appScript(name string) string { return "/static/js/" + JSVersion() + "/app/" + name }

// static serves what is embedded in static/ (the stylesheet, the script of the maps and Leaflet), and
// nothing else: a name that is not a file in it, or is a directory, is not found. A script asked for under the version
// of the scripts (js/v<digest>/…) is the one of js/…, which never changes under that address, so it is kept for good; one
// under another version is not found.
func (h *Handler) static(w http.ResponseWriter, r *http.Request) {
	// Only a plain path below static/: a name with a ".." (however it was spelled in the address) is not
	// one, or it could reach the templates.
	rel := r.PathValue("path")
	if !fs.ValidPath(rel) || rel == "." {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	cache := "public, max-age=3600"
	if m := versionedPrefix.FindStringSubmatch(rel); m != nil {
		if m[1] != JSVersion() {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		rel, cache = "js/"+strings.TrimPrefix(rel, m[0]), "public, max-age=31536000, immutable"
	}
	name := "static/" + rel
	body, err := fs.ReadFile(files, name)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if kind := mime.TypeByExtension(path.Ext(name)); kind != "" {
		w.Header().Set("Content-Type", kind)
	}
	w.Header().Set("Cache-Control", cache)
	_, _ = w.Write(body)
}

func (h *Handler) robots(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	// While the legal data is pending the site is not offered to the search engines.
	if !h.legal.Complete() {
		fmt.Fprint(w, "User-agent: *\nDisallow: /\n")
		return
	}
	fmt.Fprintf(w, "User-agent: *\nDisallow: /api/\nDisallow: /registro\nDisallow: /entrar\nDisallow: /cuenta\nDisallow: /conversor\nSitemap: %s\n", h.canonical("/sitemap.xml"))
}

func (h *Handler) sitemap(w http.ResponseWriter, r *http.Request) {
	// The sitemap says what anybody may find, whoever asks.
	list, err := h.visible(r.Context(), access.Anonymous())
	if err != nil {
		http.Error(w, "could not list the places", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n" + `<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` + "\n")
	loc := func(path string) {
		b.WriteString("  <url><loc>" + xmlEscape(h.canonical(path)) + "</loc></url>\n")
	}
	loc("/")
	for _, it := range list {
		loc(placePath(it.ID, it.Name))
	}
	b.WriteString("</urlset>\n")
	_, _ = w.Write([]byte(b.String()))
}

func xmlEscape(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '"':
			b.WriteString("&quot;")
		case '\'':
			b.WriteString("&apos;")
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// slugOf is the part of an address that says the name: lower case, without accents, with dashes.
func slugOf(name string) string {
	slug := strings.ReplaceAll(areas.Normalize(name), " ", "-")
	if slug == "" {
		return "lugar"
	}
	return slug
}

// placePath is the address of the page of a place: its name and, at the end, its number, which is what
// finds it (the name may change, and two places may have the same).
func placePath(id int64, name string) string {
	return "/lugares/" + slugOf(name) + "-" + strconv.FormatInt(id, 10)
}

// placeIDOf is the number at the end of the last part of an address of a place.
func placeIDOf(slug string) (int64, bool) {
	tail := slug
	if i := strings.LastIndexByte(slug, '-'); i >= 0 {
		tail = slug[i+1:]
	}
	id, err := strconv.ParseInt(tail, 10, 64)
	if err != nil || id <= 0 || strconv.FormatInt(id, 10) != tail {
		return 0, false
	}
	return id, true
}

func stateLabel(s places.State) string {
	switch s {
	case "open":
		return "Abierta"
	case "permit_required":
		return "Hace falta permiso"
	case "tourist":
		return "Turística (de pago)"
	case "closed":
		return "Cerrada"
	}
	return ""
}

func stateHelp(s places.State) string {
	switch s {
	case "open":
		return "Se puede ir libremente."
	case "permit_required":
		return "Hay que pedir permiso antes de ir."
	case "tourist":
		return "Está explotada y hay que pagar para visitarla."
	case "closed":
		return "No se puede visitar."
	}
	return ""
}

func formatCoordinates(lat, lon float64) string {
	return strconv.FormatFloat(lat, 'f', 5, 64) + ", " + strconv.FormatFloat(lon, 'f', 5, 64)
}

// osmLink is the address that opens a point in OpenStreetMap (a link, not a map of ours).
// compassLink is the address of the page of the application that says how far a point is and which way: the point, what to call
// it and the place it belongs to, which the page goes back to.
func compassLink(lat, lon float64, placeID int64, name string) string {
	q := url.Values{
		"lat":    {strconv.FormatFloat(lat, 'f', 5, 64)},
		"lon":    {strconv.FormatFloat(lon, 'f', 5, 64)},
		"nombre": {name},
		"lugar":  {strconv.FormatInt(placeID, 10)},
	}
	return "/app/brujula?" + q.Encode()
}

func osmLink(lat, lon float64) string {
	la, lo := strconv.FormatFloat(lat, 'f', 5, 64), strconv.FormatFloat(lon, 'f', 5, 64)
	return "https://www.openstreetmap.org/?mlat=" + la + "&mlon=" + lo + "#map=16/" + la + "/" + lo
}
