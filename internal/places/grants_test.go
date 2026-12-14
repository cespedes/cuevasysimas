package places_test

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/cespedes/cuevasysimas/internal/places"
	"github.com/cespedes/cuevasysimas/internal/testutil"
)

func grantsPath(p places.Place) string { return placePath(p, "/settings/grants") }

func listed(t *testing.T, e *env, token string) []string {
	t.Helper()
	var names []string
	for _, it := range decode[[]places.ListItem](t, e.json("GET", "/api/v1/places", token, nil)) {
		names = append(names, it.Name)
	}
	return names
}

// The club is one organization among others: what a place is granted to decides who sees and changes it, and
// the people of another organization neither see the club's places nor does the club's membership give a
// person anything in theirs. The moderators (admin and board of a trusted issuer) look after all.
func TestPlacesAreGrantedToWhoMakesThemAndNobodyElse(t *testing.T) {
	e := newEnv(t)
	other := e.otherOrg()             // a member of another organization
	otherBoard := e.otherOrg("board") // its board
	a := e.newPlace(e.cavidad, "Cueva del club", nil)
	e.notifier.wait(t)

	// The club made it: its members see it and the other organization does not even know it is there.
	if names := listed(t, e, other); slices.Contains(names, "Cueva del club") {
		t.Errorf("the list of another organization: %v", names)
	}
	if !slices.Contains(listed(t, e, e.other.token), "Cueva del club") {
		t.Error("a member of the club sees the club's place")
	}
	for _, c := range []struct{ method, path string }{
		{"GET", placePath(a, "")}, {"PUT", placePath(a, "")}, {"PATCH", placePath(a, "")}, {"DELETE", placePath(a, "")},
		{"POST", placePath(a, "/points")}, {"GET", placePath(a, "/files")}, {"POST", placePath(a, "/files")},
		{"PUT", placePath(a, "/links/osm")}, {"GET", grantsPath(a)}, {"PUT", grantsPath(a)}, {"PUT", visibilityPath(a)},
	} {
		if rec := e.json(c.method, c.path, other, map[string]any{"name": "x"}); rec.Code != http.StatusNotFound {
			t.Errorf("another organization: %s %s = %d, want 404", c.method, c.path, rec.Code)
		}
	}

	// The other organization makes its own: its people edit it, its board manages it, and the club's plain
	// members do not see it, although it is the club that runs the catalogue.
	made := e.json("POST", "/api/v1/places", other, body(e.cavidad, "Cueva de la otra", nil))
	status(t, made, http.StatusCreated)
	b := decode[places.Place](t, made)
	e.notifier.wait(t)
	// Whoever made it manages it, so the answer to them has the grants: the group, the roles and themselves.
	if len(b.Grants) != 4 {
		t.Errorf("the grants of a place of another organization: %v", b.Grants)
	}
	// Somebody else of that organization edits it by their group, which is not managing it.
	editor := testutil.TokenForOrganization(e.resolver, e.member.user.ID, "other-org", []string{"g"})
	if slices.Contains(listed(t, e, e.member.token), "Cueva de la otra") {
		t.Error("a plain member of the club sees the place of another organization")
	}
	errorCode(t, e.json("GET", placePath(b, ""), e.member.token, nil), http.StatusNotFound, "not_found")
	if rec := e.json("GET", placePath(b, ""), e.admin.token, nil); rec.Code != http.StatusOK {
		t.Errorf("a moderator sees every place: %d", rec.Code)
	}
	status(t, e.json("PUT", placePath(b, ""), editor, body(e.cavidad, "Cueva de la otra, cambiada", nil)), http.StatusOK)
	e.notifier.wait(t)
	// Editing is not managing: only who made it, the board of the organization and the moderators delete it or open it.
	errorCode(t, e.json("PUT", visibilityPath(b), editor, map[string]any{"place": "public", "location": "private", "content": "private"}), http.StatusForbidden, "forbidden")
	errorCode(t, e.json("DELETE", placePath(b, ""), editor, nil), http.StatusForbidden, "forbidden")
	errorCode(t, e.json("GET", grantsPath(b), editor, nil), http.StatusForbidden, "forbidden")
	got := decode[places.Place](t, e.json("GET", placePath(b, ""), otherBoard, nil))
	want := []places.Grant{
		{Principal: "group:other-org/g", Level: places.GrantEdit},
		{Principal: "person:other-org:" + strings.TrimPrefix(b.Grants[1].Principal, "person:other-org:"), Level: places.GrantManage}, // whoever made it
		{Principal: "role:other-org/admin", Level: places.GrantManage},
		{Principal: "role:other-org/board", Level: places.GrantManage},
	}
	if !slices.Equal(got.Grants, want) {
		t.Errorf("the board sees who it is granted to: %v", got.Grants)
	}
	if !slices.Equal(decode[[]places.Grant](t, e.json("GET", grantsPath(b), otherBoard, nil)), want) {
		t.Error("and reads them")
	}
	status(t, e.json("PUT", visibilityPath(b), otherBoard, map[string]any{"place": "public", "location": "private", "content": "private"}), http.StatusOK)
	e.notifier.wait(t)
	// Now everybody knows it is there, and sees only that; a person of the club still cannot change it.
	seen := decode[places.Place](t, e.json("GET", placePath(b, ""), e.member.token, nil))
	if seen.Name != "Cueva de la otra, cambiada" || seen.Lat != 0 || len(seen.Withheld) == 0 || seen.Grants != nil {
		t.Errorf("the place as a plain member of the club sees it: %+v", seen)
	}
	errorCode(t, e.json("PUT", placePath(b, ""), e.member.token, body(e.cavidad, "Mía", nil)), http.StatusForbidden, "forbidden")
	errorCode(t, e.json("DELETE", placePath(b, ""), e.member.token, nil), http.StatusForbidden, "forbidden")
	// A moderator may delete it; the board of the organization may too.
	status(t, e.json("DELETE", placePath(b, ""), otherBoard, nil), http.StatusNoContent)
}

