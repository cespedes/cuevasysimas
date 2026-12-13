package moderation_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/cespedes/cuevasysimas/internal/access"
	"github.com/cespedes/cuevasysimas/internal/accounts"
	"github.com/cespedes/cuevasysimas/internal/moderation"
	"github.com/cespedes/cuevasysimas/internal/people"
	"github.com/cespedes/cuevasysimas/internal/places"
	"github.com/cespedes/cuevasysimas/internal/testutil"
)

type notifier struct {
	mu   sync.Mutex
	sent []string
}

func (n *notifier) Send(_ context.Context, text string) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.sent = append(n.sent, text)
	return nil
}

type noMail struct{}

func (noMail) Send(context.Context, string, string, string) error { return nil }

type env struct {
	t        *testing.T
	tx       pgx.Tx
	mux      *http.ServeMux
	site     testutil.FakeSite
	places   *places.Service
	people   *people.Service
	notifier *notifier
	// who: sessions of the site (a moderator, an ordinary person, the one who abuses) and a token of an admin of a client.
	moderator, ana, vandal string
	vandalID               int64
	admin, member          string
}

func newEnv(t *testing.T) *env {
	t.Helper()
	tx := testutil.NewTx(t)
	authenticator, resolver := testutil.NewTestAuthenticator()
	site := testutil.NewTestSite(authenticator)
	storage, err := places.NewStorage(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	placesService := places.NewService(places.NewRepository(tx), storage, accounts.NewService(accounts.NewRepository(tx)))
	peopleService := people.NewService(tx, people.Config{SiteURL: "https://example.test", DefaultCountry: "34"}, noMail{}, nil)
	n := &notifier{}
	mux := http.NewServeMux()
	moderation.NewHandler(placesService, peopleService, authenticator, n).RegisterRoutes(mux)
	e := &env{t: t, tx: tx, mux: mux, site: site, places: placesService, people: peopleService, notifier: n}
	e.moderator = site.Session(t, tx, "Moda", true)
	e.ana = site.Session(t, tx, "Ana", false)
	e.vandal = site.Session(t, tx, "Vandal", false)
	e.vandalID = e.accountOf("Vandal")
	for _, name := range []string{"Moda", "Ana", "Vandal"} {
		// They are people of the site (the moderator holds the role too).
		if _, err := tx.Exec(context.Background(), `INSERT INTO catalogue.people (account_id, email, phone, telegram_user_id, moderator) VALUES ($1, $2, $3, $4, $5)`,
			e.accountOf(name), strings.ToLower(name)+"@example.test", "34600"+fmt.Sprint(len(name)*111111), int64(len(name))*1000, name == "Moda"); err != nil {
			t.Fatal(err)
		}
	}
	e.admin = testutil.TokenFor(resolver, testutil.NewPerson(t).ID, "admin")
	e.member = testutil.TokenFor(resolver, testutil.NewPerson(t).ID, "member")
	return e
}

func (e *env) accountOf(name string) int64 {
	var id int64
	if err := e.tx.QueryRow(context.Background(), `SELECT id FROM catalogue.accounts WHERE display_name = $1`, name).Scan(&id); err != nil {
		e.t.Fatal(err)
	}
	return id
}

// do asks as somebody: a token (a client's person) or the cookie of the site.
func (e *env) do(method, path, who string, body any) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	if strings.HasPrefix(who, "site-session-") {
		req.AddCookie(&http.Cookie{Name: testutil.SiteCookie, Value: who})
		if method != http.MethodGet {
			req.Header.Set("Origin", testutil.SiteOrigin)
		}
	} else if who != "" {
		req.Header.Set("Authorization", "Bearer "+who)
	}
	rec := httptest.NewRecorder()
	e.mux.ServeHTTP(rec, req)
	return rec
}

func status(t *testing.T, rec *httptest.ResponseRecorder, want int) {
	t.Helper()
	if rec.Code != want {
		t.Fatalf("expected %d, got %d: %s", want, rec.Code, rec.Body.String())
	}
}

func codeOf(t *testing.T, rec *httptest.ResponseRecorder, want int, code string) {
	t.Helper()
	status(t, rec, want)
	if !strings.Contains(rec.Body.String(), `"code":"`+code+`"`) {
		t.Fatalf("expected code %q: %s", code, rec.Body.String())
	}
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return v
}

// place makes a place as an account, open as the site makes them.
func (e *env) place(by int64, name string) places.Place {
	e.t.Helper()
	var typeID, areaID int64
	if err := e.tx.QueryRow(context.Background(), `SELECT id FROM catalogue.place_types WHERE name = 'Refugio'`).Scan(&typeID); err != nil {
		e.t.Fatal(err)
	}
	if err := e.tx.QueryRow(context.Background(), `SELECT id FROM catalogue.areas WHERE kind = 'Municipio' AND name = 'Valdemanco'`).Scan(&areaID); err != nil {
		e.t.Fatal(err)
	}
	lat, lon := 40.8, -3.6
	p, err := e.places.CreatePlace(context.Background(), by, places.Input{TypeID: typeID, Name: name, AreaID: areaID, Lat: &lat, Lon: &lon, Visibility: &places.OpenVisibility})
	if err != nil {
		e.t.Fatal(err)
	}
	return p
}

