package places_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/cespedes/cuevasysimas/internal/places"
	"github.com/cespedes/cuevasysimas/internal/testutil"
)

func call(mux *http.ServeMux, method, path, token string) int {
	req := httptest.NewRequest(method, path, strings.NewReader("{}"))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec.Code
}

// outsiders: a person of an organization that is not trusted (a group and the same roles as the club's admin),
// and a person that an issuer vouches for with no group at all.
func (e *env) otherOrg(roles ...string) string {
	var known bool
	if err := e.tx.QueryRow(context.Background(), `SELECT EXISTS (SELECT 1 FROM catalogue.issuers WHERE issuer = 'other-org')`).Scan(&known); err != nil {
		e.t.Fatal(err)
	}
	if !known {
		var account int64
		if err := e.tx.QueryRow(context.Background(), `INSERT INTO catalogue.accounts (kind, display_name) VALUES ('service', 'Otra organización') RETURNING id`).Scan(&account); err != nil {
			e.t.Fatal(err)
		}
		if _, err := e.tx.Exec(context.Background(), `INSERT INTO catalogue.issuers (issuer, account_id) VALUES ('other-org', $1)`, account); err != nil {
			e.t.Fatal(err)
		}
	}
	return testutil.TokenForOrganization(e.resolver, e.other.user.ID, "other-org", []string{"g"}, roles...)
}

// What the people of the trusted issuers may use and the rest may not: the parts of the API that have no rules
// per place (the reference data and the zones that exist). Whoever is vouched for with a group may read the
// catalogue, the systems and the mirror, and make places.
func TestRoutesByWhoMayUseThem(t *testing.T) {
	e := newEnv(t)
	other := e.otherOrg("admin", "board")
	noGroup := testutil.TokenWithoutGroup(e.resolver, e.member.user.ID, "admin")

	trustedOnly := []struct{ method, path string }{
		{"POST", "/api/v1/places/types"},
		{"PUT", "/api/v1/places/geologies/987654"},
		{"DELETE", "/api/v1/places/subtypes/987654"},
	}
	for _, r := range trustedOnly {
		if got := call(e.mux, r.method, r.path, other); got != http.StatusForbidden {
			t.Errorf("an admin of another organization: %s %s = %d, want 403", r.method, r.path, got)
		}
		if got := call(e.mux, r.method, r.path, e.admin.token); got == http.StatusForbidden || got == http.StatusUnauthorized {
			t.Errorf("an admin of a trusted issuer: %s %s = %d", r.method, r.path, got)
		}
	}
	// The reference data is read by anybody vouched for with a group, and places are made by them.
	for _, r := range []struct{ method, path string }{
		{"GET", "/api/v1/places"}, {"GET", "/api/v1/places/types"}, {"GET", "/api/v1/places/subtypes"},
		{"GET", "/api/v1/places/geologies"}, {"GET", "/api/v1/places/refs?ids=1"},
		{"GET", "/api/v1/systems"},
	} {
		if got := call(e.mux, r.method, r.path, other); got != http.StatusOK {
			t.Errorf("a person of another organization: %s %s = %d, want 200", r.method, r.path, got)
		}
	}
	// With no group the API has nothing to say, whatever roles the issuer gives them.
	for _, r := range []struct{ method, path string }{{"GET", "/api/v1/places"}, {"POST", "/api/v1/places"}, {"GET", "/api/v1/places/types"}} {
		if got := call(e.mux, r.method, r.path, noGroup); got != http.StatusForbidden {
			t.Errorf("no group: %s %s = %d, want 403", r.method, r.path, got)
		}
	}
	for _, path := range []string{"/api/v1/places", "/api/v1/systems"} {
		if got := call(e.mux, "GET", path, ""); got != http.StatusUnauthorized {
			t.Errorf("no token: GET %s = %d, want 401", path, got)
		}
	}
}

// isForClients says whether a route is one of those that a client uses for what is not a change of a place
// (the names of the places it keeps, and the references): they ask who may know the place themselves.
func isForClients(line string) bool {
	for _, handler := range []string{"h.refs", "h.addReference", "h.removeReference"} {
		if strings.Contains(line, handler+")") {
			return true
		}
	}
	return false
}

