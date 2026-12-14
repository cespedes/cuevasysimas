package publicsite_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cespedes/cuevasysimas/internal/accounts"
	"github.com/cespedes/cuevasysimas/internal/areas"
	"github.com/cespedes/cuevasysimas/internal/httpapi"
	"github.com/cespedes/cuevasysimas/internal/people"
	"github.com/cespedes/cuevasysimas/internal/places"
	"github.com/cespedes/cuevasysimas/internal/publicsite"
)

type notices struct {
	mu   sync.Mutex
	sent []string
}

func (n *notices) Send(_ context.Context, text string) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.sent = append(n.sent, text)
	return nil
}

func (n *notices) all() []string {
	httpapi.WaitBackground()
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]string(nil), n.sent...)
}

// editing is the site with accounts and editing, and the people who use it.
type editing struct {
	*site
	e       *env
	notices *notices
}

func (e *env) siteWithEditing() *editing {
	e.t.Helper()
	s := e.siteWithAccounts(true)
	// siteWithAccounts made its handler; build another with the editing wired, on the same people.
	h, err := publicsite.NewHandler(e.service, siteURL, completeLegal, 0, time.Minute)
	if err != nil {
		e.t.Fatal(err)
	}
	if _, err := h.WithAccounts(s.people, publicsite.AccountsOptions{BotUsername: "cuevasysimas_bot", RegistrationOpen: true}); err != nil {
		e.t.Fatal(err)
	}
	n := &notices{}
	h.WithEditing(e.service, areas.NewService(areas.NewRepository(e.tx), accounts.NewService(accounts.NewRepository(e.tx))), n)
	h.WithModeration(e.service, s.people)
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)
	s.h = mux
	return &editing{site: s, e: e, notices: n}
}

// signUp registers a person through the service, as the bot and the email would, and gives the session of
// the cookie they would have.
func (s *editing) signUp(name, email, phone string, chat int64) string {
	s.t.Helper()
	ctx := context.Background()
	if _, err := s.people.Register(ctx, name, email, phone); err != nil {
		s.t.Fatal(err)
	}
	digits, _ := people.NormalizePhone(phone, "34")
	if res, err := s.people.VerifyPhone(ctx, chat, chat, digits); err != nil || res != people.PhoneVerified {
		s.t.Fatalf("phone: %v %v", res, err)
	}
	_, body := s.mail.last()
	session, _, err := s.people.CompleteRegistration(ctx, tokenAfter(body, "/registro/confirmar?token="), "test")
	if err != nil {
		s.t.Fatal(err)
	}
	return session
}

// as makes the requests of the person with that session.
func (s *editing) as(session string) *editing {
	c := *s
	site := *s.site
	site.session = session
	c.site = &site
	return &c
}

func redirectedTo(rec *httptest.ResponseRecorder) string { return rec.Header().Get("Location") }

// newPlaceForm is what the form of a new place sends.
func newPlaceForm(name string, zone int64) url.Values {
	return url.Values{
		"action": {"save"}, "name": {name}, "type_id": {strconv.FormatInt(cavidadID(), 10)}, "subtype_id": {strconv.FormatInt(cuevaID(), 10)},
		"state": {"open"}, "area_id": {strconv.FormatInt(zone, 10)}, "lat": {"40,85"}, "lon": {"-3,65"}, "altitude": {"1100"},
		"description": {"Una cueva **estrecha**."}, "point_rows": {"0"},
	}
}

var cached struct{ cavidad, cueva, zone int64 }

func cavidadID() int64 { return cached.cavidad }
func cuevaID() int64   { return cached.cueva }

func (e *env) loadIDs() {
	e.t.Helper()
	cached.cavidad, cached.cueva, cached.zone = e.typeID, e.subtype, e.area
}

func TestEditingNeedsAnAccount(t *testing.T) {
	e := newEnv(t)
	e.loadIDs()
	p := e.place("Cueva abierta", vis(public, public, public))
	s := e.siteWithEditing()
	for _, path := range []string{"/lugares/nuevo", "/lugares/" + slugAndID(p) + "/editar", "/lugares/" + slugAndID(p) + "/historial", "/lugares/" + slugAndID(p) + "/avisar"} {
		if rec := s.get(path); rec.Code != http.StatusSeeOther || redirectedTo(rec) != "/entrar" {
			t.Errorf("GET %s signed out: %d %q", path, rec.Code, redirectedTo(rec))
		}
	}
	for _, path := range []string{"/lugares/nuevo", "/lugares/" + slugAndID(p) + "/editar", "/lugares/" + slugAndID(p) + "/restaurar", "/lugares/" + slugAndID(p) + "/avisar"} {
		if rec := s.post(path, url.Values{"name": {"x"}}); rec.Code != http.StatusSeeOther || redirectedTo(rec) != "/entrar" {
			t.Errorf("POST %s signed out: %d %q", path, rec.Code, redirectedTo(rec))
		}
	}
	if body := s.get("/lugares/" + slugAndID(p)).Body.String(); !strings.Contains(body, "para editar este lugar") || strings.Contains(body, "/editar") {
		t.Errorf("the page of a place invites to sign in and offers no editing: %s", body)
	}
}