func TestManagingWhoAPlaceIsGrantedTo(t *testing.T) {
	e := newEnv(t)
	other := e.otherOrg()
	a := e.newPlaceAs(e.other.token, e.cavidad, "Cueva del club", map[string]any{"description": "Secreta.", "access": "Por el barranco."})
	e.notifier.wait(t)
	grantOther := func(token string, level places.GrantLevel) *httptest.ResponseRecorder {
		return e.json("PUT", grantsPath(a), token, []places.Grant{
			{Principal: "group:katiuskas-intranet/katiuskas", Level: places.GrantEdit},
			{Principal: "org:other-org", Level: level},
		})
	}

	// A member of the club edits the place but does not manage it; the admin does.
	errorCode(t, grantOther(e.member.token, places.GrantSee), http.StatusForbidden, "forbidden")
	errorCode(t, e.json("GET", grantsPath(a), e.member.token, nil), http.StatusForbidden, "forbidden")
	rec := grantOther(e.admin.token, places.GrantSee)
	status(t, rec, http.StatusOK)
	if msg := e.notifier.wait(t); !strings.Contains(msg, "ha cambiado a quién se concede el lugar «Cueva del club»") || !strings.Contains(msg, "org:other-org (see)") {
		t.Errorf("notice %q", msg)
	}
	if got := decode[places.Place](t, rec); len(got.Grants) != 2 || got.Grants[0].Principal != "group:katiuskas-intranet/katiuskas" {
		t.Errorf("the answer says who it is granted to, sorted: %v", got.Grants)
	}

	// With `see` the other organization sees everything, whatever the levels say, and changes nothing.
	seen := decode[places.Place](t, e.json("GET", placePath(a, ""), other, nil))
	if seen.Description == nil || *seen.Description != "Secreta." || seen.Access == nil || len(seen.Withheld) != 0 || seen.Grants != nil {
		t.Errorf("an organization granted `see`: %+v", seen)
	}
	errorCode(t, e.json("PUT", placePath(a, ""), other, body(e.cavidad, "Suya", nil)), http.StatusForbidden, "forbidden")
	errorCode(t, e.json("POST", placePath(a, "/points"), other, map[string]any{"kind": "parking", "lat": 40.0, "lon": -3.0}), http.StatusForbidden, "forbidden")
	status(t, e.json("GET", placePath(a, "/files"), other, nil), http.StatusOK)
	errorCode(t, e.json("PUT", grantsPath(a), other, []places.Grant{}), http.StatusForbidden, "forbidden")

	// With `edit` it changes it (the place keeps who changed it), and still does not manage it.
	status(t, grantOther(e.admin.token, places.GrantEdit), http.StatusOK)
	e.notifier.wait(t)
	status(t, e.json("PATCH", placePath(a, ""), other, map[string]any{"name": "Cueva compartida"}), http.StatusOK)
	e.notifier.wait(t)
	status(t, e.json("POST", placePath(a, "/points"), other, map[string]any{"kind": "parking", "lat": 40.0, "lon": -3.0}), http.StatusCreated)
	e.notifier.wait(t)
	errorCode(t, e.json("DELETE", placePath(a, ""), other, nil), http.StatusForbidden, "forbidden")
	errorCode(t, e.json("GET", grantsPath(a), other, nil), http.StatusForbidden, "forbidden")

	// The grants are in the history, as a change of the place.
	history, err := e.service.History(t.Context(), a.ID, 20)
	if err != nil {
		t.Fatal(err)
	}
	var fields []string
	for _, h := range history {
		for _, c := range h.Changes {
			fields = append(fields, c.Field)
		}
	}
	if !slices.Contains(fields, "grants") {
		t.Errorf("the history does not say that the grants changed: %v", fields)
	}

	// Taking everybody out leaves a place that only the moderators see: the club is not special.
	status(t, e.json("PUT", grantsPath(a), e.admin.token, []places.Grant{}), http.StatusOK)
	e.notifier.wait(t)
	errorCode(t, e.json("GET", placePath(a, ""), e.member.token, nil), http.StatusNotFound, "not_found")
	errorCode(t, e.json("GET", placePath(a, ""), other, nil), http.StatusNotFound, "not_found")
	status(t, e.json("GET", placePath(a, ""), e.board.token, nil), http.StatusOK)

	// A person can be granted by name; and what is wrong is told.
	person := "person:other-org:" + e.other.user.Subject
	status(t, e.json("PUT", grantsPath(a), e.admin.token, []places.Grant{{Principal: person, Level: places.GrantSee}}), http.StatusOK)
	e.notifier.wait(t)
	status(t, e.json("GET", placePath(a, ""), other, nil), http.StatusOK)
	errorCode(t, e.json("PUT", grantsPath(a), e.admin.token, []places.Grant{{Principal: "katiuskas", Level: places.GrantSee}}), http.StatusBadRequest, "invalid_grant")
	errorCode(t, e.json("PUT", grantsPath(a), e.admin.token, []places.Grant{{Principal: "org:x", Level: "own"}}), http.StatusBadRequest, "invalid_grant")
	errorCode(t, e.json("PUT", grantsPath(a), e.admin.token, []places.Grant{{Principal: "org:x", Level: places.GrantSee}, {Principal: "org:x", Level: places.GrantEdit}}), http.StatusBadRequest, "duplicate_grant")
	errorCode(t, e.json("PUT", grantsPath(a), e.admin.token, map[string]any{"principal": "org:x"}), http.StatusBadRequest, "invalid_body")
	errorCode(t, e.json("PUT", grantsPath(a), e.admin.token, "not a list"), http.StatusBadRequest, "invalid_body")
	var many []places.Grant
	for i := range places.MaxGrants + 1 {
		many = append(many, places.Grant{Principal: "org:o" + strings.Repeat("x", i+1), Level: places.GrantSee})
	}
	errorCode(t, e.json("PUT", grantsPath(a), e.admin.token, many), http.StatusBadRequest, "too_many_grants")
}

