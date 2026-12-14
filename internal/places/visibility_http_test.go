package places_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/cespedes/cuevasysimas/internal/places"
)

func visibilityPath(p places.Place) string { return placePath(p, "/settings/visibility") }

// A new place is for the club alone, at every level, and says so.
func TestANewPlaceIsClosed(t *testing.T) {
	e := newEnv(t)
	p := e.newPlace(e.cavidad, "Cueva del Agua", nil)
	e.notifier.wait(t)
	got := decode[places.Place](t, e.json("GET", placePath(p, ""), e.member.token, nil))
	want := places.Visibility{Place: places.AudiencePrivate, Location: places.AudiencePrivate, Content: places.AudiencePrivate, Edit: places.AudiencePrivate}
	if got.Visibility != want {
		t.Errorf("visibility %+v, want %+v", got.Visibility, want)
	}
	if len(got.Withheld) != 0 {
		t.Errorf("a member of the club has nothing withheld, got %v", got.Withheld)
	}
	var listed places.ListItem
	for _, it := range decode[[]places.ListItem](t, e.json("GET", "/api/v1/places", e.member.token, nil)) {
		if it.ID == p.ID {
			listed = it
		}
	}
	if listed.Visibility != want {
		t.Errorf("the listing says %+v, want %+v", listed.Visibility, want)
	}
}

// Only whoever manages a place (admin and board, and who made it) changes how open it is (a member who did not make it does not), the whole of it at
// once, and it is a change of the place like any other: it says who and when, and it is announced.
func TestSetVisibility(t *testing.T) {
	e := newEnv(t)
	p := e.newPlaceAs(e.admin.token, e.cavidad, "Cueva del Agua", nil)
	e.notifier.wait(t)
	open := map[string]any{"place": "public", "location": "club", "content": "club", "protected": false}

	// Two members who did not make it.
	for _, token := range []string{e.member.token, e.other.token} {
		errorCode(t, e.json("PUT", visibilityPath(p), token, open), http.StatusForbidden, "forbidden")
	}
	rec := e.json("PUT", visibilityPath(p), e.board.token, open)
	status(t, rec, http.StatusOK)
	got := decode[places.Place](t, rec)
	if got.Visibility.Place != places.AudiencePublic || got.Visibility.Location != places.AudiencePrivate {
		t.Errorf("the answer must be the place as it is now, got %+v", got.Visibility)
	}
	if got.UpdatedBy != e.board.user.Login {
		t.Errorf("updated_by %q, want the board member %q", got.UpdatedBy, e.board.user.Login)
	}
	msg := e.notifier.wait(t)
	if !strings.Contains(msg, "ha cambiado la visibilidad del lugar «Cueva del Agua»") || !strings.Contains(msg, "el lugar pasa de privado a público") {
		t.Errorf("notice %q", msg)
	}
	if strings.Contains(msg, "la localización") {
		t.Errorf("only what changed is said: %q", msg)
	}

	// The same again says nothing; admin may; protecting says so.
	status(t, e.json("PUT", visibilityPath(p), e.admin.token, open), http.StatusOK)
	closed := map[string]any{"place": "club", "location": "club", "content": "club", "protected": true}
	status(t, e.json("PUT", visibilityPath(p), e.admin.token, closed), http.StatusOK)
	msg = e.notifier.wait(t)
	if !strings.Contains(msg, "el lugar pasa de público a privado") || !strings.Contains(msg, "queda protegido") {
		t.Errorf("notice %q", msg)
	}
	read := decode[places.Place](t, e.json("GET", placePath(p, ""), e.member.token, nil))
	if !read.Visibility.Protected || read.Visibility.Place != places.AudiencePrivate {
		t.Errorf("a read says %+v", read.Visibility)
	}

	// Refused: the levels that contradict each other, an unknown value, a protected place with
	// something public, a place that is not there, and a body that is not JSON.
	errorCode(t, e.json("PUT", visibilityPath(p), e.board.token,
		map[string]any{"place": "club", "location": "public", "content": "club"}), http.StatusBadRequest, "visibility_too_open")
	errorCode(t, e.json("PUT", visibilityPath(p), e.board.token,
		map[string]any{"place": "everyone", "location": "club", "content": "club"}), http.StatusBadRequest, "invalid_place_visibility")
	errorCode(t, e.json("PUT", visibilityPath(p), e.board.token, map[string]any{}), http.StatusBadRequest, "invalid_place_visibility")
	errorCode(t, e.json("PUT", visibilityPath(p), e.board.token,
		map[string]any{"place": "public", "location": "club", "content": "club", "protected": true}), http.StatusBadRequest, "place_protected")
	errorCode(t, e.json("PUT", "/api/v1/places/987654/settings/visibility", e.board.token, open), http.StatusNotFound, "not_found")
	errorCode(t, e.json("PUT", visibilityPath(p), e.board.token, "not an object"), http.StatusBadRequest, "invalid_body")
}