// A place made in the site is open to anybody to see, its location to the registered, and editable by them.
func TestMakingAPlace(t *testing.T) {
	e := newEnv(t)
	e.loadIDs()
	s := e.siteWithEditing()
	ana := s.as(s.signUp("Ana", "ana@example.com", "600000001", 11))

	form := ana.get("/lugares/nuevo")
	if form.Code != http.StatusOK || !strings.Contains(form.Body.String(), `name="lat"`) || !strings.Contains(form.Header().Get("Cache-Control"), "no-store") {
		t.Fatalf("the form: %d", form.Code)
	}
	// The form takes degrees, and says where to convert them from another format.
	if !strings.Contains(form.Body.String(), `href="/conversor"`) || strings.Contains(form.Body.String(), "UTM") {
		t.Error("the form takes degrees and links to the converter, without naming the format")
	}
	if !strings.Contains(ana.get("/").Body.String(), `href="/app/lugares/nuevo"`) {
		t.Error("the home page offers to add a place")
	}

	// Searching for the zone shows the ones that match and keeps what was typed.
	search := newPlaceForm("Cueva del Agua", 0)
	search.Set("action", "zone")
	search.Set("zone_query", "valdemanco")
	search.Set("area_id", "")
	rec := ana.post("/lugares/nuevo", search)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Valdemanco, Madrid") || !strings.Contains(rec.Body.String(), `name="zone_choice"`) || !strings.Contains(rec.Body.String(), `value="Cueva del Agua"`) {
		t.Fatalf("the zones found: %d %s", rec.Code, rec.Body.String())
	}
	none := newPlaceForm("Cueva del Agua", 0)
	none.Set("action", "zone")
	none.Set("zone_query", "zzzzqqqq")
	if rec := ana.post("/lugares/nuevo", none); !strings.Contains(rec.Body.String(), "No hay ninguna zona") {
		t.Errorf("no zone: %s", rec.Body.String())
	}

	// Without a zone, a bad coordinate or a blank name, it says what is wrong and keeps what was typed.
	noZone := newPlaceForm("Cueva del Agua", 0)
	noZone.Set("area_id", "")
	if rec := ana.post("/lugares/nuevo", noZone); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "Elige la zona") || !strings.Contains(rec.Body.String(), `value="Cueva del Agua"`) {
		t.Errorf("no zone: %d %s", rec.Code, rec.Body.String())
	}
	badLat := newPlaceForm("Cueva del Agua", e.area)
	badLat.Set("lat", "norte")
	if rec := ana.post("/lugares/nuevo", badLat); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "la latitud no es un número") {
		t.Errorf("a latitude: %d %s", rec.Code, rec.Body.String())
	}
	blank := newPlaceForm("  ", e.area)
	if rec := ana.post("/lugares/nuevo", blank); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "nombre del lugar") {
		t.Errorf("a blank name: %d", rec.Code)
	}
	if rec := ana.do(http.MethodPost, "/lugares/nuevo", newPlaceForm("X", e.area), "https://evil.example"); rec.Code != http.StatusForbidden {
		t.Errorf("from another site: %d", rec.Code)
	}

	// The place, with a point and comma decimals.
	ok := newPlaceForm("Cueva del Agua", e.area)
	ok.Set("zone_choice", strconv.FormatInt(e.area, 10))
	ok.Set("point_rows", "1")
	ok.Set("point_kind_0", "parking")
	ok.Set("point_name_0", "El aparcamiento")
	ok.Set("point_lat_0", "40,86")
	ok.Set("point_lon_0", "-3,66")
	created := ana.post("/lugares/nuevo", ok)
	if created.Code != http.StatusSeeOther || !strings.HasPrefix(redirectedTo(created), "/lugares/cueva-del-agua-") || !strings.HasSuffix(redirectedTo(created), "?aviso=creado") {
		t.Fatalf("creating: %d %q %s", created.Code, redirectedTo(created), created.Body.String())
	}
	path := strings.TrimSuffix(redirectedTo(created), "?aviso=creado")
	id, _ := strconv.ParseInt(path[strings.LastIndex(path, "-")+1:], 10, 64)
	p, err := e.service.GetPlace(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Grants) != 1 || p.Grants[0].Level != places.GrantManage || !strings.HasPrefix(p.Grants[0].Principal, "person:cuevasysimas:") {
		t.Errorf("the person who made it manages it: %v", p.Grants)
	}
	if p.Visibility != places.OpenVisibility || p.CreatedBy != "Ana" || p.Lat != 40.85 || p.Lon != -3.65 || len(p.Points) != 1 || p.Points[0].Lat != 40.86 {
		t.Errorf("the place: %+v", p)
	}
	history, _ := e.service.History(context.Background(), id, 10)
	if len(history) != 2 || history[1].Kind != "create" || history[0].Summary != "Puntos del lugar" {
		t.Errorf("history: %+v", history)
	}
	if got := ana.get(redirectedTo(created)).Body.String(); !strings.Contains(got, "El lugar se ha añadido") || !strings.Contains(got, "Editar") || !strings.Contains(got, ">Borrar el lugar</a>") || !strings.Contains(got, `id="place-map"`) || !strings.Contains(got, "40.85000, -3.65000") {
		t.Errorf("the page for her: %s", got)
	} else if !strings.Contains(got, "<td>Aparcamiento</td>") || strings.Contains(got, "<td>parking</td>") {
		t.Errorf("a point says what it is in words: %s", got)
	} else if strings.Count(got, `>Rumbo</a>`) != 2 || !strings.Contains(got, `href="/app/brujula?lat=40.86000&amp;lon=-3.66000`) {
		t.Errorf("the place and its other point have the way to the compass: %s", got)
	}
	// Anybody sees the place and its description; where it is, only the registered.
	anon := s.as("").get(path).Body.String()
	if !strings.Contains(anon, "Cueva del Agua") || !strings.Contains(anon, "<strong>estrecha</strong>") || strings.Contains(anon, "40.85000") || strings.Contains(anon, "place-map") || strings.Contains(anon, "El aparcamiento") {
		t.Errorf("the page for anybody: %s", anon)
	}
	if notes := s.notices.all(); len(notes) == 0 || !strings.Contains(notes[0], "Ana ha añadido el lugar «Cueva del Agua»") || !strings.Contains(notes[0], siteURL+path) {
		t.Errorf("notices: %v", notes)
	}

	// The map's data: the place without coordinates for anybody, with them for a registered person.
	for session, wantCoordinates := range map[string]bool{"": false, ana.session: true} {
		rec := s.as(session).get("/lugares.json")
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Cueva del Agua") || strings.Contains(rec.Body.String(), `"coordinates"`) == !wantCoordinates {
			t.Errorf("lugares.json (signed in: %v): %d %s", session != "", rec.Code, rec.Body.String())
		}
		cache := rec.Header().Get("Cache-Control")
		if wantCoordinates != strings.Contains(cache, "private") {
			t.Errorf("cache of lugares.json (signed in: %v): %q", session != "", cache)
		}
	}
}