// An edit from somebody who may change only some parts changes only those: through the API too.
func TestAPartThatCannotBeSeenIsNotChangedThroughTheAPI(t *testing.T) {
	e := newEnv(t)
	other := e.otherOrg()
	a := e.newPlace(e.cavidad, "Cueva abierta", map[string]any{"description": "Descripción.", "access": "Por la pista."})
	e.notifier.wait(t)
	// Open to the registered for editing, with the location for the granted only: a person of another
	// organization edits the place and the text but never sees where it is.
	status(t, e.json("PUT", visibilityPath(a), e.admin.token, map[string]any{"place": "registered", "location": "private", "content": "registered", "edit": "registered"}), http.StatusOK)
	e.notifier.wait(t)
	changed := body(e.cavidad, "Cueva abierta (cambiada)", map[string]any{"description": "Descripción nueva.", "access": "Otro acceso", "lat": 1.0, "lon": 1.0})
	rec := e.json("PUT", placePath(a, ""), other, changed)
	status(t, rec, http.StatusOK)
	e.notifier.wait(t)
	got := decode[places.Place](t, rec)
	if got.Name != "Cueva abierta (cambiada)" || got.Description == nil || *got.Description != "Descripción nueva." || got.Lat != 0 {
		t.Errorf("what she may change changed, and what she may not see is not said: %+v", got)
	}
	real := decode[places.Place](t, e.json("GET", placePath(a, ""), e.member.token, nil))
	if real.Lat == 1.0 || real.Access == nil || *real.Access != "Por la pista." {
		t.Errorf("the location was not hers to change: %+v", real)
	}
	// A partial edit of a part that is hers works, one of a part that is not is dropped.
	status(t, e.json("PATCH", placePath(a, ""), other, map[string]any{"access": "Hackeado", "name": "Cueva abierta 2"}), http.StatusOK)
	e.notifier.wait(t)
	real = decode[places.Place](t, e.json("GET", placePath(a, ""), e.member.token, nil))
	if real.Name != "Cueva abierta 2" || real.Access == nil || *real.Access != "Por la pista." {
		t.Errorf("patch: name %q, access %q", real.Name, text(real.Access))
	}
	// Her points are not hers either: she cannot add one.
	errorCode(t, e.json("POST", placePath(a, "/points"), other, map[string]any{"kind": "parking", "lat": 40.0, "lon": -3.0}), http.StatusForbidden, "forbidden")
}

// The old name of private is read, and the answers say private.
func TestClubStillMeansPrivateInARequest(t *testing.T) {
	e := newEnv(t)
	a := e.newPlace(e.cavidad, "Cueva del club", nil)
	e.notifier.wait(t)
	rec := e.json("PUT", visibilityPath(a), e.admin.token, map[string]any{"place": "public", "location": "club", "content": "club"})
	status(t, rec, http.StatusOK)
	got := decode[places.Place](t, rec).Visibility
	if got != (places.Visibility{Place: places.AudiencePublic, Location: places.AudiencePrivate, Content: places.AudiencePrivate, Edit: places.AudiencePrivate}) {
		t.Errorf("visibility: %+v", got)
	}
	if strings.Contains(rec.Body.String(), `"club"`) {
		t.Errorf("an answer never says club: %s", rec.Body.String())
	}
}

func text(s *string) string {
	if s == nil {
		return "<nil>"
	}
	return *s
}