func TestOnlyModeratorsModerate(t *testing.T) {
	e := newEnv(t)
	for _, r := range []struct{ method, path string }{
		{"GET", "/api/v1/moderation/reports"},
		{"POST", "/api/v1/moderation/reports/1/close"},
		{"GET", "/api/v1/moderation/changes"},
		{"GET", fmt.Sprintf("/api/v1/moderation/people/%d", e.vandalID)},
		{"POST", fmt.Sprintf("/api/v1/moderation/people/%d/suspend", e.vandalID)},
		{"POST", fmt.Sprintf("/api/v1/moderation/people/%d/reinstate", e.vandalID)},
		{"POST", fmt.Sprintf("/api/v1/moderation/people/%d/undo", e.vandalID)},
	} {
		codeOf(t, e.do(r.method, r.path, "", nil), http.StatusUnauthorized, "unauthorized")
		for name, who := range map[string]string{"a person of the site": e.ana, "a member of a client": e.member} {
			if rec := e.do(r.method, r.path, who, map[string]any{}); rec.Code != http.StatusForbidden {
				t.Errorf("%s %s as %s: %d, want 403", r.method, r.path, name, rec.Code)
			}
		}
	}
	// What a moderator does with the cookie has to come from the site, as everything that changes something.
	req := httptest.NewRequest("POST", fmt.Sprintf("/api/v1/moderation/people/%d/suspend", e.vandalID), strings.NewReader(`{"reason":"abuso"}`))
	req.AddCookie(&http.Cookie{Name: testutil.SiteCookie, Value: e.moderator})
	req.Header.Set("Origin", "https://evil.example")
	rec := httptest.NewRecorder()
	e.mux.ServeHTTP(rec, req)
	status(t, rec, http.StatusForbidden)
}

func TestReports(t *testing.T) {
	e := newEnv(t)
	p := e.place(e.accountOf("Ana"), "Refugio Uno")
	if err := e.places.Report(context.Background(), p.ID, e.vandalID, "Esto está mal"); err != nil {
		t.Fatal(err)
	}
	type report struct {
		ID         int64  `json:"id"`
		PlaceName  string `json:"place_name"`
		Reporter   string `json:"reporter"`
		Reason     string `json:"reason"`
		Open       bool   `json:"open"`
		Resolution string `json:"resolution"`
	}
	for _, who := range []string{e.moderator, e.admin} { // the admin of a trusted client moderates too
		list := decode[[]report](t, e.do("GET", "/api/v1/moderation/reports", who, nil))
		if len(list) != 1 || list[0].PlaceName != "Refugio Uno" || list[0].Reporter != "Vandal" || list[0].Reason != "Esto está mal" || !list[0].Open {
			t.Fatalf("open reports: %+v", list)
		}
	}
	id := decode[[]report](t, e.do("GET", "/api/v1/moderation/reports", e.moderator, nil))[0].ID
	codeOf(t, e.do("GET", "/api/v1/moderation/reports?state=other", e.moderator, nil), http.StatusBadRequest, "invalid_state")
	codeOf(t, e.do("POST", fmt.Sprintf("/api/v1/moderation/reports/%d/close", id), e.moderator, map[string]any{"note": strings.Repeat("x", 501)}),
		http.StatusBadRequest, "invalid_resolution")
	status(t, e.do("POST", fmt.Sprintf("/api/v1/moderation/reports/%d/close", id), e.moderator, map[string]any{"note": "Corregido"}), http.StatusNoContent)
	codeOf(t, e.do("POST", fmt.Sprintf("/api/v1/moderation/reports/%d/close", id), e.moderator, nil), http.StatusNotFound, "not_found")
	if open := decode[[]report](t, e.do("GET", "/api/v1/moderation/reports", e.moderator, nil)); len(open) != 0 {
		t.Errorf("nothing open: %+v", open)
	}
	closed := decode[[]report](t, e.do("GET", "/api/v1/moderation/reports?state=closed", e.moderator, nil))
	if len(closed) != 1 || closed[0].Open || closed[0].Resolution != "Corregido" {
		t.Errorf("closed: %+v", closed)
	}
}