// Whoever made a place deletes it from the page of the site, with a confirmation that is a page of its own; another person does not.
func TestDeletingAPlaceFromThePageOfTheSite(t *testing.T) {
	e := newEnv(t)
	e.loadIDs()
	s := e.siteWithEditing()
	ana := s.as(s.signUp("Ana", "ana@example.com", "600000001", 11))
	bea := s.as(s.signUp("Bea", "bea@example.com", "600000002", 12))

	ok := newPlaceForm("Cueva del Agua", e.area)
	ok.Set("zone_choice", strconv.FormatInt(e.area, 10))
	created := ana.post("/lugares/nuevo", ok)
	path := strings.TrimSuffix(redirectedTo(created), "?aviso=creado")

	if got := ana.get(path).Body.String(); !strings.Contains(got, `href="`+path+`/borrar"`) {
		t.Errorf("the page of the place offers its maker to delete it: %s", got)
	}
	if got := bea.get(path).Body.String(); strings.Contains(got, "/borrar") {
		t.Errorf("and does not offer it to another person: %s", got)
	}
	confirm := ana.get(path + "/borrar")
	if confirm.Code != http.StatusOK || !strings.Contains(confirm.Body.String(), "Cueva del Agua") || !strings.Contains(confirm.Body.String(), `action="`+path+`/borrar"`) {
		t.Errorf("the confirmation: %d %s", confirm.Code, confirm.Body.String())
	}
	if rec := bea.get(path + "/borrar"); rec.Code != http.StatusForbidden {
		t.Errorf("another person: %d", rec.Code)
	}
	if rec := bea.post(path+"/borrar", url.Values{}); rec.Code != http.StatusForbidden {
		t.Errorf("another person deleting: %d", rec.Code)
	}
	if rec := ana.do(http.MethodPost, path+"/borrar", url.Values{}, "https://evil.example"); rec.Code != http.StatusForbidden {
		t.Errorf("from another site: %d", rec.Code)
	}
	if rec := ana.post(path+"/borrar", url.Values{}); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "se ha borrado") {
		t.Errorf("deleting: %d %s", rec.Code, rec.Body.String())
	}
	if rec := ana.get(path); rec.Code != http.StatusNotFound {
		t.Errorf("the place is gone: %d", rec.Code)
	}
}