// A route added without its gate would open to anybody: every route of the handler asks for who is signed in,
// every route that is about one place (to read a part of it, change it or manage it) goes through the guard
// that asks the place, and every route about one system (but the reading of it, which redacts it) goes through
// the guard that asks the system.
func TestEveryRouteHasItsGate(t *testing.T) {
	src, err := os.ReadFile("handler.go")
	if err != nil {
		t.Fatal(err)
	}
	routes := regexp.MustCompile(`(?m)^\s*mux\.Handle\(.*$`).FindAllString(string(src), -1)
	if len(routes) < 30 {
		t.Fatalf("found only %d routes in handler.go: has the way they are registered changed?", len(routes))
	}
	about := regexp.MustCompile(`/api/v1/places/\{id\}`)
	for _, line := range routes {
		trimmed := strings.TrimSpace(line)
		if !strings.Contains(line, "a.Protect(") && !strings.Contains(line, "a.ProtectTrusted(") && !strings.Contains(line, "a.ProtectTrustedOrModerators(") && !strings.Contains(line, "a.ProtectPeople(") && !strings.Contains(line, "a.ProtectMembersOrModerators(") {
			t.Errorf("a route that does not ask who is signed in: %s", trimmed)
		}
		if !strings.Contains(line, "h.gate(") && !isForClients(line) && !strings.Contains(line, `"GET /api/v1/me"`) {
			t.Errorf("a route without the gate: %s", trimmed)
		}
		// What is open to the people who registered in the site is the places and their points and files, each
		// by what the place says, and who is asking: never the systems, the mirror, the zones that exist, the
		// reference data that is changed, what a client keeps of a place, or how open a place is.
		if strings.Contains(line, "a.ProtectPeople(") {
			path := regexp.MustCompile(`"[A-Z]+ ([^"]+)"`).FindStringSubmatch(line)[1]
			// The list of the systems (to say which one a cavity is in) and how open a place is (for whoever manages it, which a
			// person of the site who made a place does not: only the moderators do) are the exceptions.
			// The systems are read by them (each as they may see its cavities) and changed by the members and the moderators only.
			isGet := strings.HasPrefix(line[strings.Index(line, `"`):], `"GET `)
			clientOnly := strings.Contains(path, "/references") ||
				(strings.Contains(path, "/settings") && !strings.HasSuffix(path, "/settings/visibility")) ||
				strings.Contains(path, "/refs") || (strings.Contains(path, "/systems") && !isGet)
			reference := regexp.MustCompile(`^/api/v1/places/(types|subtypes|geologies)`).MatchString(path)
			if clientOnly || (reference && !strings.HasPrefix(line[strings.Index(line, `"`):], `"GET `)) ||
				(!strings.HasPrefix(path, "/api/v1/places") && path != "/api/v1/me" && !strings.HasPrefix(path, "/api/v1/systems")) {
				t.Errorf("a route that is open to the people of the site and should not be: %s", trimmed)
			}
		}
		// The members and the moderators are for what changes the systems: nothing else is for the moderators
		// that is not for any person of the site.
		if strings.Contains(line, "a.ProtectMembersOrModerators(") {
			path := regexp.MustCompile(`"([A-Z]+) ([^"]+)"`).FindStringSubmatch(line)
			isSystem := strings.HasPrefix(path[2], "/api/v1/systems") && path[1] != "GET"
			if !isSystem {
				t.Errorf("a route open to the moderators of the site and should not be: %s", trimmed)
			}
		}
		// The moderators of the site also pass for the reference data (and the zones, in their own package): nothing else.
		if strings.Contains(line, "a.ProtectTrustedOrModerators(") && !regexp.MustCompile(`"(POST|PUT|DELETE) /api/v1/places/(types|subtypes|geologies)`).MatchString(line) {
			t.Errorf("a route open to the moderators of the site and should not be: %s", trimmed)
		}
		if strings.Contains(line, "/api/v1/systems/{id}") && !strings.Contains(line, `"GET /api/v1/systems/{id}"`) && !strings.Contains(line, "h.guardSystem(") {
			t.Errorf("a route about a system that does not ask the system: %s", trimmed)
		}
		// The place of the path: its own reading is redacted by the handler (GET /places/{id}), the clients'
		// routes ask for themselves, and everything else asks the place.
		if about.MatchString(line) && !isForClients(line) && !strings.Contains(line, `"GET /api/v1/places/{id}"`) && !strings.Contains(line, "h.guard(") {
			t.Errorf("a route about a place that does not ask the place: %s", trimmed)
		}
	}
}

// Who changes something is an account of the catalogue, made the first time they act and not before:
// the places keep its id, and show its name.
func TestAuthorsAreCatalogueAccounts(t *testing.T) {
	e := newEnv(t)
	count := func(subject string) int {
		var n int
		if err := e.tx.QueryRow(t.Context(), `
			SELECT count(*) FROM catalogue.account_identities WHERE issuer = 'katiuskas-intranet' AND subject = $1`,
			subject).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	// Reading makes no account.
	status(t, e.json("GET", "/api/v1/places", e.member.token, nil), http.StatusOK)
	if count(e.member.user.Subject) != 0 {
		t.Fatal("somebody who has only read has no account")
	}

	p := e.newPlace(e.cavidad, "Cueva de la cuenta", nil)
	e.notifier.wait(t)
	if count(e.member.user.Subject) != 1 {
		t.Fatal("the first change makes the account")
	}
	if p.CreatedBy != e.member.user.Login || p.UpdatedBy != e.member.user.Login {
		t.Errorf("the author is shown by the name of the account: %q %q, want %q", p.CreatedBy, p.UpdatedBy, e.member.user.Login)
	}
	var kind, name string
	if err := e.tx.QueryRow(t.Context(), `
		SELECT a.kind, a.display_name FROM catalogue.places p JOIN catalogue.accounts a ON a.id = p.created_by WHERE p.id = $1`,
		p.ID).Scan(&kind, &name); err != nil || kind != "person" || name != e.member.user.Login {
		t.Errorf("created_by is the id of a person's account: %q %q %v", kind, name, err)
	}

	// The same person is the same account, and another is another; the name follows the issuer's.
	e.newPlace(e.cavidad, "Otra cueva", nil)
	e.notifier.wait(t)
	var accounts int
	if err := e.tx.QueryRow(t.Context(), `SELECT count(*) FROM catalogue.accounts WHERE kind = 'person'`).Scan(&accounts); err != nil {
		t.Fatal(err)
	}
	if accounts != 1 {
		t.Errorf("one person, one account: %d", accounts)
	}
	// An edit that changes nothing makes no revision, so it does not make its author the last one to have changed
	// the place: this one changes the name.
	changed := e.json("PUT", placePath(p, ""), e.board.token, body(e.cavidad, "Cueva de la cuenta, renombrada", nil))
	status(t, changed, http.StatusOK)
	if got := decode[places.Place](t, changed); got.CreatedBy != e.member.user.Login || got.UpdatedBy != e.board.user.Login {
		t.Errorf("created by the member, changed by the board member: %q %q", got.CreatedBy, got.UpdatedBy)
	}
}
