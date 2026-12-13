package publicsite_test

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/cespedes/cuevasysimas/internal/places"
)

// makeModerator makes the person with that session a moderator, as the command moderator does.
func (s *editing) makeModerator(email string) {
	s.t.Helper()
	if _, err := s.people.SetModerator(context.Background(), email, true); err != nil {
		s.t.Fatal(err)
	}
}

// accountID is the id of a person's account, which is what the moderators' addresses carry.
func (s *editing) accountID(email string) int64 {
	s.t.Helper()
	var id int64
	if err := s.e.tx.QueryRow(context.Background(), `SELECT account_id FROM catalogue.people WHERE email = $1`, email).Scan(&id); err != nil {
		s.t.Fatal(err)
	}
	return id
}

// rename edits the name of a place through the form, as the person would.
func (s *editing) rename(who *editing, p places.Place, name string) {
	s.t.Helper()
	path := "/lugares/" + slugAndID(p)
	form := who.get(path + "/editar")
	base := tokenAfter(form.Body.String(), `name="base" value="`)
	v := newPlaceForm(name, s.e.area)
	v.Set("base", base)
	v.Set("description", "Una cueva **estrecha**.\n\n- primera sala\n- segunda sala")
	if rec := who.post(path+"/editar", v); rec.Code != http.StatusSeeOther {
		s.t.Fatalf("renaming to %q: %d %s", name, rec.Code, rec.Body.String())
	}
}

func openPlace(t *testing.T, e *env, name string) places.Place {
	t.Helper()
	p := e.place(name, places.OpenVisibility)
	if _, err := e.service.SetVisibility(context.Background(), p.ID, e.by, places.OpenVisibility); err != nil {
		t.Fatal(err)
	}
	return p
}

// The pages of moderation are for the moderators: nobody else finds them, and nobody makes themselves one.
func TestModerationIsForModerators(t *testing.T) {
	e := newEnv(t)
	e.loadIDs()
	s := e.siteWithEditing()
	ana := s.as(s.signUp("Ana", "ana@example.com", "600000001", 11))
	s.signUp("Mod", "mod@example.com", "600000002", 12)
	s.makeModerator("mod@example.com")
	anaID := s.accountID("ana@example.com")

	paths := []string{"/moderacion", "/moderacion?ver=cambios", "/moderacion/personas/" + strconv.FormatInt(anaID, 10)}
	posts := []string{"/moderacion/avisos/1/cerrar", "/moderacion/personas/" + strconv.FormatInt(anaID, 10) + "/suspender",
		"/moderacion/personas/" + strconv.FormatInt(anaID, 10) + "/reactivar", "/moderacion/personas/" + strconv.FormatInt(anaID, 10) + "/deshacer"}
	for _, path := range paths {
		if rec := s.as("").get(path); rec.Code != http.StatusSeeOther || redirectedTo(rec) != "/entrar" {
			t.Errorf("GET %s signed out: %d %q", path, rec.Code, redirectedTo(rec))
		}
		if rec := ana.get(path); rec.Code != http.StatusNotFound {
			t.Errorf("GET %s as a person who is not a moderator: %d", path, rec.Code)
		}
	}
	for _, path := range posts {
		if rec := s.as("").post(path, url.Values{}); rec.Code != http.StatusSeeOther || redirectedTo(rec) != "/entrar" {
			t.Errorf("POST %s signed out: %d %q", path, rec.Code, redirectedTo(rec))
		}
		if rec := ana.post(path, url.Values{"hours": {"24"}, "reason": {"porque sí"}}); rec.Code != http.StatusNotFound {
			t.Errorf("POST %s as a person who is not a moderator: %d", path, rec.Code)
		}
	}
	if body := ana.get("/").Body.String(); strings.Contains(body, "/moderacion") {
		t.Error("the header of an ordinary person does not link to the moderation")
	}
	if ana.get("/cuenta").Code != http.StatusOK {
		t.Error("an ordinary person still has her account")
	}
}