// Whoever manages a place gets to its permissions from its page; another person is told they cannot.
func TestThePermissionsOfAPlaceAreAPageOfTheApplication(t *testing.T) {
	e := newEnv(t)
	e.loadIDs()
	s := e.siteWithEditing()
	ana := s.as(s.signUp("Ana", "ana@example.com", "600000001", 11))
	bea := s.as(s.signUp("Bea", "bea@example.com", "600000002", 12))
	ok := newPlaceForm("Cueva del Agua", e.area)
	ok.Set("zone_choice", strconv.FormatInt(e.area, 10))
	path := strings.TrimSuffix(redirectedTo(ana.post("/lugares/nuevo", ok)), "?aviso=creado")

	if got := ana.get(path).Body.String(); !strings.Contains(got, `href="/app`+path+`/permisos"`) {
		t.Errorf("the page offers its maker the permissions: %s", got)
	}
	if got := bea.get(path).Body.String(); strings.Contains(got, "/permisos") {
		t.Errorf("and does not offer them to another person")
	}
	page := ana.get("/app" + path + "/permisos")
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "place-permissions-page.js") {
		t.Errorf("the page: %d %s", page.Code, page.Body.String())
	}
	if rec := bea.get("/app" + path + "/permisos"); rec.Code != http.StatusForbidden {
		t.Errorf("another person: %d", rec.Code)
	}
}

func TestEditingAPlaceAndItsHistory(t *testing.T) {
	e := newEnv(t)
	e.loadIDs()
	s := e.siteWithEditing()
	ana := s.as(s.signUp("Ana", "ana@example.com", "600000001", 11))
	bea := s.as(s.signUp("Bea", "bea@example.com", "600000002", 12))
	p := e.place("Cueva abierta", vis(public, public, public))
	if _, err := e.service.SetVisibility(context.Background(), p.ID, e.by, places.OpenVisibility); err != nil {
		t.Fatal(err)
	}
	path := "/lugares/" + slugAndID(p)

	form := ana.get(path + "/editar")
	if form.Code != http.StatusOK || !strings.Contains(form.Body.String(), `value="Cueva abierta"`) || !strings.Contains(form.Body.String(), `name="base"`) || !strings.Contains(form.Body.String(), "Una cueva **estrecha**") {
		t.Fatalf("the form: %d %s", form.Code, form.Body.String())
	}
	base := tokenAfter(form.Body.String(), `name="base" value="`)

	edit := func(who *editing, base, name, summary string) *httptest.ResponseRecorder {
		v := newPlaceForm(name, e.area)
		v.Set("base", base)
		v.Set("summary", summary)
		v.Set("description", "Texto nuevo de "+name)
		return who.post(path+"/editar", v)
	}
	// Ana and Bea open it at the same time; Ana saves first.
	saved := edit(ana, base, "Cueva abierta Ana", "Corrijo el nombre")
	if saved.Code != http.StatusSeeOther || !strings.HasSuffix(redirectedTo(saved), "?aviso=guardado") || !strings.HasPrefix(redirectedTo(saved), "/lugares/cueva-abierta-ana-") {
		t.Fatalf("saving: %d %q", saved.Code, redirectedTo(saved))
	}
	conflict := edit(bea, base, "Cueva abierta Bea", "")
	if conflict.Code != http.StatusConflict || !strings.Contains(conflict.Body.String(), "Otra persona ha cambiado este lugar") || !strings.Contains(conflict.Body.String(), `value="Cueva abierta Bea"`) {
		t.Fatalf("a conflict: %d %s", conflict.Code, conflict.Body.String())
	}
	// The form of the conflict carries the new revision: saving again is a decision.
	newBase := tokenAfter(conflict.Body.String(), `name="base" value="`)
	if newBase == base || newBase == "" {
		t.Fatalf("the form carries the revision: %q (was %q)", newBase, base)
	}
	if again := edit(bea, newBase, "Cueva abierta Bea", "Prefiero mi nombre"); again.Code != http.StatusSeeOther {
		t.Fatalf("saving again: %d", again.Code)
	}
	// No change at all.
	cur, _ := e.service.GetPlace(context.Background(), p.ID)
	latest, _ := e.service.LatestRevision(context.Background(), p.ID)
	same := newPlaceForm(cur.Name, e.area)
	same.Set("base", strconv.Itoa(latest))
	same.Set("description", "Texto nuevo de Cueva abierta Bea")
	if rec := bea.post(path+"/editar", same); rec.Code != http.StatusSeeOther || !strings.HasSuffix(redirectedTo(rec), "?aviso=igual") {
		t.Errorf("nothing changed: %d %q", rec.Code, redirectedTo(rec))
	}
	// A bad value.
	bad := newPlaceForm("Cueva", e.area)
	bad.Set("base", strconv.Itoa(latest))
	bad.Set("lat", "100")
	if rec := ana.post(path+"/editar", bad); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "las coordenadas") && !strings.Contains(rec.Body.String(), "Las coordenadas") {
		t.Errorf("a bad coordinate: %d %s", rec.Code, rec.Body.String())
	}

	// The history says who did what, and offers to restore any but the last version.
	hist := ana.get(path + "/historial")
	body := hist.Body.String()
	for _, want := range []string{"Versión 4", "Versión 3", "Ana", "Bea", "Corrijo el nombre", "Prefiero mi nombre", "<del>Cueva abierta</del>", "<ins>Cueva abierta Ana</ins>", "Restaurar esta versión"} {
		if !strings.Contains(body, want) {
			t.Errorf("the history lacks %q", want)
		}
	}
	if strings.Count(body, "Restaurar esta versión") != strings.Count(body, "<li>")-1 {
		t.Errorf("every version but the last can be restored: %d", strings.Count(body, "Restaurar esta versión"))
	}
	if strings.Contains(body, "visibilidad") || strings.Contains(body, "Visibilidad") {
		t.Error("the settings of the place are for the club")
	}

	// Restoring: version 2 (the first, which the place had before anybody edited it).
	latest, _ = e.service.LatestRevision(context.Background(), p.ID)
	restore := url.Values{"number": {"2"}, "base": {strconv.Itoa(latest)}, "summary": {"Vuelvo al principio"}}
	if rec := ana.post(path+"/restaurar", restore); rec.Code != http.StatusSeeOther || !strings.HasSuffix(redirectedTo(rec), "/historial") {
		t.Fatalf("restoring: %d %s", rec.Code, rec.Body.String())
	}
	got, _ := e.service.GetPlace(context.Background(), p.ID)
	if got.Name != "Cueva abierta" || *got.Description != "Una cueva **estrecha**.\n\n- primera sala\n- segunda sala" {
		t.Errorf("restored: %+v", got)
	}
	if rec := ana.post(path+"/restaurar", restore); rec.Code != http.StatusConflict {
		t.Errorf("restoring against an old revision: %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(ana.get(path+"/historial").Body.String(), "restauró la versión 2") {
		t.Error("the history says what was restored")
	}
	notes := strings.Join(s.notices.all(), "\n")
	for _, want := range []string{"Ana ha editado el lugar", "Bea ha editado el lugar", "Ana ha restaurado la versión 2"} {
		if !strings.Contains(notes, want) {
			t.Errorf("notices lack %q: %s", want, notes)
		}
	}
}

