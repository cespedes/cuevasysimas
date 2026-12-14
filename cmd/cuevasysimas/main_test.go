package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/cespedes/cuevasysimas/internal/access"
	"github.com/cespedes/cuevasysimas/internal/accounts"
	"github.com/cespedes/cuevasysimas/internal/assertion"
	"github.com/cespedes/cuevasysimas/internal/config"
	"github.com/cespedes/cuevasysimas/internal/publicsite"
	"github.com/cespedes/cuevasysimas/internal/testutil"
)

type healthy struct{}

func (healthy) Ping(context.Context) error { return nil }

// client is a client of the catalogue as the tests play it: it holds the private key that it signs with, and
// its public one is registered in the database.
type client struct {
	t      *testing.T
	tx     pgx.Tx
	priv   ed25519.PrivateKey
	router http.Handler
}

func newClient(t *testing.T, siteURL string) *client {
	t.Helper()
	tx := testutil.NewTx(t)
	ctx := context.Background()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if err := accounts.NewService(accounts.NewRepository(tx)).RegisterIssuer(ctx, testutil.IntranetIssuer, "Club Katiuskas intranet", pub); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		PlaceFilesRoot: t.TempDir(), NominatimURL: "off", PublicSiteURL: siteURL,
		PublicSiteLegalName: "Proyecto", PublicSiteLegalAddress: "Calle Falsa 1", PublicSiteLegalEmail: "hola@cuevasysimas.es",
	}
	router, err := buildRouter(cfg, tx, healthy{}, nil)
	if err != nil {
		t.Fatalf("buildRouter: %v", err)
	}
	return &client{t: t, tx: tx, priv: priv, router: router}
}

// seeded are the ids of the seeded type Cavidad, its subtype Cueva and the municipality of Valdemanco.
func (c *client) seeded() (typeID, subtypeID, areaID int64) {
	c.t.Helper()
	ctx := context.Background()
	for _, q := range []struct {
		sql string
		to  *int64
	}{
		{`SELECT id FROM catalogue.place_types WHERE name = 'Cavidad'`, &typeID},
		{`SELECT id FROM catalogue.place_subtypes WHERE name = 'Cueva'`, &subtypeID},
		{`SELECT id FROM catalogue.areas WHERE name = 'Valdemanco' LIMIT 1`, &areaID},
	} {
		if err := c.tx.QueryRow(ctx, q.sql).Scan(q.to); err != nil {
			c.t.Fatal(err)
		}
	}
	return
}

// assertion signs what the client says of a person, as the intranet will for each request of a member.
func (c *client) assertion(subject, name string, groups, roles []string, lifetime time.Duration) string {
	c.t.Helper()
	now := time.Now()
	token, err := assertion.Sign(c.priv, assertion.Claims{
		Issuer: testutil.IntranetIssuer, Subject: subject, Name: name, Groups: groups, Roles: roles,
		IssuedAt: now.Unix(), ExpiresAt: now.Add(lifetime).Unix(),
	})
	if err != nil {
		c.t.Fatal(err)
	}
	return token
}

func (c *client) member(name string) string {
	return c.assertion("subject-of-"+name, name, []string{testutil.ClubGroup}, []string{"member"}, 5*time.Minute)
}

func (c *client) do(method, host, path, token string, body any) *httptest.ResponseRecorder {
	c.t.Helper()
	var reader *strings.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		reader = strings.NewReader(string(b))
	} else {
		reader = strings.NewReader("")
	}
	req := httptest.NewRequest(method, "http://"+host+path, reader)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	c.router.ServeHTTP(rec, req)
	return rec
}