// A report is read, closed with a note, and then is in the list of the closed.
func TestReadingAndClosingReports(t *testing.T) {
	e := newEnv(t)
	e.loadIDs()
	s := e.siteWithEditing()
	ana := s.as(s.signUp("Ana", "ana@example.com", "600000001", 11))
	mod := s.as(s.signUp("Mod", "mod@example.com", "600000002", 12))
	s.makeModerator("mod@example.com")
	p := openPlace(t, e, "Cueva abierta")
	path := "/lugares/" + slugAndID(p)

	if body := mod.get("/").Body.String(); !strings.Contains(body, `href="/app/moderacion"`) {
		t.Error("the header of a moderator links to the moderation of the application")
	}
	if body := mod.get("/moderacion").Body.String(); !strings.Contains(body, "No hay avisos pendientes") || strings.Contains(body, "Moderación (") {
		t.Errorf("no reports: %s", body)
	}
	if rec := ana.post(path+"/avisar", url.Values{"reason": {"Es <script>alert(1)</script> publicidad"}}); rec.Code != http.StatusOK {
		t.Fatalf("reporting: %d %s", rec.Code, rec.Body.String())
	}

	body := mod.get("/moderacion").Body.String()
	for _, want := range []string{"Moderación (1)", "Avisos abiertos (1)", "Cueva abierta", "Ana", "Es &lt;script&gt;alert(1)&lt;/script&gt; publicidad", "Cerrar aviso", path + "/historial"} {
		if !strings.Contains(body, want) {
			t.Errorf("the open reports lack %q: %s", want, body)
		}
	}
	if strings.Contains(body, "<script>alert") {
		t.Error("what a person wrote is escaped")
	}
	reportID := tokenAfter(body, `/moderacion/avisos/`)
	if reportID = strings.TrimSuffix(reportID, "/cerrar"); reportID == "" {
		t.Fatalf("no form to close it: %s", body)
	}

	if rec := mod.do(http.MethodPost, "/moderacion/avisos/"+reportID+"/cerrar", url.Values{}, "https://evil.example"); rec.Code != http.StatusForbidden {
		t.Errorf("from another site: %d", rec.Code)
	}
	if rec := mod.post("/moderacion/avisos/"+reportID+"/cerrar", url.Values{"note": {strings.Repeat("x", 501)}}); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("a long note: %d", rec.Code)
	}
	if rec := mod.post("/moderacion/avisos/"+reportID+"/cerrar", url.Values{"note": {"Es verdad: ya lo he corregido"}}); rec.Code != http.StatusSeeOther || redirectedTo(rec) != "/moderacion" {
		t.Fatalf("closing: %d %q", rec.Code, redirectedTo(rec))
	}
	if rec := mod.post("/moderacion/avisos/"+reportID+"/cerrar", url.Values{}); rec.Code != http.StatusNotFound {
		t.Errorf("closing twice: %d", rec.Code)
	}
	if rec := mod.post("/moderacion/avisos/abc/cerrar", url.Values{}); rec.Code != http.StatusBadRequest {
		t.Errorf("a bad address: %d", rec.Code)
	}
	if body := mod.get("/moderacion").Body.String(); !strings.Contains(body, "No hay avisos pendientes") || strings.Contains(body, "Moderación (") {
		t.Errorf("none waits: %s", body)
	}
	closed := mod.get("/moderacion?ver=cerrados").Body.String()
	if !strings.Contains(closed, "Es verdad: ya lo he corregido") || !strings.Contains(closed, "por Mod") {
		t.Errorf("the closed reports: %s", closed)
	}
}