// Who may do what to a place depends on the place: closed to the person it is not there; a place that only
// the club edits is read-only for them, and still can be reported.
func TestWhatTheRegisteredMayDo(t *testing.T) {
	e := newEnv(t)
	e.loadIDs()
	s := e.siteWithEditing()
	ana := s.as(s.signUp("Ana", "ana@example.com", "600000001", 11))
	closed := e.place("Cueva cerrada", vis(club, club, club))
	readOnly := e.place("Cueva de solo lectura", vis(public, public, public))
	v := places.Visibility{Place: places.AudienceRegistered, Location: places.AudienceRegistered, Content: places.AudienceRegistered, Edit: places.AudiencePrivate}
	if _, err := e.service.SetVisibility(context.Background(), readOnly.ID, e.by, v); err != nil {
		t.Fatal(err)
	}

	for _, suffix := range []string{"", "/editar", "/historial", "/avisar"} {
		if rec := ana.get("/lugares/" + slugAndID(closed) + suffix); rec.Code != http.StatusNotFound {
			t.Errorf("a closed place%s: %d", suffix, rec.Code)
		}
	}
	for _, suffix := range []string{"/editar", "/restaurar", "/avisar"} {
		rec := ana.post("/lugares/"+slugAndID(closed)+suffix, url.Values{"reason": {"abc"}, "number": {"1"}, "base": {"1"}})
		if rec.Code != http.StatusNotFound {
			t.Errorf("posting to a closed place%s: %d", suffix, rec.Code)
		}
	}
	path := "/lugares/" + slugAndID(readOnly)
	if rec := ana.get(path + "/editar"); rec.Code != http.StatusForbidden {
		t.Errorf("a place only the club edits: %d", rec.Code)
	}
	if rec := ana.post(path+"/editar", newPlaceForm("Otro nombre", e.area)); rec.Code != http.StatusForbidden {
		t.Errorf("posting to it: %d", rec.Code)
	}
	page := ana.get(path).Body.String()
	// The links of a person who is signed in go to the application, whose own page sends to the plain one if there is no script.
	if !strings.Contains(page, `href="/app`+path+`/historial"`) || !strings.Contains(page, `href="/app`+path+`/avisar"`) {
		t.Errorf("the links go to the application: %s", page)
	}
	// The compass is offered next to the coordinates, to whoever is signed in (the page is for them), and not to anybody else.
	if !strings.Contains(page, `href="/app/brujula?lat=`) || !strings.Contains(page, `&amp;lugar=`) {
		t.Errorf("the coordinates have the way to the compass: %s", page)
	}
	if anonymous := s.as("").get(path).Body.String(); strings.Contains(anonymous, "/app/brujula") {
		t.Errorf("the compass is not offered to somebody who is not signed in: %s", anonymous)
	}
	if strings.Contains(page, "/editar") || !strings.Contains(page, "/historial") || !strings.Contains(page, "/avisar") {
		t.Errorf("the page offers the history and the report, not editing: %s", page)
	}
	if rec := ana.get(path + "/historial"); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "Restaurar") {
		t.Errorf("the history of a place she cannot edit: %d", rec.Code)
	}
	// A place of the club is not in the list either.
	if body := ana.get("/lugares.json").Body.String(); strings.Contains(body, "Cueva cerrada") || !strings.Contains(body, "Cueva de solo lectura") {
		t.Errorf("lugares.json: %s", body)
	}
	if body := s.as("").get("/lugares.json").Body.String(); strings.Contains(body, "Cueva de solo lectura") {
		t.Errorf("a place for the registered is not for anybody: %s", body)
	}
}