// The contract, end to end through the real router and the real signature check: what a client may do with an
// assertion, and what it may not.
func TestAClientActsWithSignedAssertions(t *testing.T) {
	c := newClient(t, "https://cuevasysimas.es")
	const api = "api.cuevasysimas.test"

	typeID, subtypeID, areaID := c.seeded()
	place := map[string]any{"type_id": typeID, "subtype_id": subtypeID, "area_id": areaID, "name": "Cueva del contrato", "lat": 40.85, "lon": -3.65}

	// No assertion, one signed with a key that is not the issuer's, one that has expired, one about a person in
	// no group: refused, each in its own way.
	if rec := c.do("POST", api, "/api/v1/places", "", place); rec.Code != http.StatusUnauthorized {
		t.Errorf("no assertion: %d, want 401", rec.Code)
	}
	_, other, _ := ed25519.GenerateKey(rand.Reader)
	forged, _ := assertion.Sign(other, assertion.Claims{Issuer: testutil.IntranetIssuer, Subject: "x", Name: "x", Groups: []string{testutil.ClubGroup},
		IssuedAt: time.Now().Unix(), ExpiresAt: time.Now().Add(time.Minute).Unix()})
	if rec := c.do("POST", api, "/api/v1/places", forged, place); rec.Code != http.StatusUnauthorized {
		t.Errorf("a forged assertion: %d, want 401", rec.Code)
	}
	stale := c.assertion("subject-of-ana", "ana", []string{testutil.ClubGroup}, nil, -time.Hour)
	if rec := c.do("POST", api, "/api/v1/places", stale, place); rec.Code != http.StatusUnauthorized {
		t.Errorf("an expired assertion: %d, want 401", rec.Code)
	}
	nobody := c.assertion("subject-of-eve", "eve", nil, []string{"admin"}, 5*time.Minute)
	if rec := c.do("POST", api, "/api/v1/places", nobody, place); rec.Code != http.StatusForbidden {
		t.Errorf("a person in no group: %d, want 403", rec.Code)
	}

	// A member of the club creates a place; the catalogue makes an account for them and shows their name.
	rec := c.do("POST", api, "/api/v1/places", c.member("ana"), place)
	if rec.Code != http.StatusCreated {
		t.Fatalf("a member creates a place: %d %s", rec.Code, rec.Body.String())
	}
	var created struct {
		ID        int64  `json:"id"`
		CreatedBy string `json:"created_by"`
		Vis       struct {
			Place string `json:"place"`
		} `json:"visibility"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.CreatedBy != "ana" || created.Vis.Place != "private" {
		t.Errorf("created by the name the issuer gave, and closed: %+v", created)
	}

	// The roles are the issuer's word: a member may not manage the types of place, an admin may.
	if rec := c.do("POST", api, "/api/v1/places/types", c.member("ana"), map[string]any{"name": "Mirador"}); rec.Code != http.StatusForbidden {
		t.Errorf("a member managing types: %d, want 403", rec.Code)
	}
	admin := c.assertion("subject-of-juan", "juan", []string{testutil.ClubGroup}, []string{"admin"}, 5*time.Minute)
	if rec := c.do("POST", api, "/api/v1/places/types", admin, map[string]any{"name": "Mirador"}); rec.Code != http.StatusCreated {
		t.Errorf("an admin managing types: %d %s", rec.Code, rec.Body.String())
	}

	// The client says that it uses the place: it is not deleted until it says it does not.
	ref := fmt.Sprintf("/api/v1/places/%d/references/activity-1", created.ID)
	if rec := c.do("PUT", api, ref, c.member("ana"), nil); rec.Code != http.StatusNoContent {
		t.Fatalf("a reference: %d %s", rec.Code, rec.Body.String())
	}
	del := fmt.Sprintf("/api/v1/places/%d", created.ID)
	if rec := c.do("DELETE", api, del, admin, nil); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "place_in_use") {
		t.Errorf("a place that is used: %d %s", rec.Code, rec.Body.String())
	}
	if rec := c.do("GET", api, "/api/v1/places/refs?ids="+fmt.Sprint(created.ID), c.member("ana"), nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Cueva del contrato") {
		t.Errorf("the names of the places a client keeps: %d %s", rec.Code, rec.Body.String())
	}
	_ = c.do("DELETE", api, ref, c.member("ana"), nil)
	if rec := c.do("DELETE", api, del, admin, nil); rec.Code != http.StatusNoContent {
		t.Errorf("a place that is no longer used: %d", rec.Code)
	}
}

// The public face, in the same process: anybody reads what is public and the member sees the club's; the
// pages answer only the host of the site.
func TestThePublicFaceAnswersAnybody(t *testing.T) {
	c := newClient(t, "https://cuevasysimas.es")
	const host = "cuevasysimas.es"

	typeID, subtypeID, areaID := c.seeded()
	rec := c.do("POST", host, "/api/v1/places", c.member("ana"), map[string]any{"type_id": typeID, "subtype_id": subtypeID, "area_id": areaID, "name": "Cueva reservada", "lat": 40.85, "lon": -3.65})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}

	if rec := c.do("GET", host, "/api/v1/public/places", "", nil); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "Cueva reservada") {
		t.Errorf("the public list does not have a closed place: %d %s", rec.Code, rec.Body.String())
	}
	if rec := c.do("GET", host, "/api/v1/public/places", c.member("ana"), nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Cueva reservada") {
		t.Errorf("a member sees it: %d %s", rec.Code, rec.Body.String())
	}
	if rec := c.do("GET", host, "/", "", nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Cuevas y simas") || strings.Contains(rec.Body.String(), "Cueva reservada") {
		t.Errorf("the home page: %d", rec.Code)
	}
	if rec := c.do("GET", host, "/robots.txt", "", nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Sitemap: https://cuevasysimas.es/sitemap.xml") {
		t.Errorf("robots.txt: %d %s", rec.Code, rec.Body.String())
	}
	if rec := c.do("GET", "other.example", "/", "", nil); rec.Code != http.StatusNotFound {
		t.Errorf("the same page on another host: %d, want 404", rec.Code)
	}
	if rec := c.do("GET", host, "/api/v1/health", "", nil); rec.Code != http.StatusOK {
		t.Errorf("health: %d", rec.Code)
	}
}

// An address for the site that is not an address stops the start, and none leaves the site off.
func TestThePublicSiteAddress(t *testing.T) {
	tx := testutil.NewTx(t)
	bad := config.Config{PlaceFilesRoot: t.TempDir(), NominatimURL: "off", PublicSiteURL: "cuevasysimas.es"}
	if _, err := buildRouter(bad, tx, healthy{}, nil); err == nil {
		t.Error("an address that is not like https://cuevasysimas.es must stop the start")
	}
	off, err := buildRouter(config.Config{PlaceFilesRoot: t.TempDir(), NominatimURL: "off"}, tx, healthy{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	off.ServeHTTP(rec, httptest.NewRequest("GET", "http://cuevasysimas.es/", nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("a server with no site address has no site: %d", rec.Code)
	}
}

// The accounts of the site are wired when the bot is configured, and only then: the registration bot runs
// beside the server, the pages of the accounts exist, and an assertion that claims to come from the
// catalogue's own issuer is refused whatever it says.
func TestTheAccountsAreWiredWhenTheBotIsConfigured(t *testing.T) {
	tx := testutil.NewTx(t)
	cfg := config.Config{
		PlaceFilesRoot: t.TempDir(), NominatimURL: "off", PublicSiteURL: "https://cuevasysimas.es",
		RegistrationBotToken: "123:abc", RegistrationBotUsername: "cuevasysimas_bot", RegistrationOpen: true, PhoneDefaultCountry: "34",
	}
	a, err := buildApp(cfg, tx, healthy{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(a.workers) != 1 {
		t.Fatalf("the registration bot is the one worker: %d", len(a.workers))
	}
	req := httptest.NewRequest(http.MethodGet, "https://cuevasysimas.es/registro", nil)
	req.RemoteAddr = "192.0.2.1:1"
	rec := httptest.NewRecorder()
	a.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Registrarse") {
		t.Errorf("the registration page: %d", rec.Code)
	}
	// Editing comes with the accounts: signed out, the page to add a place asks to sign in.
	req = httptest.NewRequest(http.MethodGet, "https://cuevasysimas.es/lugares/nuevo", nil)
	req.RemoteAddr = "192.0.2.1:1"
	rec = httptest.NewRecorder()
	a.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/entrar" {
		t.Errorf("adding a place signed out: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	req = httptest.NewRequest(http.MethodGet, "https://cuevasysimas.es/registro", nil)
	req.RemoteAddr = "192.0.2.1:1"

	// Without the bot there are no accounts and nothing runs beside the server.
	cfg.RegistrationBotToken, cfg.RegistrationBotUsername, cfg.RegistrationOpen = "", "", false
	a, err = buildApp(cfg, tx, healthy{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	a.router.ServeHTTP(rec, req)
	if len(a.workers) != 0 || rec.Code != http.StatusNotFound {
		t.Errorf("no bot, no accounts: %d workers, page %d", len(a.workers), rec.Code)
	}
}

func TestAnAssertionOfTheCataloguesOwnIssuerIsRefused(t *testing.T) {
	c := newClient(t, "")
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	token, err := assertion.Sign(priv, assertion.Claims{
		Issuer: access.SiteIssuer, Subject: "whoever", Name: "Intruso", Groups: []string{testutil.ClubGroup},
		IssuedAt: time.Now().Unix(), ExpiresAt: time.Now().Add(time.Minute).Unix(),
	})
	if err != nil {
		t.Fatal(err)
	}
	rec := c.do(http.MethodGet, "api.test", "/api/v1/places", token, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("an assertion that says it comes from the site's own issuer: %d", rec.Code)
	}
}

// Another organization is a client like the first: it registers its own key, its people make places that only
// they see (the first club's members do not, for all that the club runs the catalogue), and the reference
// data, which is for the trusted issuers, is refused to it until it is trusted.
func TestAnotherOrganizationIsAnotherClient(t *testing.T) {
	c := newClient(t, "")
	ctx := context.Background()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if err := accounts.NewService(accounts.NewRepository(c.tx)).RegisterIssuer(ctx, "cuevas-del-norte", "Grupo del Norte", pub); err != nil {
		t.Fatal(err)
	}
	north := func(name string, roles ...string) string {
		now := time.Now()
		token, err := assertion.Sign(priv, assertion.Claims{
			Issuer: "cuevas-del-norte", Subject: "norte-" + name, Name: name, Groups: []string{"socios"}, Roles: roles,
			IssuedAt: now.Unix(), ExpiresAt: now.Add(5 * time.Minute).Unix(),
		})
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	typeID, subtypeID, areaID := c.seeded()
	api := "api.test"
	rec := c.do("POST", api, "/api/v1/places", north("marta"), map[string]any{
		"type_id": typeID, "subtype_id": subtypeID, "area_id": areaID, "name": "Sima del Norte", "lat": 43.0, "lon": -5.0,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("a person of another organization makes a place: %d %s", rec.Code, rec.Body.String())
	}
	var made struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &made); err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/api/v1/places/%d", made.ID)
	if rec := c.do("GET", api, path, north("pedro"), nil); rec.Code != http.StatusOK {
		t.Errorf("their colleague sees it: %d", rec.Code)
	}
	if rec := c.do("GET", api, path, c.member("ana"), nil); rec.Code != http.StatusNotFound {
		t.Errorf("a member of the first club does not: %d", rec.Code)
	}
	if rec := c.do("GET", api, path, c.assertion("subject-of-juan", "juan", []string{testutil.ClubGroup}, []string{"admin"}, 5*time.Minute), nil); rec.Code != http.StatusOK {
		t.Errorf("a moderator of the catalogue sees every place: %d", rec.Code)
	}
	// Their board manages it, though nobody is an admin of the first club's.
	if rec := c.do("DELETE", api, path, north("pedro"), nil); rec.Code != http.StatusForbidden {
		t.Errorf("a colleague deleting it: %d, want 403", rec.Code)
	}
	for _, p := range []string{"/api/v1/systems", "/api/v1/osm/elements?bbox=42,-6,44,-4"} {
		if rec := c.do("GET", api, p, north("marta", "admin"), nil); rec.Code != http.StatusOK {
			t.Errorf("GET %s by an admin of an organization that is not trusted: %d, want 200", p, rec.Code)
		}
	}
	if rec := c.do("POST", api, "/api/v1/places/types", north("marta", "admin"), map[string]any{"name": "Fuente"}); rec.Code != http.StatusForbidden {
		t.Errorf("a type of place by the admin of another organization: %d, want 403", rec.Code)
	}
	if rec := c.do("DELETE", api, path, north("marta", "board"), nil); rec.Code != http.StatusNoContent {
		t.Errorf("their board deleting it: %d, want 204", rec.Code)
	}
}

// A person who registered in the site uses the API from their browser, with the cookie of their session: the
// composition knows them by it, as a registered person (they are in no group), from the site's own origin and
// from nowhere else.
func TestAPersonOfTheSiteUsesTheAPIWithTheirSession(t *testing.T) {
	tx := testutil.NewTx(t)
	ctx := context.Background()
	cfg := config.Config{
		PlaceFilesRoot: t.TempDir(), NominatimURL: "off", PublicSiteURL: "https://cuevasysimas.es",
		RegistrationBotToken: "123:abc", RegistrationBotUsername: "cuevasysimas_bot", RegistrationOpen: true, PhoneDefaultCountry: "34",
	}
	a, err := buildApp(cfg, tx, healthy{}, nil)
	if err != nil {
		t.Fatal(err)
	}

	var account int64
	var subject string
	if err := tx.QueryRow(ctx, `INSERT INTO catalogue.accounts (kind, display_name) VALUES ('person', 'Ana') RETURNING id`).Scan(&account); err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRow(ctx, `INSERT INTO catalogue.people (account_id, email, phone, telegram_user_id)
		VALUES ($1, 'ana@example.com', '600000001', 11) RETURNING subject::text`, account).Scan(&subject); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO catalogue.account_identities (issuer, subject, account_id) VALUES ($1, $2, $3)`, access.SiteIssuer, subject, account); err != nil {
		t.Fatal(err)
	}
	const session = "a-session-of-the-site"
	sum := sha256.Sum256([]byte(session))
	if _, err := tx.Exec(ctx, `INSERT INTO catalogue.sessions (token_hash, account_id, expires_at) VALUES ($1, $2, now() + interval '1 hour')`, sum[:], account); err != nil {
		t.Fatal(err)
	}

	do := func(method, path, cookie, origin string, body any) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req := httptest.NewRequest(method, "https://cuevasysimas.es"+path, &buf)
		req.RemoteAddr = "192.0.2.1:1"
		req.Header.Set("Content-Type", "application/json")
		if cookie != "" {
			req.AddCookie(&http.Cookie{Name: publicsite.SessionCookie, Value: cookie})
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		rec := httptest.NewRecorder()
		a.router.ServeHTTP(rec, req)
		return rec
	}

	rec := do(http.MethodGet, "/api/v1/me", session, "", nil)
	var me struct {
		Name string `json:"name"`
		Kind string `json:"kind"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &me); err != nil || rec.Code != http.StatusOK || me.Kind != "registered" || me.Name != "Ana" {
		t.Fatalf("who the session is: %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Header().Get("Vary"), "Cookie") {
		t.Errorf("the answer depends on the cookie: Vary %q", rec.Header().Get("Vary"))
	}
	if rec := do(http.MethodGet, "/api/v1/me", "another-session", "", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("a session that does not exist: %d", rec.Code)
	}

	var typeID, subtypeID, areaID int64
	for sql, to := range map[string]*int64{
		`SELECT id FROM catalogue.place_types WHERE name = 'Cavidad'`:      &typeID,
		`SELECT id FROM catalogue.place_subtypes WHERE name = 'Cueva'`:     &subtypeID,
		`SELECT id FROM catalogue.areas WHERE name = 'Valdemanco' LIMIT 1`: &areaID,
	} {
		if err := tx.QueryRow(ctx, sql).Scan(to); err != nil {
			t.Fatal(err)
		}
	}
	place := map[string]any{"type_id": typeID, "subtype_id": subtypeID, "area_id": areaID, "name": "Cueva de Ana", "lat": 40.5, "lon": -3.7}
	if rec := do(http.MethodPost, "/api/v1/places", session, "", place); rec.Code != http.StatusForbidden {
		t.Errorf("a change with no origin: %d", rec.Code)
	}
	if rec := do(http.MethodPost, "/api/v1/places", session, "https://evil.example", place); rec.Code != http.StatusForbidden {
		t.Errorf("a change from another site: %d", rec.Code)
	}
	if rec := do(http.MethodPost, "/api/v1/places", session, "https://cuevasysimas.es", place); rec.Code != http.StatusCreated {
		t.Errorf("a change from the site: %d %s", rec.Code, rec.Body.String())
	}
	// The clients' parts are not for them.
	if rec := do(http.MethodGet, "/api/v1/systems", session, "", nil); rec.Code != http.StatusOK {
		t.Errorf("the list of systems is open to them, to say which one a cavity is in: %d", rec.Code)
	}
	if rec := do(http.MethodGet, "/api/v1/systems/1", session, "", nil); rec.Code != http.StatusNotFound {
		t.Errorf("a system that is not there for them is not found: %d", rec.Code)
	}
	if rec := do(http.MethodPost, "/api/v1/systems", session, "https://cuevasysimas.es", map[string]any{"name": "Uno"}); rec.Code != http.StatusForbidden {
		t.Errorf("creating a system is for the clients: %d", rec.Code)
	}
	if rec := do(http.MethodGet, "/api/v1/osm/search?q=honda", session, "", nil); rec.Code != http.StatusOK {
		t.Errorf("the mirror of OpenStreetMap is open to them: %d", rec.Code)
	}
	if rec := do(http.MethodGet, "/api/v1/areas/geocode?q=valdemanco", session, "", nil); rec.Code != http.StatusOK {
		t.Errorf("looking for a place by name is open to them: %d", rec.Code)
	}
	if rec := do(http.MethodGet, "/api/v1/areas/locate?lat=40.5&lon=-3.7", session, "", nil); rec.Code != http.StatusForbidden {
		t.Errorf("locating a point sends its coordinates out, so it is for the members of the clients: %d", rec.Code)
	}
}