func TestSuspendingAndUndoing(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	p := e.place(e.accountOf("Ana"), "Refugio Dos")
	// The vandal changes the name of Ana's place.
	input := places.Input{TypeID: p.TypeID, Name: "VANDALISMO", AreaID: p.AreaID, Lat: &p.Lat, Lon: &p.Lon}
	vandalViewer := access.Viewer{Issuer: access.SiteIssuer, Subject: "site-Vandal", Name: "Vandal"}
	base := p.Revision
	if _, err := e.places.Edit(ctx, p.ID, e.vandalID, vandalViewer, places.Edit{Base: base, Input: input, Summary: "x"}); err != nil {
		t.Fatal(err)
	}
	changes := decode[[]struct {
		PlaceName string `json:"place_name"`
		Author    string `json:"author"`
		Kind      string `json:"kind"`
	}](t, e.do("GET", fmt.Sprintf("/api/v1/moderation/changes?account=%d", e.vandalID), e.moderator, nil))
	if len(changes) != 1 || changes[0].PlaceName != "VANDALISMO" || changes[0].Author != "Vandal" {
		t.Fatalf("changes of the vandal: %+v", changes)
	}
	codeOf(t, e.do("GET", "/api/v1/moderation/changes?account=x", e.moderator, nil), http.StatusBadRequest, "invalid_id")
	if all := decode[[]map[string]any](t, e.do("GET", "/api/v1/moderation/changes", e.moderator, nil)); len(all) < 1 {
		t.Errorf("the latest changes: %v", all)
	}

	url := fmt.Sprintf("/api/v1/moderation/people/%d", e.vandalID)
	prof := decode[map[string]any](t, e.do("GET", url, e.moderator, nil))
	if prof["name"] != "Vandal" || prof["site"] != true || prof["suspended"] != false || prof["moderator"] != false {
		t.Errorf("profile: %v", prof)
	}
	codeOf(t, e.do("GET", "/api/v1/moderation/people/999999999", e.moderator, nil), http.StatusNotFound, "not_found")

	// Undo: the place goes back, and the answer says it; the hours are one of the windows.
	codeOf(t, e.do("POST", url+"/undo", e.moderator, map[string]any{"hours": 5}), http.StatusBadRequest, "invalid_hours")
	res := decode[struct {
		Restored []struct {
			PlaceID   int64  `json:"place_id"`
			PlaceName string `json:"place_name"`
		} `json:"restored"`
		Skipped []any `json:"skipped"`
	}](t, e.do("POST", url+"/undo", e.moderator, map[string]any{"hours": 24}))
	if len(res.Restored) != 1 || res.Restored[0].PlaceID != p.ID || res.Restored[0].PlaceName != "Refugio Dos" || len(res.Skipped) != 0 {
		t.Errorf("undone: %+v", res)
	}

	// Suspend: it needs a reason; a moderator cannot be suspended; whoever is not of the site cannot either.
	codeOf(t, e.do("POST", url+"/suspend", e.moderator, map[string]any{"reason": "x"}), http.StatusBadRequest, "invalid_reason")
	codeOf(t, e.do("POST", fmt.Sprintf("/api/v1/moderation/people/%d/suspend", e.accountOf("Moda")), e.moderator, map[string]any{"reason": "por probar"}),
		http.StatusConflict, "is_moderator")
	status(t, e.do("POST", url+"/suspend", e.moderator, map[string]any{"reason": "Vandalismo repetido"}), http.StatusNoContent)
	prof = decode[map[string]any](t, e.do("GET", url, e.admin, nil))
	if prof["suspended"] != true || prof["reason"] != "Vandalismo repetido" || prof["suspended_by"] != "Moda" {
		t.Errorf("suspended: %v", prof)
	}
	status(t, e.do("POST", url+"/reinstate", e.moderator, nil), http.StatusNoContent)
	if prof = decode[map[string]any](t, e.do("GET", url, e.moderator, nil)); prof["suspended"] != false {
		t.Errorf("reinstated: %v", prof)
	}
	var outsider int64
	if err := e.tx.QueryRow(ctx, `INSERT INTO catalogue.accounts (kind, display_name) VALUES ('person', 'Fuera') RETURNING id`).Scan(&outsider); err != nil {
		t.Fatal(err)
	}
	codeOf(t, e.do("POST", fmt.Sprintf("/api/v1/moderation/people/%d/suspend", outsider), e.moderator, map[string]any{"reason": "no es del sitio"}),
		http.StatusConflict, "not_a_site_person")
}

// Everything that is registered here is for moderators only: a route that does not ask for it would be open to anybody
// who signs in.
func TestEveryRouteAsksForAModerator(t *testing.T) {
	src, err := os.ReadFile("handler.go")
	if err != nil {
		t.Fatal(err)
	}
	routes := regexp.MustCompile(`(?m)^\s*route\("[A-Z]+ /api/v1/moderation/.*$`).FindAllString(string(src), -1)
	if len(routes) != 7 {
		t.Fatalf("found %d routes: has the way they are registered changed?", len(routes))
	}
	if !strings.Contains(string(src), "a.ProtectPeople(h.moderatorOnly(fn))") {
		t.Error("the routes are not protected as moderators' ones")
	}
}