func TestReportingAPlace(t *testing.T) {
	e := newEnv(t)
	e.loadIDs()
	s := e.siteWithEditing()
	ana := s.as(s.signUp("Ana", "ana@example.com", "600000001", 11))
	p := e.place("Cueva abierta", vis(public, public, public))
	path := "/lugares/" + slugAndID(p) + "/avisar"

	if form := ana.get(path); form.Code != http.StatusOK || !strings.Contains(form.Body.String(), `name="reason"`) {
		t.Fatalf("the form: %d", form.Code)
	}
	if rec := ana.post(path, url.Values{"reason": {"x"}}); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "entre 3 y 1000") {
		t.Errorf("too short: %d", rec.Code)
	}
	rec := ana.post(path, url.Values{"reason": {"El texto es publicidad"}})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Hemos recibido tu aviso") {
		t.Fatalf("reporting: %d %s", rec.Code, rec.Body.String())
	}
	var reason string
	if err := e.tx.QueryRow(context.Background(), `SELECT reason FROM catalogue.place_reports WHERE place_id = $1`, p.ID).Scan(&reason); err != nil || reason != "El texto es publicidad" {
		t.Errorf("kept: %q %v", reason, err)
	}
	notes := s.notices.all()
	if len(notes) == 0 || !strings.Contains(notes[len(notes)-1], "Ana avisa de un problema") || !strings.Contains(notes[len(notes)-1], "El texto es publicidad") {
		t.Errorf("notices: %v", notes)
	}
}

func TestTheSiteWithoutEditingHasNoEditingPages(t *testing.T) {
	e := newEnv(t)
	s := e.siteWithAccounts(true)
	for _, path := range []string{"/lugares/nuevo", "/lugares/cueva-1/editar", "/lugares/cueva-1/historial"} {
		if rec := s.get(path); rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d", path, rec.Code)
		}
	}
	if rec := s.get("/lugares.json"); rec.Code != http.StatusOK {
		t.Errorf("the data of the map is always there: %d", rec.Code)
	}
}

// The pages of the application about a place (editing, history, report) are shells: they need the same account and
// the same rights as the pages of the server that do the same, carry the place and their script, and their content
// policy lets the script ask the API of the site and nobody else.
// appJS is the address of a script of the application, under the version of the scripts.
func appJS(name string) string { return "/static/js/" + publicsite.JSVersion() + "/app/" + name }