// Against somebody who abuses the site: see what they did, undo it across places, suspend them, and take it back.
func TestUndoingAndSuspendingAPerson(t *testing.T) {
	e := newEnv(t)
	e.loadIDs()
	s := e.siteWithEditing()
	ana := s.as(s.signUp("Ana", "ana@example.com", "600000001", 11))
	mod := s.as(s.signUp("Mod", "mod@example.com", "600000002", 12))
	s.makeModerator("mod@example.com")
	p1, p2 := openPlace(t, e, "Cueva abierta"), openPlace(t, e, "Sima abierta")
	s.rename(ana, p1, "VENDO PISOS")
	s.rename(ana, p2, "VENDO PISOS TAMBIÉN")
	anaID := strconv.FormatInt(s.accountID("ana@example.com"), 10)
	modID := strconv.FormatInt(s.accountID("mod@example.com"), 10)
	person := "/moderacion/personas/" + anaID

	changes := mod.get("/moderacion?ver=cambios").Body.String()
	for _, want := range []string{"VENDO PISOS", "VENDO PISOS TAMBIÉN", person} {
		if !strings.Contains(changes, want) {
			t.Errorf("the latest changes lack %q: %s", want, changes)
		}
	}
	page := mod.get(person).Body.String()
	for _, want := range []string{"<h1>Ana</h1>", "Deshacer", "Suspender la cuenta", "Cuenta registrada en el sitio", "VENDO PISOS"} {
		if !strings.Contains(page, want) {
			t.Errorf("the page of the person lacks %q: %s", want, page)
		}
	}
	if strings.Contains(page, "ana@example.com") || strings.Contains(page, "600000001") {
		t.Error("a moderator is not shown the contact data of the people")
	}
	if rec := mod.get("/moderacion/personas/987654"); rec.Code != http.StatusNotFound {
		t.Errorf("nobody: %d", rec.Code)
	}

	// Undo: both places go back, as new versions in their history.
	if rec := mod.post(person+"/deshacer", url.Values{"hours": {"5"}}); rec.Code != http.StatusBadRequest {
		t.Errorf("a window that is not offered: %d", rec.Code)
	}
	rec := mod.post(person+"/deshacer", url.Values{"hours": {"24"}})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "2 lugares restaurados") {
		t.Fatalf("undoing: %d %s", rec.Code, rec.Body.String())
	}
	for _, name := range []string{"Cueva abierta", "Sima abierta"} {
		found := false
		list, _ := e.service.ListPlaces(context.Background())
		for _, it := range list {
			found = found || it.Name == name
		}
		if !found {
			t.Errorf("%q is back", name)
		}
	}
	if hist := mod.get("/lugares/" + slugAndID(p1) + "/historial").Body.String(); !strings.Contains(hist, "Cambios deshechos por moderación") || !strings.Contains(hist, "Mod") {
		t.Errorf("the history says who undid it: %s", hist)
	}
	// Doing it again finds nothing left to restore.
	if rec := mod.post(person+"/deshacer", url.Values{"hours": {"24"}}); !strings.Contains(rec.Body.String(), "0 lugares restaurados") {
		t.Errorf("again: %s", rec.Body.String())
	}

	// Suspend: it needs a reason; a moderator cannot be suspended.
	if rec := mod.post(person+"/suspender", url.Values{"reason": {"x"}}); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("without a reason: %d", rec.Code)
	}
	if rec := mod.post("/moderacion/personas/"+modID+"/suspender", url.Values{"reason": {"un motivo"}}); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "moderador no se puede suspender") {
		t.Errorf("a moderator: %d %s", rec.Code, rec.Body.String())
	}
	if rec := mod.post(person+"/suspender", url.Values{"reason": {"Publicidad en los textos"}}); rec.Code != http.StatusSeeOther || redirectedTo(rec) != person {
		t.Fatalf("suspending: %d %s", rec.Code, rec.Body.String())
	}
	if rec := ana.get("/cuenta"); rec.Code != http.StatusSeeOther || redirectedTo(rec) != "/entrar" {
		t.Errorf("her session is closed: %d %q", rec.Code, redirectedTo(rec))
	}
	if rec := ana.post("/lugares/"+slugAndID(p1)+"/avisar", url.Values{"reason": {"algo"}}); rec.Code != http.StatusSeeOther || redirectedTo(rec) != "/entrar" {
		t.Errorf("she does nothing: %d", rec.Code)
	}
	page = mod.get(person).Body.String()
	for _, want := range []string{"cuenta suspendida", "Publicidad en los textos", "Reactivar la cuenta"} {
		if !strings.Contains(page, want) {
			t.Errorf("the suspended page lacks %q", want)
		}
	}
	if strings.Contains(page, "Suspender la cuenta") {
		t.Error("a suspended account is not offered to be suspended again")
	}
	// She cannot ask for a link either, and nothing says why.
	before := s.mail.count()
	s.as("").post("/entrar", url.Values{"email": {"ana@example.com"}})
	if s.mail.count() != before {
		t.Error("no link for a suspended person")
	}

	if rec := mod.post(person+"/reactivar", url.Values{}); rec.Code != http.StatusSeeOther || redirectedTo(rec) != person {
		t.Fatalf("reinstating: %d", rec.Code)
	}
	if strings.Contains(mod.get(person).Body.String(), "cuenta suspendida") {
		t.Error("reinstated")
	}

	notes := strings.Join(s.notices.all(), "\n")
	for _, want := range []string{"Mod ha deshecho los cambios de Ana", "Mod ha suspendido a Ana: Publicidad en los textos", "Mod ha reactivado a Ana"} {
		if !strings.Contains(notes, want) {
			t.Errorf("the notices lack %q: %s", want, notes)
		}
	}
}

// The moderation page of the application is the shell that the pages of the server are: only for moderators, with the
// policy of the application and no map.
func TestTheModerationPageOfTheApplicationIsForModerators(t *testing.T) {
	e := newEnv(t)
	e.loadIDs()
	s := e.siteWithEditing()
	ana := s.as(s.signUp("Ana", "ana@example.com", "600000001", 11))
	mod := s.as(s.signUp("Mod", "mod@example.com", "600000002", 12))
	s.makeModerator("mod@example.com")
	if rec := s.as("").get("/app/moderacion"); rec.Code != http.StatusSeeOther || redirectedTo(rec) != "/entrar" {
		t.Errorf("signed out: %d %q", rec.Code, redirectedTo(rec))
	}
	if rec := ana.get("/app/moderacion"); rec.Code != http.StatusNotFound {
		t.Errorf("a person who is not a moderator: %d", rec.Code)
	}
	rec := mod.get("/app/moderacion")
	body := rec.Body.String()
	for _, want := range []string{`src="/static/js/app/moderation-page.js"`, `<meta name="robots" content="noindex">`, `href="/moderacion"`} {
		if !strings.Contains(body, want) {
			t.Errorf("the shell lacks %q: %d %s", want, rec.Code, body)
		}
	}
	if strings.Contains(body, "leaflet") {
		t.Errorf("the moderation draws no map: %s", body)
	}
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self'") || strings.Contains(csp, "unsafe") {
		t.Errorf("policy %q", csp)
	}
	for _, js := range []string{"moderation-page.js", "moderation-view.js", "moderation.js"} {
		if r := mod.get("/static/js/app/" + js); r.Code != http.StatusOK {
			t.Errorf("%s: %d", js, r.Code)
		}
	}
}