// A level can be open to the registered, and a place says who edits it: the club alone if the request does not
// say (what a client that does not know the setting means), or any registered person. It is announced.
func TestVisibilityForTheRegisteredAndWhoEdits(t *testing.T) {
	e := newEnv(t)
	p := e.newPlace(e.cavidad, "Cueva del Agua", nil)
	e.notifier.wait(t)

	rec := e.json("PUT", visibilityPath(p), e.board.token,
		map[string]any{"place": "public", "location": "registered", "content": "public", "edit": "registered"})
	status(t, rec, http.StatusOK)
	got := decode[places.Place](t, rec).Visibility
	if got != (places.Visibility{Place: places.AudiencePublic, Location: places.AudienceRegistered, Content: places.AudiencePublic, Edit: places.AudienceRegistered}) {
		t.Errorf("the answer: %+v", got)
	}
	msg := e.notifier.wait(t)
	for _, want := range []string{"la localización pasa de privado a para las personas registradas", "cualquier persona registrada puede editarlo"} {
		if !strings.Contains(msg, want) {
			t.Errorf("the notice lacks %q: %q", want, msg)
		}
	}

	// A request that does not say who edits means the club alone.
	rec = e.json("PUT", visibilityPath(p), e.board.token, map[string]any{"place": "public", "location": "club", "content": "club"})
	status(t, rec, http.StatusOK)
	if got := decode[places.Place](t, rec).Visibility.Edit; got != places.AudiencePrivate {
		t.Errorf("edit left out: %q", got)
	}

	errorCode(t, e.json("PUT", visibilityPath(p), e.board.token,
		map[string]any{"place": "public", "location": "club", "content": "club", "edit": "public"}), http.StatusBadRequest, "invalid_place_visibility")
	errorCode(t, e.json("PUT", visibilityPath(p), e.board.token,
		map[string]any{"place": "club", "location": "club", "content": "club", "edit": "registered"}), http.StatusBadRequest, "visibility_too_open")
	errorCode(t, e.json("PUT", visibilityPath(p), e.board.token,
		map[string]any{"place": "registered", "location": "registered", "content": "club", "edit": "club", "protected": true}), http.StatusBadRequest, "place_protected")
}

// The database says the same as the service, so that nothing else can write what must not be.
func TestTheDatabaseKeepsTheVisibilityRules(t *testing.T) {
	e := newEnv(t)
	p := e.newPlace(e.cavidad, "Cueva del Agua", nil)
	for name, set := range map[string]string{
		"an unknown audience":                                 `place_audience = 'everyone'`,
		"the location more open":                              `location_audience = 'public'`,
		"the content more open":                               `content_audience = 'public'`,
		"protected with the place public":                     `protected = true, place_audience = 'public'`,
		"protected with the content open":                     `protected = true, place_audience = 'public', content_audience = 'public'`,
		"protected for the registered":                        `protected = true, place_audience = 'registered'`,
		"edited by anybody":                                   `place_audience = 'public', edit_audience = 'public'`,
		"edited by the registered a place only the club sees": `edit_audience = 'registered'`,
		"protected and edited by the registered":              `protected = true, edit_audience = 'registered'`,
	} {
		if _, err := e.tx.Exec(t.Context(), `SAVEPOINT s`); err != nil {
			t.Fatal(err)
		}
		if _, err := e.tx.Exec(t.Context(), `UPDATE catalogue.places SET `+set+` WHERE id = $1`, p.ID); err == nil {
			t.Errorf("%s: the database accepted it", name)
		}
		if _, err := e.tx.Exec(t.Context(), `ROLLBACK TO SAVEPOINT s`); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.tx.Exec(t.Context(), `UPDATE catalogue.places SET place_audience = 'public', location_audience = 'public' WHERE id = $1`, p.ID); err != nil {
		t.Errorf("a place and its location public must be accepted: %v", err)
	}
	if _, err := e.tx.Exec(t.Context(), `UPDATE catalogue.places SET location_audience = 'registered', edit_audience = 'registered' WHERE id = $1`, p.ID); err != nil {
		t.Errorf("a location for the registered and a place they edit must be accepted: %v", err)
	}
}