func TestThePagesOfTheApplicationAboutAPlace(t *testing.T) {
	e := newEnv(t)
	e.loadIDs()
	s := e.siteWithEditing()
	open := e.place("Cueva abierta", places.OpenVisibility)
	readOnly := e.place("Cueva de solo lectura", vis(public, public, public))
	v := places.Visibility{Place: places.AudienceRegistered, Location: places.AudienceRegistered, Content: places.AudienceRegistered, Edit: places.AudiencePrivate}
	if _, err := e.service.SetVisibility(context.Background(), readOnly.ID, e.by, v); err != nil {
		t.Fatal(err)
	}
	closed := e.place("Cueva cerrada", vis(club, club, club))
	pages := []struct {
		suffix, script     string
		needsEdit, withMap bool
	}{
		{"", "place-page.js", false, true},
		{"/editar", "place-edit-page.js", true, false},
		{"/historial", "place-history-page.js", false, false},
		{"/avisar", "place-report-page.js", false, false},
	}
	ana := s.as(s.signUp("Ana", "ana@example.com", "600000001", 11))
	for _, pg := range pages {
		app := func(p places.Place) string { return "/app/lugares/" + slugAndID(p) + pg.suffix }
		if rec := s.get(app(open)); rec.Code != http.StatusSeeOther || redirectedTo(rec) != "/entrar" {
			t.Errorf("%s signed out: %d %q", pg.suffix, rec.Code, redirectedTo(rec))
		}
		rec := ana.get(app(open))
		body := rec.Body.String()
		if rec.Code != http.StatusOK || !strings.Contains(body, fmt.Sprintf(`data-place-id="%d"`, open.ID)) ||
			!strings.Contains(body, `src="`+appJS(pg.script)+`"`) || !strings.Contains(body, `<meta name="robots" content="noindex">`) {
			t.Errorf("%s: the shell: %d %s", pg.suffix, rec.Code, body)
		}
		if !strings.Contains(body, `href="/lugares/`+slugAndID(open)+pg.suffix+`">usar la página sencilla`) {
			t.Errorf("%s: with no script it points to the plain page: %s", pg.suffix, body)
		}
		csp := rec.Header().Get("Content-Security-Policy")
		for _, want := range []string{"script-src 'self'", "connect-src 'self'", "default-src 'none'", "frame-ancestors 'none'"} {
			if !strings.Contains(csp, want) {
				t.Errorf("%s: policy %q lacks %q", pg.suffix, csp, want)
			}
		}
		if strings.Contains(csp, "unsafe") || (!pg.withMap && strings.Contains(csp, "http")) {
			t.Errorf("%s: policy %q lets in what it should not", pg.suffix, csp)
		}
		if pg.withMap != strings.Contains(body, `src="/static/vendor/leaflet/leaflet.js"`) {
			t.Errorf("%s: Leaflet is loaded only by the page that draws a map", pg.suffix)
		}
		if r := ana.get(app(closed)); r.Code != http.StatusNotFound {
			t.Errorf("%s: a closed place: %d", pg.suffix, r.Code)
		}
		want := http.StatusOK
		if pg.needsEdit {
			want = http.StatusForbidden
		}
		if r := ana.get(app(readOnly)); r.Code != want {
			t.Errorf("%s: a place only the club edits: %d, want %d", pg.suffix, r.Code, want)
		}
	}

	// Their scripts are served as scripts, and every one that a page loads is there.
	for _, js := range []string{"place-page.js", "place-view.js", "place-info.js", "rich-text.js", "files.js", "files-view.js", "place-edit-page.js", "place-history-page.js",
		"place-report-page.js", "place-editor.js", "place-form.js", "history-view.js", "report-view.js", "place-history.js", "dom.js",
		"messages.js", "site-host.js"} {
		if r := ana.get(appJS(js)); r.Code != http.StatusOK || !strings.Contains(r.Header().Get("Content-Type"), "javascript") {
			t.Errorf("%s: %d %q", js, r.Code, r.Header().Get("Content-Type"))
		}
	}
}

// The page of the application that lists the places is a shell for the people who are signed in: it loads Leaflet and its
// script, and its policy lets the maps ask for tiles from the three providers and the script ask the site's own API.
func TestThePageOfTheApplicationThatListsThePlaces(t *testing.T) {
	e := newEnv(t)
	e.loadIDs()
	s := e.siteWithEditing()
	if rec := s.get("/app/lugares"); rec.Code != http.StatusSeeOther || redirectedTo(rec) != "/entrar" {
		t.Errorf("signed out: %d %q", rec.Code, redirectedTo(rec))
	}
	ana := s.as(s.signUp("Ana", "ana@example.com", "600000001", 11))
	rec := ana.get("/app/lugares")
	body := rec.Body.String()
	for _, want := range []string{`src="` + appJS("places-page.js") + `"`, `src="/static/vendor/leaflet/leaflet.js"`, `<meta name="robots" content="noindex">`} {
		if !strings.Contains(body, want) {
			t.Errorf("the shell lacks %q: %d %s", want, rec.Code, body)
		}
	}
	if strings.Contains(body, "site-map.js") {
		t.Errorf("the maps of the other pages are not loaded: %s", body)
	}
	csp := rec.Header().Get("Content-Security-Policy")
	for _, want := range []string{"script-src 'self'", "connect-src 'self'", "https://tile.openstreetmap.org", "https://www.ign.es", "https://server.arcgisonline.com"} {
		if !strings.Contains(csp, want) {
			t.Errorf("policy %q lacks %q", csp, want)
		}
	}
	if strings.Contains(csp, "unsafe") {
		t.Errorf("policy %q", csp)
	}
	for _, js := range []string{"places-page.js", "places-view.js", "places-list.js"} {
		if r := ana.get(appJS(js)); r.Code != http.StatusOK {
			t.Errorf("%s: %d", js, r.Code)
		}
	}
}

func TestThePageOfTheApplicationThatAddsAPlace(t *testing.T) {
	e := newEnv(t)
	e.loadIDs()
	s := e.siteWithEditing()
	if rec := s.get("/app/lugares/nuevo"); rec.Code != http.StatusSeeOther || redirectedTo(rec) != "/entrar" {
		t.Errorf("signed out: %d %q", rec.Code, redirectedTo(rec))
	}
	ana := s.as(s.signUp("Ana", "ana@example.com", "600000001", 11))
	rec := ana.get("/app/lugares/nuevo")
	body := rec.Body.String()
	for _, want := range []string{`src="` + appJS("place-new-page.js") + `"`, `<meta name="robots" content="noindex">`, `href="/lugares/nuevo"`} {
		if !strings.Contains(body, want) {
			t.Errorf("the shell lacks %q: %d %s", want, rec.Code, body)
		}
	}
	if strings.Contains(body, "leaflet") {
		t.Errorf("the form of a new place draws no map: %s", body)
	}
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self'") || strings.Contains(csp, "unsafe") {
		t.Errorf("policy %q", csp)
	}
	if r := ana.get(appJS("place-new-page.js")); r.Code != http.StatusOK {
		t.Errorf("place-new-page.js: %d", r.Code)
	}
}

