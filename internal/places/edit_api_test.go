package places_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/cespedes/cuevasysimas/internal/places"
	"github.com/cespedes/cuevasysimas/internal/testutil"
)

// putPlace edits a place as the member, with what the body adds to the place as it is.
func (e *env) putPlace(p places.Place, extra map[string]any) *httptest.ResponseRecorder {
	return e.json("PUT", placePath(p, ""), e.member.token, body(e.cavidad, p.Name, extra))
}

// asSite is a request that a browser of the site makes with the session cookie: as the site makes it, from its
// own origin, unless the test says another.
func (e *env) asSite(method, path, session string, payload any, headers ...string) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	if payload != nil {
		if err := json.NewEncoder(&buf).Encode(payload); err != nil {
			e.t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	if session != "" {
		req.AddCookie(&http.Cookie{Name: testutil.SiteCookie, Value: session})
	}
	if method != http.MethodGet {
		req.Header.Set("Origin", testutil.SiteOrigin)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		if headers[i+1] == "" {
			req.Header.Del(headers[i])
		} else {
			req.Header.Set(headers[i], headers[i+1])
		}
	}
	rec := httptest.NewRecorder()
	e.mux.ServeHTTP(rec, req)
	return rec
}

// uploadAsSite attaches a file to a place as a person of the site, from its own origin.
func (e *env) uploadAsSite(p places.Place, session, name string, content []byte) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, err := mw.CreateFormFile("file", name)
	if err != nil {
		e.t.Fatal(err)
	}
	_, _ = part.Write(content)
	_ = mw.Close()
	req := httptest.NewRequest("POST", placePath(p, "/files"), &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.AddCookie(&http.Cookie{Name: testutil.SiteCookie, Value: session})
	req.Header.Set("Origin", testutil.SiteOrigin)
	rec := httptest.NewRecorder()
	e.mux.ServeHTTP(rec, req)
	return rec
}

// openForTheRegistered makes a place of the club as open as a place made in the site is: any registered person
// sees it and may edit it.
func (e *env) openForTheRegistered(p places.Place) {
	e.t.Helper()
	status(e.t, e.json("PUT", placePath(p, "/settings/visibility"), e.board.token,
		map[string]any{"place": "public", "location": "registered", "content": "public", "edit": "registered"}), http.StatusOK)
}

type historyAnswer struct {
	Latest    int `json:"latest"`
	Revisions []struct {
		Number  int    `json:"number"`
		Kind    string `json:"kind"`
		Summary string `json:"summary"`
		Reverts int    `json:"reverts"`
		Author  string `json:"author"`
		Changes []struct {
			Field string `json:"field"`
			Old   string `json:"old"`
			New   string `json:"new"`
			Long  bool   `json:"long"`
		} `json:"changes"`
	} `json:"revisions"`
}

// An edit is made on the revision that the person saw: the place says which it is, an edit that says another is
// refused (409 edit_conflict) and writes nothing, and one that says none is made on the place as it is, as
// clients that never knew of revisions make them.
func TestAnEditSaysTheRevisionItWasMadeOn(t *testing.T) {
	e := newEnv(t)
	p := e.newPlace(e.cavidad, "Cueva del Agua", nil)
	if p.Revision != 1 {
		t.Fatalf("a new place is at its first revision: %d", p.Revision)
	}
	if got := decode[places.Place](t, e.json("GET", placePath(p, ""), e.member.token, nil)); got.Revision != 1 {
		t.Errorf("the place says its revision: %d", got.Revision)
	}

	// On the revision it is at: done, and the place moves to the next.
	rec := e.putPlace(p, map[string]any{"base_revision": 1, "altitude_m": 1200, "summary": "Pongo la altitud"})
	status(t, rec, http.StatusOK)
	if got := decode[places.Place](t, rec); got.Revision != 2 || got.AltitudeM == nil || *got.AltitudeM != 1200 {
		t.Fatalf("the edit: %+v", got)
	}
	// On the one it was, it is a conflict, and nothing is written.
	errorCode(t, e.putPlace(p, map[string]any{"base_revision": 1, "altitude_m": 1300}), http.StatusConflict, "edit_conflict")
	if got := decode[places.Place](t, e.json("GET", placePath(p, ""), e.member.token, nil)); *got.AltitudeM != 1200 || got.Revision != 2 {
		t.Errorf("a refused edit changes nothing: %+v", got)
	}
	// With none, it is made on the place as it is.
	rec = e.putPlace(p, map[string]any{"altitude_m": 1300})
	status(t, rec, http.StatusOK)
	if got := decode[places.Place](t, rec); got.Revision != 3 || *got.AltitudeM != 1300 {
		t.Errorf("an edit with no base: %+v", got)
	}
	// An edit that changes nothing is not a failure, and makes no revision.
	rec = e.putPlace(p, map[string]any{"altitude_m": 1300})
	status(t, rec, http.StatusOK)
	if got := decode[places.Place](t, rec); got.Revision != 3 {
		t.Errorf("an edit that changes nothing makes no revision: %d", got.Revision)
	}
	// The note is in the history.
	h := decode[historyAnswer](t, e.json("GET", placePath(p, "/history"), e.member.token, nil))
	if h.Latest != 3 || len(h.Revisions) != 3 || h.Revisions[2].Kind != "create" || h.Revisions[1].Summary != "Pongo la altitud" {
		t.Errorf("history: %+v", h)
	}
	if c := h.Revisions[1].Changes; len(c) != 1 || c[0].Field != "altitude" {
		t.Errorf("what the revision changed: %+v", c)
	}
}

// The place says which of its parts the person may change, so that an application draws only the fields that work.
func TestAPlaceSaysWhatThePersonMayChange(t *testing.T) {
	e := newEnv(t)
	p := e.newPlace(e.cavidad, "Cueva del Agua", nil)
	editable := func(rec *httptest.ResponseRecorder) []string {
		t.Helper()
		status(t, rec, http.StatusOK)
		return decode[struct {
			Editable []string `json:"editable"`
		}](t, rec).Editable
	}
	if got := editable(e.json("GET", placePath(p, ""), e.member.token, nil)); len(got) < 6 {
		t.Errorf("a member of the club edits every part: %v", got)
	}
	e.openForTheRegistered(p)
	ana := e.site.Session(t, e.tx, "Ana", false)
	got := editable(e.asSite("GET", placePath(p, ""), ana, nil))
	if !slices.Contains(got, "place") || !slices.Contains(got, "coordinates") || slices.Contains(got, "authors") {
		t.Errorf("a registered person edits a place open to them: %v", got)
	}
	status(t, e.json("PUT", placePath(p, "/settings/visibility"), e.board.token,
		map[string]any{"place": "public", "location": "registered", "content": "public", "edit": "private"}), http.StatusOK)
	if got := editable(e.asSite("GET", placePath(p, ""), ana, nil)); len(got) != 0 {
		t.Errorf("a place that is read only: %v", got)
	}
}

// A partial edit is an edit like any other: it makes a revision with its note, and may say the revision it was
// made on.
func TestAPartialEditIsAnEditToo(t *testing.T) {
	e := newEnv(t)
	p := e.newPlace(e.cavidad, "Cueva del Agua", nil)
	status(t, e.json("PATCH", placePath(p, ""), e.member.token, map[string]any{"name": "Cueva del Agua Fría", "summary": "Era otro nombre"}), http.StatusOK)
	errorCode(t, e.json("PATCH", placePath(p, ""), e.member.token, map[string]any{"altitude_m": 900, "base_revision": 1}), http.StatusConflict, "edit_conflict")
	errorCode(t, e.json("PATCH", placePath(p, ""), e.member.token, map[string]any{"summary": "nothing else"}), http.StatusBadRequest, "invalid_body")
	errorCode(t, e.json("PATCH", placePath(p, ""), e.member.token, map[string]any{"base_revision": "x", "name": "n"}), http.StatusBadRequest, "invalid_body")
	status(t, e.json("PATCH", placePath(p, ""), e.member.token, map[string]any{"altitude_m": 900, "base_revision": 2}), http.StatusOK)
	h := decode[historyAnswer](t, e.json("GET", placePath(p, "/history"), e.member.token, nil))
	if h.Latest != 3 || h.Revisions[1].Summary != "Era otro nombre" || h.Revisions[1].Kind != "edit" {
		t.Errorf("history: %+v", h)
	}
}

// The other points of a place are edited with it, in the same revision, if the edit says them; if it does not,
// they are left as they are.
func TestAnEditMayReplaceThePoints(t *testing.T) {
	e := newEnv(t)
	p := e.newPlace(e.cavidad, "Cueva del Agua", nil)
	status(t, e.json("POST", placePath(p, "/points"), e.member.token, map[string]any{"kind": "parking", "lat": 40.6, "lon": -3.6}), http.StatusCreated)
	// Not said: left as they are.
	rec := e.putPlace(p, map[string]any{"altitude_m": 1000})
	if got := decode[places.Place](t, rec); len(got.Points) != 1 {
		t.Fatalf("the points are left alone: %+v", got.Points)
	}
	// Said: they are those, and it is one revision.
	before := decode[places.Place](t, e.json("GET", placePath(p, ""), e.member.token, nil)).Revision
	rec = e.putPlace(p, map[string]any{"points": []map[string]any{
		{"kind": "access", "name": "La verja", "lat": 40.7, "lon": -3.5},
		{"kind": "waypoint", "lat": 40.71, "lon": -3.51},
	}})
	status(t, rec, http.StatusOK)
	got := decode[places.Place](t, rec)
	if len(got.Points) != 2 || got.Points[0].Kind != "access" || got.Revision != before+1 {
		t.Errorf("the points of the edit: %d points, revision %d (was %d)", len(got.Points), got.Revision, before)
	}
	// An empty list takes them all away.
	got = decode[places.Place](t, e.putPlace(p, map[string]any{"points": []map[string]any{}}))
	if len(got.Points) != 0 {
		t.Errorf("an empty list: %+v", got.Points)
	}
	errorCode(t, e.putPlace(p, map[string]any{"points": []map[string]any{{"kind": "nothing", "lat": 1, "lon": 1}}}), http.StatusBadRequest, "invalid_point_kind")
}

// The size of a place is limited for the people who registered in the site and not for the members of a club,
// who have long texts of their own that a limit would not let them edit.
func TestTheSizeOfAPlaceIsLimitedForTheRegisteredOnly(t *testing.T) {
	e := newEnv(t)
	p := e.newPlace(e.cavidad, "Cueva del Agua", nil)
	long := strings.Repeat("x", places.MaxTextLength+1)
	status(t, e.putPlace(p, map[string]any{"description": long}), http.StatusOK)

	e.openForTheRegistered(p)
	ana := e.site.Session(t, e.tx, "Ana", false)
	errorCode(t, e.asSite("PUT", placePath(p, ""), ana, body(e.cavidad, p.Name, map[string]any{"description": long})), http.StatusBadRequest, "text_too_long")
	errorCode(t, e.asSite("POST", "/api/v1/places", ana, body(e.cavidad, "Otra", map[string]any{"description": long})), http.StatusBadRequest, "text_too_long")
	errorCode(t, e.asSite("PUT", placePath(p, ""), ana, body(e.cavidad, p.Name, map[string]any{"summary": strings.Repeat("s", places.MaxSummaryLength+1)})), http.StatusBadRequest, "text_too_long")
	points := make([]map[string]any, places.MaxPoints+1)
	for i := range points {
		points[i] = map[string]any{"kind": "other", "lat": 40.5, "lon": -3.5}
	}
	errorCode(t, e.asSite("PUT", placePath(p, ""), ana, body(e.cavidad, p.Name, map[string]any{"points": points})), http.StatusBadRequest, "too_many_points")
	status(t, e.putPlace(p, map[string]any{"points": points}), http.StatusOK) // a member has no such limit
}

// The history gives what each revision changed, and to each person only what they may see of the place: where the
// location is closed to them what changed in it is not said, and how open the place is is for who manages it.
func TestTheHistoryIsWhatThePersonMaySee(t *testing.T) {
	e := newEnv(t)
	p := e.newPlace(e.cavidad, "Cueva del Agua", nil)
	e.openForTheRegistered(p)
	status(t, e.putPlace(p, map[string]any{"lat": 40.9, "lon": -3.9, "description": "Una cueva"}), http.StatusOK)
	// Closing the location to the registered: they see the place and what is said of it, not where it is.
	status(t, e.json("PUT", placePath(p, "/settings/visibility"), e.board.token,
		map[string]any{"place": "public", "location": "private", "content": "public", "edit": "private"}), http.StatusOK)

	fields := func(rec *httptest.ResponseRecorder) map[string]bool {
		t.Helper()
		status(t, rec, http.StatusOK)
		seen := map[string]bool{}
		for _, r := range decode[historyAnswer](t, rec).Revisions {
			for _, c := range r.Changes {
				seen[c.Field] = true
			}
		}
		return seen
	}
	ana := e.site.Session(t, e.tx, "Ana", false)
	got := fields(e.asSite("GET", placePath(p, "/history"), ana, nil))
	if got["coordinates"] || got["visibility"] || got["grants"] || !got["description"] {
		t.Errorf("the registered, with the location closed: %v", got)
	}
	got = fields(e.json("GET", placePath(p, "/history"), e.member.token, nil))
	if !got["coordinates"] || !got["description"] {
		t.Errorf("a member sees what changed: %v", got)
	}
	got = fields(e.json("GET", placePath(p, "/history"), e.board.token, nil))
	if !got["visibility"] {
		t.Errorf("who manages the place sees how open it was made: %v", got)
	}
	errorCode(t, e.json("GET", placePath(p, "/history?limit=0"), e.member.token, nil), http.StatusBadRequest, "invalid_limit")
	errorCode(t, e.json("GET", "/api/v1/places/987654/history", e.member.token, nil), http.StatusNotFound, "not_found")
}

// Restoring a revision (the API) is an edit: it asks the revision that the person saw, makes a new revision that says what
// it restored, and leaves the rest as it is.
func TestRestoringARevisionThroughTheAPI(t *testing.T) {
	e := newEnv(t)
	p := e.newPlace(e.cavidad, "Cueva del Agua", nil)
	status(t, e.putPlace(p, map[string]any{"altitude_m": 1200}), http.StatusOK)
	status(t, e.putPlace(p, map[string]any{"altitude_m": 5000, "summary": "Vandalismo"}), http.StatusOK)
	path := placePath(p, "/revert")

	errorCode(t, e.json("POST", path, e.member.token, map[string]any{"revision": 2}), http.StatusBadRequest, "invalid_body")
	errorCode(t, e.json("POST", path, e.member.token, map[string]any{"revision": 2, "base_revision": 2}), http.StatusConflict, "edit_conflict")
	errorCode(t, e.json("POST", path, e.member.token, map[string]any{"revision": 99, "base_revision": 3}), http.StatusNotFound, "not_found")
	rec := e.json("POST", path, e.member.token, map[string]any{"revision": 2, "base_revision": 3, "summary": "Deshago el vandalismo"})
	status(t, rec, http.StatusOK)
	if got := decode[places.Place](t, rec); got.Revision != 4 || *got.AltitudeM != 1200 {
		t.Errorf("restored: %+v", got)
	}
	h := decode[historyAnswer](t, e.json("GET", placePath(p, "/history"), e.member.token, nil))
	if h.Revisions[0].Kind != "revert" || h.Revisions[0].Reverts != 2 || h.Revisions[0].Summary != "Deshago el vandalismo" {
		t.Errorf("the restoring is in the history: %+v", h.Revisions[0])
	}
	// Restoring what the place already says is not a failure.
	status(t, e.json("POST", path, e.member.token, map[string]any{"revision": 2, "base_revision": 4}), http.StatusOK)
}

// A report tells the people who look after the catalogue that something is wrong in a place.
func TestReportingAPlace(t *testing.T) {
	e := newEnv(t)
	p := e.newPlace(e.cavidad, "Cueva del Agua", nil)
	e.notifier.wait(t)
	path := placePath(p, "/reports")
	errorCode(t, e.json("POST", path, e.member.token, map[string]any{"reason": "no"}), http.StatusBadRequest, "invalid_report")
	errorCode(t, e.json("POST", path, e.member.token, "text"), http.StatusBadRequest, "invalid_body")
	rec := e.json("POST", path, e.member.token, map[string]any{"reason": "  El texto es publicidad  "})
	status(t, rec, http.StatusNoContent)
	if note := e.notifier.wait(t); !strings.Contains(note, "Cueva del Agua") || !strings.Contains(note, "El texto es publicidad") {
		t.Errorf("the notice: %q", note)
	}
	for range places.MaxReportsPerDay - 1 {
		status(t, e.json("POST", path, e.member.token, map[string]any{"reason": "Otra vez"}), http.StatusNoContent)
	}
	errorCode(t, e.json("POST", path, e.member.token, map[string]any{"reason": "Demasiadas"}), http.StatusTooManyRequests, "too_many_reports")
	// A place that the person may not see is not there to report.
	closed := e.newPlace(e.cavidad, "Cueva cerrada", nil)
	errorCode(t, e.asSite("POST", placePath(closed, "/reports"), e.site.Session(t, e.tx, "Ana", false), map[string]any{"reason": "Algo"}), http.StatusNotFound, "not_found")
}

// The people who registered in the site use the same API from their browser, with the cookie of their session:
// what they may do with each place is what the place says, as in the pages of the site, and the number of
// changes they may make is limited.
func TestThePeopleOfTheSiteUseTheAPI(t *testing.T) {
	e := newEnv(t)
	club := e.newPlace(e.cavidad, "Cueva del club", nil)
	e.openForTheRegistered(club)
	ana := e.site.Session(t, e.tx, "Ana", false)

	// They read what they may see, with their own rules: the place that is open to them, and not the closed ones.
	closed := e.newPlace(e.cavidad, "Cueva cerrada", nil)
	rec := e.asSite("GET", "/api/v1/places", ana, nil)
	status(t, rec, http.StatusOK)
	var list []places.ListItem
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, it := range list {
		names = append(names, it.Name)
	}
	if len(names) != 1 || names[0] != "Cueva del club" {
		t.Errorf("what Ana sees: %v", names)
	}
	errorCode(t, e.asSite("GET", placePath(closed, ""), ana, nil), http.StatusNotFound, "not_found")
	status(t, e.asSite("GET", "/api/v1/places/types", ana, nil), http.StatusOK)

	// They edit the place that is open to editing, with a note, and the author is them.
	rec = e.asSite("PUT", placePath(club, ""), ana, body(e.cavidad, "Cueva del club", map[string]any{"altitude_m": 700, "summary": "Altitud", "base_revision": 2}))
	status(t, rec, http.StatusOK)
	if got := decode[places.Place](t, rec); got.Revision != 3 || got.UpdatedBy != "" {
		t.Errorf("Ana edited, and the registered are not told who edits: %d %q", got.Revision, got.UpdatedBy)
	}
	if h := decode[historyAnswer](t, e.json("GET", placePath(club, "/history"), e.member.token, nil)); h.Revisions[0].Author != "Ana" || h.Revisions[0].Summary != "Altitud" {
		t.Errorf("the author is Ana: %+v", h.Revisions[0])
	}
	errorCode(t, e.asSite("PUT", placePath(closed, ""), ana, body(e.cavidad, "Cueva cerrada", nil)), http.StatusNotFound, "not_found")
	// A place open for them to see but not to edit is read, not changed.
	status(t, e.json("PUT", placePath(club, "/settings/visibility"), e.board.token,
		map[string]any{"place": "public", "location": "registered", "content": "public", "edit": "private"}), http.StatusOK)
	errorCode(t, e.asSite("PUT", placePath(club, ""), ana, body(e.cavidad, "Cueva del club", map[string]any{"altitude_m": 800})), http.StatusForbidden, "forbidden")

	// A place that they make starts as it does in the site: open to the registered, and granted to its maker, who manages it.
	rec = e.asSite("POST", "/api/v1/places", ana, body(e.cavidad, "Cueva de Ana", nil))
	status(t, rec, http.StatusCreated)
	made := decode[places.Place](t, rec)
	if made.Visibility != places.OpenVisibility || len(made.Grants) != 1 || made.Grants[0].Level != places.GrantManage || !strings.HasPrefix(made.Grants[0].Principal, "person:cuevasysimas:") {
		t.Errorf("a place of the site: %+v %v", made.Visibility, made.Grants)
	}
	// Somebody else of the site edits it, since it is open to editing.
	bea := e.site.Session(t, e.tx, "Bea", false)
	status(t, e.asSite("PATCH", placePath(made, ""), bea, map[string]any{"altitude_m": 100, "base_revision": 1}), http.StatusOK)
}

// What the people of the site may not use, they cannot: the parts of the API for clients answer them as a person
// in no group, whatever they are in the site; the club's assertions about somebody with no group are not
// people of the site, and a request with the cookie that comes from another site is not theirs.
func TestThePeopleOfTheSiteDoNotGetMoreThanTheirs(t *testing.T) {
	e := newEnv(t)
	club := e.newPlace(e.cavidad, "Cueva del club", nil)
	e.openForTheRegistered(club)
	ana := e.site.Session(t, e.tx, "Ana", false)
	moderator := e.site.Session(t, e.tx, "Moni", true)

	// What is the client's and not a person's (the references it keeps, the names it asks for) is for the clients, whoever the person is.
	// The grants and the deletion of a place are for whoever manages it: Ana does not, a moderator does.
	for _, session := range []string{ana, moderator} {
		for _, r := range []struct{ method, path string }{
			{"GET", "/api/v1/places/refs?ids=1"}, {"PUT", placePath(club, "/references/x")}, {"GET", "/api/v1/areas"},
		} {
			if rec := e.asSite(r.method, r.path, session, map[string]any{}); rec.Code != http.StatusForbidden && rec.Code != http.StatusNotFound && rec.Code != http.StatusMethodNotAllowed {
				t.Errorf("%s %s with a session of the site: %d, want it refused", r.method, r.path, rec.Code)
			}
		}
	}

	for _, r := range []struct{ method, path string }{
		{"GET", placePath(club, "/settings/grants")}, {"PUT", placePath(club, "/settings/grants")}, {"DELETE", placePath(club, "")},
	} {
		if rec := e.asSite(r.method, r.path, ana, map[string]any{}); rec.Code != http.StatusForbidden && rec.Code != http.StatusNotFound {
			t.Errorf("%s %s by a person who does not manage the place: %d, want it refused", r.method, r.path, rec.Code)
		}
	}
	status(t, e.asSite("GET", placePath(club, "/settings/grants"), moderator, nil), http.StatusOK)

	// An assertion about somebody with no group is nobody, even if it names the issuer of the site: only the cookie
	// makes a person of the site.
	forged := testutil.TokenForOrganization(e.resolver, e.member.user.ID, "cuevasysimas", nil)
	errorCode(t, e.json("GET", "/api/v1/places", forged, nil), http.StatusForbidden, "forbidden")

	// No session, or one that does not hold, is not signed in.
	errorCode(t, e.asSite("GET", "/api/v1/places", "", nil), http.StatusUnauthorized, "unauthorized")
	errorCode(t, e.asSite("GET", "/api/v1/places", "nothing", nil), http.StatusUnauthorized, "unauthorized")
	// With the cookie, a request that changes something has to come from the site: another origin, or none, is
	// not the person.
	put := func(headers ...string) *httptest.ResponseRecorder {
		return e.asSite("PUT", placePath(club, ""), ana, body(e.cavidad, "Cueva del club", map[string]any{"altitude_m": 123}), headers...)
	}
	errorCode(t, put("Origin", "https://evil.example"), http.StatusForbidden, "forbidden")
	errorCode(t, put("Origin", ""), http.StatusForbidden, "forbidden")
	errorCode(t, put("Origin", "", "Referer", "https://evil.example/page"), http.StatusForbidden, "forbidden")
	status(t, put("Origin", "", "Referer", testutil.SiteOrigin+"/lugares/1"), http.StatusOK)
	status(t, put("Origin", testutil.SiteOrigin, "Cookie", ""), http.StatusUnauthorized)
	// An assertion is not asked for an origin: it is not carried by the browser by itself.
	status(t, e.json("PUT", placePath(club, ""), e.member.token, body(e.cavidad, "Cueva del club", map[string]any{"altitude_m": 124})), http.StatusOK)
}

// The systems join the cavities of many people: a person of the site does with them what a person of a client does, each as the
// cavities allow: she reads the ones she may know, makes one, and changes one whose every cavity she may edit; deleting one is for the
// admins, as for anybody.
func TestThePeopleOfTheSiteManageTheSystemsAsTheClientsDo(t *testing.T) {
	e := newEnv(t)
	ana := e.site.Session(t, e.tx, "Ana", false)
	moderator := e.site.Session(t, e.tx, "Moni", true)
	open := e.newPlace(e.cavidad, "Cavidad abierta", nil)
	e.openForTheRegistered(open)
	closed := e.newPlace(e.cavidad, "Cavidad cerrada", nil)
	club := e.newSystem("Sistema del club", nil)
	status(t, e.json("PUT", fmt.Sprintf("/api/v1/systems/%d/places", club.ID), e.member.token, map[string]any{"place_ids": []int64{open.ID}}), http.StatusOK)
	hidden := e.newSystem("Sistema cerrado", nil)
	status(t, e.json("PUT", fmt.Sprintf("/api/v1/systems/%d/places", hidden.ID), e.member.token, map[string]any{"place_ids": []int64{closed.ID}}), http.StatusOK)
	one := func(id int64, suffix string) string { return fmt.Sprintf("/api/v1/systems/%d%s", id, suffix) }

	// Ana reads the system of a cavity she may see, with that cavity, and does not find the other one.
	rec := e.asSite("GET", one(club.ID, ""), ana, nil)
	status(t, rec, http.StatusOK)
	if got := decode[places.System](t, rec); got.Name != "Sistema del club" || len(got.Places) != 1 {
		t.Errorf("what Ana reads: %+v", got)
	}
	errorCode(t, e.asSite("GET", one(hidden.ID, ""), ana, nil), http.StatusNotFound, "not_found")
	status(t, e.asSite("GET", one(club.ID, "/files"), ana, nil), http.StatusOK)

	// She changes the one whose cavity she may edit, and not the one she may not even know.
	status(t, e.asSite("PUT", one(club.ID, ""), ana, map[string]any{"name": "Sistema del club", "description": "Con Ana"}), http.StatusOK)
	errorCode(t, e.asSite("PUT", one(hidden.ID, ""), ana, map[string]any{"name": "Otro"}), http.StatusNotFound, "not_found")
	errorCode(t, e.asSite("PUT", one(hidden.ID, "/places"), ana, map[string]any{"place_ids": []int64{}}), http.StatusNotFound, "not_found")

	// She makes one, puts in it the cavity she may edit, and may not put one she may not.
	rec = e.asSite("POST", "/api/v1/systems", ana, map[string]any{"name": "De Ana", "description": "Un sistema"})
	status(t, rec, http.StatusCreated)
	made := decode[places.System](t, rec)
	if made.CreatedBy != "Ana" {
		t.Errorf("who made it: %q", made.CreatedBy)
	}
	status(t, e.asSite("PUT", one(made.ID, "/places"), ana, map[string]any{"place_ids": []int64{open.ID}}), http.StatusOK)
	if rec := e.asSite("PUT", one(made.ID, "/places"), ana, map[string]any{"place_ids": []int64{closed.ID}}); rec.Code != http.StatusBadRequest && rec.Code != http.StatusForbidden && rec.Code != http.StatusNotFound {
		t.Errorf("a cavity she may not know: %d", rec.Code)
	}
	// Deleting one is for the admins and the board, which she is not, as a member who is neither is not.
	errorCode(t, e.asSite("DELETE", one(made.ID, ""), ana, nil), http.StatusForbidden, "forbidden")
	errorCode(t, e.json("DELETE", one(made.ID, ""), e.member.token, nil), http.StatusForbidden, "forbidden")

	// A moderator makes one, changes it, puts cavities in it, and deletes it.
	rec = e.asSite("POST", "/api/v1/systems", moderator, map[string]any{"name": "Del moderador", "description": "Un sistema"})
	status(t, rec, http.StatusCreated)
	other := decode[places.System](t, rec)
	status(t, e.asSite("PUT", one(other.ID, "/places"), moderator, map[string]any{"place_ids": []int64{closed.ID}}), http.StatusOK)
	status(t, e.asSite("DELETE", one(other.ID, ""), moderator, nil), http.StatusNoContent)
	status(t, e.asSite("DELETE", one(made.ID, ""), moderator, nil), http.StatusNoContent)

	type me struct {
		Can map[string]bool `json:"can"`
	}
	for name, got := range map[string]me{
		"Ana":       decode[me](t, e.asSite("GET", "/api/v1/me", ana, nil)),
		"moderator": decode[me](t, e.asSite("GET", "/api/v1/me", moderator, nil)),
		"member":    decode[me](t, e.json("GET", "/api/v1/me", e.member.token, nil)),
	} {
		if !got.Can["manage_systems"] {
			t.Errorf("%s: %+v", name, got)
		}
	}
	// Adding a zone anywhere (in Spain, where they are loaded) is for admins: a moderator of the site is one, Ana and the member are not.
	for name, want := range map[string]bool{"Ana": false, "moderator": true, "member": false} {
		session := map[string]string{"Ana": ana, "moderator": moderator}[name]
		rec := e.asSite("GET", "/api/v1/me", session, nil)
		if name == "member" {
			rec = e.json("GET", "/api/v1/me", e.member.token, nil)
		}
		if got := decode[me](t, rec); got.Can["add_zones_anywhere"] != want {
			t.Errorf("%s: add_zones_anywhere %v, want %v", name, got.Can["add_zones_anywhere"], want)
		}
	}
}

// The moderators of the site look after the reference data (types, subtypes and geologies) as the admins of the clients do; a person
// of the site who only registered does not.
func TestTheModeratorsOfTheSiteManageTheReferenceData(t *testing.T) {
	e := newEnv(t)
	ana := e.site.Session(t, e.tx, "Ana", false)
	moderator := e.site.Session(t, e.tx, "Moni", true)
	for _, kind := range []string{"types", "subtypes", "geologies"} {
		path := "/api/v1/places/" + kind
		errorCode(t, e.asSite("POST", path, ana, map[string]any{"name": "Nueva"}), http.StatusForbidden, "forbidden")
		rec := e.asSite("POST", path, moderator, map[string]any{"name": "Nueva " + kind, "has_state": false})
		status(t, rec, http.StatusCreated)
		made := decode[struct {
			ID int64 `json:"id"`
		}](t, rec)
		one := fmt.Sprintf("%s/%d", path, made.ID)
		errorCode(t, e.asSite("PUT", one, ana, map[string]any{"name": "Otra"}), http.StatusForbidden, "forbidden")
		status(t, e.asSite("PUT", one, moderator, map[string]any{"name": "Renombrada " + kind}), http.StatusOK)
		errorCode(t, e.asSite("DELETE", one, ana, nil), http.StatusForbidden, "forbidden")
		status(t, e.asSite("DELETE", one, moderator, nil), http.StatusNoContent)
	}
}

// The people of the site use OpenStreetMap as they use the places: they link a place to an element when the place
// lets them edit it, and not otherwise.
func TestThePeopleOfTheSiteLinkPlacesToOpenStreetMap(t *testing.T) {
	e := newEnv(t)
	mirror(t, e, 1)
	ana := e.site.Session(t, e.tx, "Ana", false)
	open := e.newPlace(e.cavidad, "Cueva abierta", nil)
	e.openForTheRegistered(open)
	closed := e.newPlace(e.cavidad, "Cueva cerrada", nil)
	link := map[string]any{"osm_type": "node", "osm_id": 1}

	rec := e.asSite("PUT", placePath(open, "/links/osm"), ana, link)
	status(t, rec, http.StatusOK)
	if got := decode[places.Place](t, rec); got.OsmType == nil || *got.OsmType != "node" {
		t.Errorf("the place is linked: %+v", got.OsmType)
	}
	status(t, e.asSite("POST", placePath(open, "/links/osm/review"), ana, nil), http.StatusOK)
	status(t, e.asSite("DELETE", placePath(open, "/links/osm"), ana, nil), http.StatusOK)
	for _, c := range []struct{ method, path string }{
		{"PUT", placePath(closed, "/links/osm")}, {"POST", placePath(closed, "/links/osm/review")}, {"DELETE", placePath(closed, "/links/osm")},
	} {
		if got := e.asSite(c.method, c.path, ana, link).Code; got != http.StatusNotFound && got != http.StatusForbidden {
			t.Errorf("%s %s on a place that is not open to them: %d", c.method, c.path, got)
		}
	}
	type me struct {
		Can map[string]bool `json:"can"`
	}
	if got := decode[me](t, e.asSite("GET", "/api/v1/me", ana, nil)); !got.Can["manage_osm"] {
		t.Errorf("a person of the site: %+v", got)
	}
}

// Who asks, and what they may do: what an application shows is from here.
func TestWhoAmI(t *testing.T) {
	e := newEnv(t)
	type me struct {
		Name      string          `json:"name"`
		Kind      string          `json:"kind"`
		Groups    []string        `json:"groups"`
		Moderator bool            `json:"moderator"`
		Can       map[string]bool `json:"can"`
		Limits    map[string]int  `json:"limits"`
	}
	got := decode[me](t, e.json("GET", "/api/v1/me", e.member.token, nil))
	if got.Kind != "member" || got.Name != e.member.user.Login || len(got.Groups) != 1 || got.Limits != nil || got.Can["manage_reference_data"] || !got.Can["create_places"] {
		t.Errorf("a member: %+v", got)
	}
	if got := decode[me](t, e.json("GET", "/api/v1/me", e.admin.token, nil)); !got.Can["manage_reference_data"] || !got.Moderator {
		t.Errorf("an admin of a trusted issuer: %+v", got)
	}
	got = decode[me](t, e.asSite("GET", "/api/v1/me", e.site.Session(t, e.tx, "Ana", false), nil))
	if got.Kind != "registered" || got.Name != "Ana" || got.Moderator || got.Can["manage_reference_data"] || got.Limits["changes_per_hour"] != places.MaxEditsPerHour ||
		got.Limits["places_per_day"] != places.MaxCreationsPerDay {
		t.Errorf("a person of the site: %+v", got)
	}
	if got := decode[me](t, e.asSite("GET", "/api/v1/me", e.site.Session(t, e.tx, "Moni", true), nil)); !got.Moderator || !got.Can["manage_reference_data"] || !got.Can["moderate"] {
		t.Errorf("a moderator of the site: %+v", got)
	}
	errorCode(t, e.json("GET", "/api/v1/me", "", nil), http.StatusUnauthorized, "unauthorized")
	errorCode(t, e.json("GET", "/api/v1/me", e.outsider, nil), http.StatusForbidden, "forbidden")
}

// The people of the site change a limited number of times: after that the API says to try later, as the pages
// of the site do, and the members of a club are not asked to wait.
func TestThePeopleOfTheSiteHaveALimitOfChanges(t *testing.T) {
	e := newEnv(t)
	ana := e.site.Session(t, e.tx, "Ana", false)
	for i := range places.MaxCreationsPerDay {
		status(t, e.asSite("POST", "/api/v1/places", ana, body(e.cavidad, fmt.Sprintf("Cueva %d", i), nil)), http.StatusCreated)
	}
	errorCode(t, e.asSite("POST", "/api/v1/places", ana, body(e.cavidad, "Una más", nil)), http.StatusTooManyRequests, "too_many_changes")
	for range 10 {
		status(t, e.json("POST", "/api/v1/places", e.member.token, body(e.cavidad, "Del club", nil)), http.StatusCreated)
	}
}

// What the people of the site attach to a place is what a browser shows safely, as in the pages of the site, and
// not too many a day; a client answers for its own people.
func TestThePeopleOfTheSiteAttachOnlyWhatIsSafe(t *testing.T) {
	e := newEnv(t)
	club := e.newPlace(e.cavidad, "Cueva del club", nil)
	e.openForTheRegistered(club)
	ana := e.site.Session(t, e.tx, "Ana", false)
	errorCode(t, e.uploadAsSite(club, ana, "notes.txt", []byte("hello")), http.StatusBadRequest, "file_type_not_allowed")
	status(t, e.uploadAsSite(club, ana, "photo.png", png), http.StatusCreated)
	status(t, e.upload(club, e.member.token, "notes.txt", "", []byte("hello")), http.StatusCreated)
	for range places.MaxUploadsPerDay - 1 {
		status(t, e.uploadAsSite(club, ana, "photo.png", png), http.StatusCreated)
	}
	errorCode(t, e.uploadAsSite(club, ana, "photo.png", png), http.StatusTooManyRequests, "too_many_uploads")
}

// A photo says where a place is, so the files are not more open than the location: whoever may see what is said of a
// place and not where it is has no files of it, to see or to attach, however the content is open. Whoever may use them
// is told which they may remove: what they attached, or everything if they manage the place.
func TestTheFilesAreNotMoreOpenThanTheLocation(t *testing.T) {
	e := newEnv(t)
	p := e.newPlaceAs(e.admin.token, e.cavidad, "Cueva del Agua", nil)
	status(t, e.upload(p, e.member.token, "club.png", "", png), http.StatusCreated)
	ana := e.site.Session(t, e.tx, "Ana", false)
	files := placePath(p, "/files")

	setVisibility := func(location string) {
		t.Helper()
		status(t, e.json("PUT", placePath(p, "/settings/visibility"), e.board.token,
			map[string]any{"place": "public", "location": location, "content": "public", "edit": "registered"}), http.StatusOK)
	}
	setVisibility("private")
	errorCode(t, e.asSite("GET", files, ana, nil), http.StatusForbidden, "forbidden")
	errorCode(t, e.asSite("GET", files+"/1/file", ana, nil), http.StatusForbidden, "forbidden")
	errorCode(t, e.uploadAsSite(p, ana, "mine.png", png), http.StatusForbidden, "forbidden")
	status(t, e.json("GET", files, e.member.token, nil), http.StatusOK) // the club sees them

	setVisibility("registered")
	status(t, e.uploadAsSite(p, ana, "mine.png", png), http.StatusCreated)
	type listed struct {
		FileName  string `json:"file_name"`
		Removable bool   `json:"removable"`
	}
	removable := func(rec *httptest.ResponseRecorder) map[string]bool {
		t.Helper()
		status(t, rec, http.StatusOK)
		got := map[string]bool{}
		for _, f := range decode[[]listed](t, rec) {
			got[f.FileName] = f.Removable
		}
		return got
	}
	if got := removable(e.asSite("GET", files, ana, nil)); len(got) != 2 || !got["mine.png"] || got["club.png"] {
		t.Errorf("Ana removes what she attached and not the club's: %v", got)
	}
	if got := removable(e.json("GET", files, e.member.token, nil)); got["mine.png"] || got["club.png"] != true {
		t.Errorf("a member removes what they attached, not what others did: %v", got)
	}
	if got := removable(e.json("GET", files, e.board.token, nil)); !got["mine.png"] || !got["club.png"] {
		t.Errorf("whoever manages the place removes any: %v", got)
	}
	bea := e.site.Session(t, e.tx, "Bea", false)
	if got := removable(e.asSite("GET", files, bea, nil)); got["mine.png"] || got["club.png"] {
		t.Errorf("a person who attached nothing removes nothing: %v", got)
	}
}

// A person of the site finds out which systems there are, to say which one a cavity is in, and puts it in one only if
// they may edit it and every cavity of the system: the systems follow their cavities. How open a place is changes only
// for whoever manages it, which is a moderator and not the person who made the place.
func TestThePeopleOfTheSiteJoinCavitiesToSystemsAndNothingMore(t *testing.T) {
	e := newEnv(t)
	ana := e.site.Session(t, e.tx, "Ana", false)
	moderator := e.site.Session(t, e.tx, "Moni", true)
	empty := e.newSystem("Sistema vacío", nil)
	closed := e.newPlace(e.cavidad, "Cavidad cerrada", nil) // private: Ana does not know it exists
	secret := e.newSystem("Sistema cerrado", nil)
	status(t, e.json("PUT", fmt.Sprintf("/api/v1/systems/%d/places", secret.ID), e.member.token, map[string]any{"place_ids": []int64{closed.ID}}), http.StatusOK)

	type listed struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	rec := e.asSite("GET", "/api/v1/systems", ana, nil)
	status(t, rec, http.StatusOK)
	var seen []listed
	if err := json.Unmarshal(rec.Body.Bytes(), &seen); err != nil || len(seen) != 1 || seen[0].ID != empty.ID {
		t.Fatalf("Ana sees the systems that she may know: %v %s", err, rec.Body.String())
	}
	if all := decode[[]listed](t, e.json("GET", "/api/v1/systems", e.member.token, nil)); len(all) != 2 {
		t.Errorf("a member sees them all: %v", all)
	}

	// She makes a cavity, and puts it in the system that is empty; in the other she cannot, and it stays as it was.
	rec = e.asSite("POST", "/api/v1/places", ana, body(e.cavidad, "Cueva de Ana", map[string]any{"system_id": empty.ID}))
	status(t, rec, http.StatusCreated)
	mine := decode[places.Place](t, rec)
	if mine.SystemID == nil || *mine.SystemID != empty.ID {
		t.Fatalf("the cavity is in the system: %+v", mine.SystemID)
	}
	rec = e.asSite("PUT", placePath(mine, ""), ana, body(e.cavidad, "Cueva de Ana", map[string]any{"system_id": secret.ID, "base_revision": mine.Revision}))
	status(t, rec, http.StatusOK)
	if got := decode[places.Place](t, rec); got.SystemID == nil || *got.SystemID != empty.ID {
		t.Errorf("a system whose cavities she may not edit is not joined: %v", got.SystemID)
	}

	// How open a place is changes for whoever manages it: the person who made it, and a moderator; not another person.
	open := map[string]any{"place": "public", "location": "registered", "content": "registered", "edit": "registered"}
	bea := e.site.Session(t, e.tx, "Bea", false)
	errorCode(t, e.asSite("PUT", placePath(mine, "/settings/visibility"), bea, open), http.StatusForbidden, "forbidden")
	manageable := func(session string) bool {
		rec := e.asSite("GET", placePath(mine, ""), session, nil)
		status(t, rec, http.StatusOK)
		return decode[places.Place](t, rec).Manageable
	}
	if !manageable(ana) || manageable(bea) || !manageable(moderator) {
		t.Errorf("the place says who manages it: she %v, another %v, the moderator %v", manageable(ana), manageable(bea), manageable(moderator))
	}
	status(t, e.asSite("PUT", placePath(closed, "/settings/visibility"), moderator, open), http.StatusOK)
	if all := decode[[]listed](t, e.asSite("GET", "/api/v1/systems", ana, nil)); len(all) != 2 {
		t.Errorf("a moderator opened the cavity, so the system is there for her: %v", all)
	}
}

// Whoever made a place manages it: they delete it, open it more or less and say who it is granted to, even after somebody else
// has changed it; a person who did not make it does none of that.
func TestWhoMadeAPlaceManagesIt(t *testing.T) {
	e := newEnv(t)
	ana := e.site.Session(t, e.tx, "Ana", false)
	bea := e.site.Session(t, e.tx, "Bea", false)
	read := func(id int64, session string) places.Place {
		rec := e.asSite("GET", fmt.Sprintf("/api/v1/places/%d", id), session, nil)
		status(t, rec, http.StatusOK)
		return decode[places.Place](t, rec)
	}

	rec := e.asSite("POST", "/api/v1/places", ana, body(e.cavidad, "Cueva de Ana", nil))
	status(t, rec, http.StatusCreated)
	mine := decode[places.Place](t, rec)
	// Bea changes it (it is open to editing), and Ana still manages it; Bea does not.
	status(t, e.asSite("PUT", placePath(mine, ""), bea, body(e.cavidad, "Cueva de Ana", map[string]any{"altitude_m": 900})), http.StatusOK)
	if got := read(mine.ID, ana); !got.Manageable {
		t.Errorf("Ana made it and does not manage it: %+v", got.Grants)
	}
	if got := read(mine.ID, bea); got.Manageable {
		t.Errorf("Bea manages what she did not make")
	}
	for _, r := range []struct{ method, path string }{
		{"GET", placePath(mine, "/settings/grants")}, {"DELETE", placePath(mine, "")},
	} {
		errorCode(t, e.asSite(r.method, r.path, bea, nil), http.StatusForbidden, "forbidden")
	}
	// Ana closes it to editing, which Bea can no longer do, and then deletes it.
	status(t, e.asSite("PUT", placePath(mine, "/settings/visibility"), ana,
		map[string]any{"place": "public", "location": "private", "content": "private", "edit": "private"}), http.StatusOK)
	errorCode(t, e.asSite("PUT", placePath(mine, ""), bea, body(e.cavidad, "Cueva de Ana", map[string]any{"altitude_m": 100})), http.StatusForbidden, "forbidden")
	status(t, e.asSite("GET", placePath(mine, "/settings/grants"), ana, nil), http.StatusOK)
	status(t, e.asSite("DELETE", placePath(mine, ""), ana, nil), http.StatusNoContent)
	errorCode(t, e.asSite("GET", placePath(mine, ""), ana, nil), http.StatusNotFound, "not_found")

	// A member who makes one manages it too, besides the admins and the board of the club.
	made := e.newPlace(e.cavidad, "Del miembro", nil)
	if got := decode[places.Place](t, e.json("GET", placePath(made, ""), e.member.token, nil)); !got.Manageable {
		t.Errorf("the member who made it: %+v", got.Grants)
	}
}

// The places that existed before the people who made them managed them are granted, to manage, to their makers by a migration; it is
// run here again on a place whose grant was taken away, and it brings it back without touching the rest.
func TestTheMigrationGrantsThePlacesToTheirMakers(t *testing.T) {
	e := newEnv(t)
	ana := e.site.Session(t, e.tx, "Ana", false)
	rec := e.asSite("POST", "/api/v1/places", ana, body(e.cavidad, "Cueva de Ana", nil))
	status(t, rec, http.StatusCreated)
	mine := decode[places.Place](t, rec)
	club := e.newPlace(e.cavidad, "Cueva del club", nil)

	ctx := context.Background()
	if _, err := e.tx.Exec(ctx, `DELETE FROM catalogue.place_grants WHERE level = 'manage' AND principal LIKE 'person:%'`); err != nil {
		t.Fatal(err)
	}
	sql, err := os.ReadFile("../../db/migrations/00008_owners_manage.sql")
	if err != nil {
		t.Fatal(err)
	}
	up, _, _ := strings.Cut(strings.TrimPrefix(string(sql), "-- +goose Up"), "-- +goose Down")
	if _, err := e.tx.Exec(ctx, up); err != nil {
		t.Fatal(err)
	}
	// Running it twice changes nothing.
	if _, err := e.tx.Exec(ctx, up); err != nil {
		t.Fatal(err)
	}
	if got := decode[places.Place](t, e.asSite("GET", placePath(mine, ""), ana, nil)); !got.Manageable || len(got.Grants) != 1 {
		t.Errorf("Ana manages what she made: %v", got.Grants)
	}
	if got := decode[places.Place](t, e.json("GET", placePath(club, ""), e.member.token, nil)); !got.Manageable {
		t.Errorf("the member manages what they made: %v", got.Grants)
	}
}