// The compass is a page of the application: a shell for the people who are signed in, with no map and no call to the API, whose
// script does the rest in the browser; the point comes in the address.
func TestTheCompassIsAPageOfTheApplication(t *testing.T) {
	e := newEnv(t)
	e.loadIDs()
	s := e.siteWithEditing()
	if rec := s.as("").get("/app/brujula?lat=40&lon=-3"); rec.Code != http.StatusSeeOther || redirectedTo(rec) != "/entrar" {
		t.Errorf("signed out: %d %q", rec.Code, redirectedTo(rec))
	}
	ana := s.as(s.signUp("Ana", "ana@example.com", "600000001", 11))
	rec := ana.get("/app/brujula?lat=40&lon=-3&nombre=Cueva")
	body := rec.Body.String()
	for _, want := range []string{`src="` + appJS("compass-page.js") + `"`, `<meta name="robots" content="noindex">`} {
		if rec.Code != http.StatusOK || !strings.Contains(body, want) {
			t.Errorf("the shell lacks %q: %d %s", want, rec.Code, body)
		}
	}
	if strings.Contains(body, "leaflet") {
		t.Errorf("the compass draws no map: %s", body)
	}
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self'") || strings.Contains(csp, "unsafe") {
		t.Errorf("policy %q", csp)
	}
	for _, js := range []string{"compass-page.js", "compass-view.js", "compass.js"} {
		if r := ana.get(appJS(js)); r.Code != http.StatusOK {
			t.Errorf("%s: %d", js, r.Code)
		}
	}
	if r := ana.get("/static/js/" + publicsite.JSVersion() + "/shared/bearing.js"); r.Code != http.StatusOK {
		t.Errorf("bearing.js: %d", r.Code)
	}
}

// The systems of cavities, the reference data and the zones are pages of the application: shells for the people who are signed in, the
// page of a system with the map.
func TestTheSystemsArePagesOfTheApplication(t *testing.T) {
	e := newEnv(t)
	e.loadIDs()
	s := e.siteWithEditing()
	for _, path := range []string{"/app/sistemas", "/app/sistemas/3", "/app/catalogos", "/app/zonas"} {
		if rec := s.as("").get(path); rec.Code != http.StatusSeeOther || redirectedTo(rec) != "/entrar" {
			t.Errorf("%s signed out: %d %q", path, rec.Code, redirectedTo(rec))
		}
	}
	ana := s.as(s.signUp("Ana", "ana@example.com", "600000001", 11))
	for path, c := range map[string]struct {
		script string
		map_   bool
	}{"/app/sistemas": {"systems-page.js", false}, "/app/sistemas/3": {"system-page.js", true}, "/app/catalogos": {"catalogue-page.js", false}, "/app/zonas": {"zones-page.js", false}} {
		rec := ana.get(path)
		body := rec.Body.String()
		if rec.Code != http.StatusOK || !strings.Contains(body, `src="`+appJS(c.script)+`"`) || !strings.Contains(body, `<meta name="robots" content="noindex">`) {
			t.Errorf("%s: %d %s", path, rec.Code, body)
		}
		if strings.Contains(body, "leaflet") != c.map_ {
			t.Errorf("%s: the map is only in the page of a system", path)
		}
		if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self'") || strings.Contains(csp, "unsafe") {
			t.Errorf("%s policy %q", path, csp)
		}
	}
	for _, js := range []string{"systems-page.js", "systems-view.js", "systems.js", "system-page.js", "system-view.js", "details-view.js", "catalogue-page.js", "catalogue-view.js", "catalogue.js", "zones-page.js", "zones-view.js"} {
		if r := ana.get(appJS(js)); r.Code != http.StatusOK {
			t.Errorf("%s: %d", js, r.Code)
		}
	}
}

// The home page has the points of OpenStreetMap on its map only for a person who is signed in (the script then asks for them).
func TestTheHomePageOffersOpenStreetMapToThePeopleWhoAreSignedIn(t *testing.T) {
	e := newEnv(t)
	e.loadIDs()
	s := e.siteWithEditing()
	if body := s.as("").get("/").Body.String(); strings.Contains(body, "data-osm") {
		t.Errorf("a visitor is offered the points of OpenStreetMap: %s", body)
	}
	ana := s.as(s.signUp("Ana", "ana@example.com", "600000001", 11))
	if body := ana.get("/").Body.String(); !strings.Contains(body, `class="home" data-osm`) {
		t.Errorf("a person who is signed in is not offered them: %s", body)
	}
	for _, js := range []string{"osm-layer.js", "map-search.js", "site-host.js"} {
		if r := ana.get("/static/js/app/" + js); r.Code != http.StatusOK {
			t.Errorf("%s: %d", js, r.Code)
		}
	}
}
