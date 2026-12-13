package places_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/cespedes/cuevasysimas/internal/access"
	"github.com/cespedes/cuevasysimas/internal/places"
	"github.com/cespedes/cuevasysimas/internal/testutil"
)

// siteAccount is the account of a person who registered in the site itself, the issuer of which is the
// catalogue.
func siteAccount(t *testing.T, tx pgx.Tx, name string) int64 {
	t.Helper()
	var id int64
	if err := tx.QueryRow(context.Background(), `INSERT INTO catalogue.accounts (kind, display_name) VALUES ('person', $1) RETURNING id`, name).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(context.Background(), `INSERT INTO catalogue.account_identities (issuer, subject, account_id) VALUES ('cuevasysimas', $1, $2)`, name+"-subject", id); err != nil {
		t.Fatal(err)
	}
	return id
}

var (
	clubViewer       = access.Viewer{Issuer: testutil.IntranetIssuer, Subject: "club", Groups: []string{testutil.ClubGroup}, Trusted: true}
	registeredViewer = access.Viewer{Issuer: "cuevasysimas", Subject: "ana"}
)

type revEnv struct {
	*env
	club, ana int64
	place     places.Place
}

// newRevEnv makes a place open to the registered, as the site makes them, by the club's account.
func newRevEnv(t *testing.T) *revEnv {
	t.Helper()
	e := newEnv(t)
	r := &revEnv{env: e, club: testutil.CatalogueAccount(t, e.tx, e.member.user), ana: siteAccount(t, e.tx, "Ana")}
	lat, lon := 40.85, -3.65
	desc := "Una cueva estrecha."
	v := places.OpenVisibility
	p, err := e.service.CreatePlace(context.Background(), r.club, places.Input{
		TypeID: e.cavidad, SubtypeID: &e.subCueva, Name: "Cueva del Agua", AreaID: valdemanco, Lat: &lat, Lon: &lon,
		Description: &desc, State: "open", Visibility: &v, Grants: places.CreatorGrants(clubViewer),
	})
	if err != nil {
		t.Fatal(err)
	}
	r.place = p
	return r
}

// sent is what the form of a place sends, from the place as it is.
func (r *revEnv) sent(p places.Place) places.Edit {
	base, err := r.service.LatestRevision(context.Background(), p.ID)
	if err != nil {
		r.t.Fatal(err)
	}
	in := places.Input{
		TypeID: p.TypeID, Name: p.Name, AltNames: p.AltNames, State: string(p.State), SubtypeID: p.SubtypeID, AreaID: p.AreaID,
		Lat: &p.Lat, Lon: &p.Lon, AltitudeM: p.AltitudeM, Access: p.Access, Description: p.Description, DepthM: p.DepthM,
		HorizontalLengthM: p.HorizontalLengthM, GeologyID: p.GeologyID, TechnicalSheet: p.TechnicalSheet,
	}
	var points []places.PointInput
	for _, pt := range p.Points {
		lat, lon := pt.Lat, pt.Lon
		points = append(points, places.PointInput{Kind: string(pt.Kind), Name: pt.Name, Lat: &lat, Lon: &lon, AltitudeM: pt.AltitudeM, Note: pt.Note})
	}
	return places.Edit{Base: base, Input: in, Points: points}
}

func (r *revEnv) history(limit int) []places.HistoryEntry {
	r.t.Helper()
	h, err := r.service.History(context.Background(), r.place.ID, limit)
	if err != nil {
		r.t.Fatal(err)
	}
	return h
}

func fields(changes []places.Change) string {
	var f []string
	for _, c := range changes {
		f = append(f, c.Field)
	}
	return strings.Join(f, ",")
}

func str(s string) *string { return &s }

// Whoever writes a place leaves a revision, and each says who, what kind it is and what it changed.
func TestEveryChangeLeavesARevision(t *testing.T) {
	r := newRevEnv(t)
	ctx := context.Background()
	if h := r.history(10); len(h) != 1 || h[0].Kind != "create" || h[0].Number != 1 || h[0].Author.Name == "" {
		t.Fatalf("a new place has its creation: %+v", h)
	}

	// Through the clients' API paths, which know nothing of revisions.
	lat, lon := 40.86, -3.66
	if _, err := r.service.AddPoint(ctx, r.place.ID, r.club, places.PointInput{Kind: "parking", Name: str("El aparcamiento"), Lat: &lat, Lon: &lon}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.service.Patch(ctx, r.place.ID, r.club, clubViewer, nil, "", func(in places.Input) (places.Input, error) {
		in.Name = "Cueva del Agua Fría"
		return in, nil
	}); err != nil {
		t.Fatal(err)
	}
	v := places.OpenVisibility
	v.Location = places.AudiencePrivate
	if _, err := r.service.SetVisibility(ctx, r.place.ID, r.club, v); err != nil {
		t.Fatal(err)
	}

	h := r.history(10)
	if len(h) != 4 {
		t.Fatalf("four revisions, got %d: %+v", len(h), h)
	}
	// Newest first, each with what it changed with respect to the one before it.
	for i, want := range []string{"visibility", "name", "points", ""} {
		if got := fields(h[i].Changes); got != want {
			t.Errorf("revision %d changed %q, want %q", h[i].Number, got, want)
		}
		if h[i].Number != 4-i {
			t.Errorf("numbers: %d at %d", h[i].Number, i)
		}
	}
	if h[1].Changes[0].Old != "Cueva del Agua" || h[1].Changes[0].New != "Cueva del Agua Fría" {
		t.Errorf("the name change: %+v", h[1].Changes[0])
	}
	if !strings.Contains(h[2].Changes[0].New, "parking «El aparcamiento» 40.86000, -3.66000") {
		t.Errorf("the point: %+v", h[2].Changes[0])
	}
	if !strings.Contains(h[0].Changes[0].Old, "localización: registrados") || !strings.Contains(h[0].Changes[0].New, "localización: privado") {
		t.Errorf("the visibility: %+v", h[0].Changes[0])
	}
	// The limit shows fewer, and the oldest of them still says what it changed.
	if two := r.history(2); len(two) != 2 || fields(two[1].Changes) != "name" {
		t.Errorf("with a limit: %+v", two)
	}
}

// The only thing that touches the row of a place and is not a change is looking at what OpenStreetMap says;
// linking the element is one.
func TestLookingAtOpenStreetMapIsNotAChange(t *testing.T) {
	r := newRevEnv(t)
	ctx := context.Background()
	mirror(t, r.env, 77)
	if _, err := r.service.LinkOsm(ctx, r.place.ID, r.club, "node", 77); err != nil {
		t.Fatal(err)
	}
	if h := r.history(10); len(h) != 2 || fields(h[0].Changes) != "osm" {
		t.Fatalf("linking the element is a change: %+v", h)
	}
	if _, err := r.service.ReviewOsm(ctx, r.place.ID); err != nil {
		t.Fatal(err)
	}
	if h := r.history(10); len(h) != 2 {
		t.Errorf("looking at the element is not: %d revisions", len(h))
	}
}

func TestEditingAPlaceAsARegisteredPerson(t *testing.T) {
	r := newRevEnv(t)
	ctx := context.Background()
	e := r.sent(r.place)
	e.Input.Name = "Cueva del Agua Fría"
	e.Input.Description = str("Una cueva estrecha y fría.")
	e.Input.AltNames = []string{"La Fría"}
	e.Summary = "  Corrijo el nombre  "
	lat, lon := 40.86, -3.66
	e.Points = append(e.Points, places.PointInput{Kind: "parking", Lat: &lat, Lon: &lon})
	p, err := r.service.Edit(ctx, r.place.ID, r.ana, registeredViewer, e)
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "Cueva del Agua Fría" || len(p.Points) != 1 || p.UpdatedBy != "Ana" {
		t.Errorf("the place: %+v", p)
	}
	h := r.history(10)
	if len(h) != 2 || h[0].Kind != "edit" || h[0].Summary != "Corrijo el nombre" || h[0].Author.Name != "Ana" || h[0].Author.Origin != "" {
		t.Fatalf("history: %+v", h)
	}
	if got := fields(h[0].Changes); got != "name,alt_names,description,points" {
		t.Errorf("changed: %s", got)
	}
	// The author of the creation is a person of a client, who the registered know only by the client; the
	// moderators and the people of the same client know them by name.
	if h[1].Author.Origin == "" || h[1].Author.Issuer != testutil.IntranetIssuer {
		t.Errorf("origin of a person of a client: %+v", h[1].Author)
	}
	if got := h[1].Author.Label(registeredViewer, now); got != h[1].Author.Origin {
		t.Errorf("a registered person sees only the client: %q", got)
	}
	if got := h[1].Author.Label(access.Anonymous(), now); got != h[1].Author.Origin {
		t.Errorf("nor does anybody else: %q", got)
	}
	moderator := access.Viewer{Issuer: testutil.IntranetIssuer, Subject: "m", Groups: []string{testutil.ClubGroup}, Roles: []string{"admin"}, Trusted: true}
	if got := h[1].Author.Label(moderator, now); got != h[1].Author.Name {
		t.Errorf("a moderator sees the name: %q", got)
	}
	sameClient := access.Viewer{Issuer: testutil.IntranetIssuer, Subject: "n", Groups: []string{"other-group"}}
	if got := h[1].Author.Label(sameClient, now); got != h[1].Author.Name {
		t.Errorf("a person of the same client sees the name: %q", got)
	}
	otherClient := access.Viewer{Issuer: "other-org", Subject: "o", Groups: []string{testutil.ClubGroup}, Roles: []string{"admin"}, Trusted: false}
	if got := h[1].Author.Label(otherClient, now); got != h[1].Author.Origin {
		t.Errorf("an admin of another organization does not: %q", got)
	}
	if got := h[0].Author.Label(access.Anonymous(), now); got != "Ana" {
		t.Errorf("a person who registered in the site is shown by name: %q", got)
	}
}

func TestWhoMayEdit(t *testing.T) {
	r := newRevEnv(t)
	ctx := context.Background()
	// A place that only the club edits is not edited by a registered person, though they see it.
	v := places.OpenVisibility
	v.Edit = places.AudiencePrivate
	if _, err := r.service.SetVisibility(ctx, r.place.ID, r.club, v); err != nil {
		t.Fatal(err)
	}
	e := r.sent(r.place)
	e.Input.Name = "Otro nombre"
	if _, err := r.service.Edit(ctx, r.place.ID, r.ana, registeredViewer, e); !errors.Is(err, places.ErrNotEditable) {
		t.Errorf("a registered person on a place of the club: %v", err)
	}
	if _, err := r.service.Edit(ctx, r.place.ID, r.ana, access.Anonymous(), e); !errors.Is(err, places.ErrNotEditable) {
		t.Errorf("anonymous: %v", err)
	}
	if _, err := r.service.Edit(ctx, r.place.ID, r.club, clubViewer, e); err != nil {
		t.Errorf("the club: %v", err)
	}
	if _, err := r.service.Edit(ctx, 987654, r.club, clubViewer, e); !errors.Is(err, places.ErrNotFound) {
		t.Errorf("a place that is not there: %v", err)
	}
}

// A registered person who may not see where a place is leaves it as it is, whatever the form sent, and its points too.
func TestWhatAPersonMayNotSeeIsNotChanged(t *testing.T) {
	r := newRevEnv(t)
	ctx := context.Background()
	lat, lon := 40.86, -3.66
	if _, err := r.service.AddPoint(ctx, r.place.ID, r.club, places.PointInput{Kind: "parking", Lat: &lat, Lon: &lon}); err != nil {
		t.Fatal(err)
	}
	v := places.OpenVisibility
	v.Location = places.AudiencePrivate
	if _, err := r.service.SetVisibility(ctx, r.place.ID, r.club, v); err != nil {
		t.Fatal(err)
	}
	current, _ := r.service.GetPlace(ctx, r.place.ID)
	// What the form of that person sends has no location (they were never shown it): zeros and nothing.
	zero, zlon := 0.0, 0.0
	e := r.sent(current)
	e.Input.Name = "Cueva del Agua Fría"
	e.Input.Lat, e.Input.Lon, e.Input.Access = &zero, &zlon, str("pisa aquí")
	e.Points = nil
	p, err := r.service.Edit(ctx, r.place.ID, r.ana, registeredViewer, e)
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "Cueva del Agua Fría" || p.Lat != 40.85 || p.Lon != -3.65 || p.Access != nil || len(p.Points) != 1 {
		t.Errorf("only what she may see changed: %+v", p)
	}
}

func TestEditConflictsAndNoChange(t *testing.T) {
	r := newRevEnv(t)
	ctx := context.Background()
	stale := r.sent(r.place)
	stale.Input.Name = "Nombre de Ana"

	// Somebody else saves first.
	other := r.sent(r.place)
	other.Input.Description = str("Texto de otra persona.")
	if _, err := r.service.Edit(ctx, r.place.ID, r.club, clubViewer, other); err != nil {
		t.Fatal(err)
	}
	if _, err := r.service.Edit(ctx, r.place.ID, r.ana, registeredViewer, stale); !errors.Is(err, places.ErrEditConflict) {
		t.Fatalf("a stale form: %v", err)
	}
	if h := r.history(10); len(h) != 2 {
		t.Errorf("a conflict leaves nothing: %d revisions", len(h))
	}
	current, _ := r.service.GetPlace(ctx, r.place.ID)
	if current.Name != "Cueva del Agua" || *current.Description != "Texto de otra persona." {
		t.Errorf("the place is what the other person left: %+v", current)
	}

	// An edit that changes nothing makes no revision, and leaves who changed it as it was.
	same := r.sent(current)
	if _, err := r.service.Edit(ctx, r.place.ID, r.ana, registeredViewer, same); !errors.Is(err, places.ErrNothingChanged) {
		t.Errorf("no change: %v", err)
	}
	after, _ := r.service.GetPlace(ctx, r.place.ID)
	if h := r.history(10); len(h) != 2 || after.UpdatedBy != current.UpdatedBy {
		t.Errorf("no change leaves nothing: %d revisions, updated by %q", len(h), after.UpdatedBy)
	}
}

func TestRestoringARevision(t *testing.T) {
	r := newRevEnv(t)
	ctx := context.Background()
	// Ana vandalises it; the club's member restores the first revision.
	e := r.sent(r.place)
	e.Input.Name = "AAAAAAA"
	e.Input.Description = str("spam")
	lat, lon := 1.0, 1.0
	e.Points = []places.PointInput{{Kind: "other", Lat: &lat, Lon: &lon}}
	if _, err := r.service.Edit(ctx, r.place.ID, r.ana, registeredViewer, e); err != nil {
		t.Fatal(err)
	}
	// An admin changes how open it is meanwhile: a restore must not undo that.
	v := places.OpenVisibility
	v.Content = places.AudienceRegistered
	if _, err := r.service.SetVisibility(ctx, r.place.ID, r.club, v); err != nil {
		t.Fatal(err)
	}
	base, _ := r.service.LatestRevision(ctx, r.place.ID)
	p, err := r.service.Revert(ctx, r.place.ID, r.club, clubViewer, 1, base, "Deshago el vandalismo")
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "Cueva del Agua" || *p.Description != "Una cueva estrecha." || len(p.Points) != 0 {
		t.Errorf("restored: %+v", p)
	}
	if p.Visibility.Content != places.AudienceRegistered {
		t.Errorf("the visibility is not restored: %+v", p.Visibility)
	}
	h := r.history(10)
	if h[0].Kind != "revert" || h[0].Reverts != 1 || h[0].Summary != "Deshago el vandalismo" || fields(h[0].Changes) != "name,description,points" {
		t.Errorf("the revert: %+v", h[0])
	}
	if len(h) != 4 {
		t.Errorf("nothing was deleted from the history: %d", len(h))
	}
	if _, err := r.service.Revert(ctx, r.place.ID, r.club, clubViewer, 99, h[0].Number, ""); !errors.Is(err, places.ErrRevisionNotFound) {
		t.Errorf("a revision that is not there: %v", err)
	}
	if _, err := r.service.Revert(ctx, r.place.ID, r.club, clubViewer, 1, 1, ""); !errors.Is(err, places.ErrEditConflict) {
		t.Errorf("a restore against an old revision: %v", err)
	}
	// Restoring what is already so changes nothing.
	base, _ = r.service.LatestRevision(ctx, r.place.ID)
	if _, err := r.service.Revert(ctx, r.place.ID, r.club, clubViewer, h[0].Number, base, ""); !errors.Is(err, places.ErrNothingChanged) {
		t.Errorf("restoring the same: %v", err)
	}
}

func TestEditsAreChecked(t *testing.T) {
	r := newRevEnv(t)
	ctx := context.Background()
	try := func(change func(*places.Edit)) error {
		e := r.sent(r.place)
		change(&e)
		_, err := r.service.Edit(ctx, r.place.ID, r.ana, registeredViewer, e)
		return err
	}
	long := strings.Repeat("a", places.MaxTextLength+1)
	if err := try(func(e *places.Edit) { e.Input.Description = &long }); !errors.Is(err, places.ErrTextTooLong) {
		t.Errorf("a long text: %v", err)
	}
	if err := try(func(e *places.Edit) { e.Input.Name = strings.Repeat("n", places.MaxNameLength+1) }); !errors.Is(err, places.ErrTextTooLong) {
		t.Errorf("a long name: %v", err)
	}
	if err := try(func(e *places.Edit) { e.Summary = strings.Repeat("s", places.MaxSummaryLength+1) }); !errors.Is(err, places.ErrTextTooLong) {
		t.Errorf("a long note: %v", err)
	}
	if err := try(func(e *places.Edit) {
		lat, lon := 1.0, 1.0
		for range places.MaxPoints + 1 {
			e.Points = append(e.Points, places.PointInput{Kind: "other", Lat: &lat, Lon: &lon})
		}
	}); !errors.Is(err, places.ErrTooManyPoints) {
		t.Errorf("too many points: %v", err)
	}
	if err := try(func(e *places.Edit) { e.Input.Name = "  " }); !errors.Is(err, places.ErrBlankName) {
		t.Errorf("a blank name: %v", err)
	}
	if err := try(func(e *places.Edit) { bad := 91.0; e.Input.Lat = &bad }); !errors.Is(err, places.ErrInvalidCoords) {
		t.Errorf("a coordinate: %v", err)
	}
	if err := try(func(e *places.Edit) { e.Points = []places.PointInput{{Kind: "nonsense"}} }); !errors.Is(err, places.ErrInvalidPointKind) {
		t.Errorf("a point: %v", err)
	}
	if err := try(func(e *places.Edit) { e.Input.AreaID = 987654321 }); !errors.Is(err, places.ErrUnknownArea) {
		t.Errorf("a zone: %v", err)
	}
	if h := r.history(10); len(h) != 1 {
		t.Errorf("none of them left a revision: %d", len(h))
	}
}

func TestLimitsOfWhatAPersonDoes(t *testing.T) {
	r := newRevEnv(t)
	ctx := context.Background()
	if err := r.service.CheckEditRate(ctx, r.ana, true); err != nil {
		t.Fatalf("a new person: %v", err)
	}
	for i := range places.MaxEditsPerHour {
		e := r.sent(mustGet(t, r, r.place.ID))
		e.Input.Name = "Cueva " + strings.Repeat("x", i+1)
		if _, err := r.service.Edit(ctx, r.place.ID, r.ana, registeredViewer, e); err != nil {
			t.Fatalf("edit %d: %v", i, err)
		}
	}
	if err := r.service.CheckEditRate(ctx, r.ana, false); !errors.Is(err, places.ErrTooManyEdits) {
		t.Errorf("after %d changes: %v", places.MaxEditsPerHour, err)
	}
	if err := r.service.CheckEditRate(ctx, r.club, false); err != nil {
		t.Errorf("somebody else is not limited by it: %v", err)
	}
}

func mustGet(t *testing.T, r *revEnv, id int64) places.Place {
	t.Helper()
	p, err := r.service.GetPlace(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLimitOfNewPlaces(t *testing.T) {
	r := newRevEnv(t)
	ctx := context.Background()
	lat, lon := 40.0, -3.0
	for i := range places.MaxCreationsPerDay {
		v := places.OpenVisibility
		if _, err := r.service.CreatePlace(ctx, r.ana, places.Input{
			TypeID: r.cavidad, SubtypeID: &r.subCueva, Name: "Nueva " + strings.Repeat("x", i+1), AreaID: valdemanco, Lat: &lat, Lon: &lon, Visibility: &v,
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.service.CheckEditRate(ctx, r.ana, true); !errors.Is(err, places.ErrTooManyCreations) && !errors.Is(err, places.ErrTooManyEdits) {
		t.Errorf("too many places: %v", err)
	}
}

func TestReports(t *testing.T) {
	r := newRevEnv(t)
	ctx := context.Background()
	if err := r.service.Report(ctx, r.place.ID, r.ana, "  El texto es publicidad  "); err != nil {
		t.Fatal(err)
	}
	var reason string
	if err := r.tx.QueryRow(ctx, `SELECT reason FROM catalogue.place_reports WHERE place_id = $1`, r.place.ID).Scan(&reason); err != nil || reason != "El texto es publicidad" {
		t.Errorf("kept: %q %v", reason, err)
	}
	for _, bad := range []string{"", "no", strings.Repeat("x", places.MaxReportReasonLength+1)} {
		if err := r.service.Report(ctx, r.place.ID, r.ana, bad); !errors.Is(err, places.ErrInvalidReport) {
			t.Errorf("%d characters: %v", len(bad), err)
		}
	}
	if err := r.service.Report(ctx, 987654, r.ana, "no existe"); !errors.Is(err, places.ErrNotFound) {
		t.Errorf("a place that is not there: %v", err)
	}
	for range places.MaxReportsPerDay {
		_ = r.service.Report(ctx, r.place.ID, r.ana, "otra vez")
	}
	if err := r.service.Report(ctx, r.place.ID, r.ana, "una más"); !errors.Is(err, places.ErrTooManyReports) {
		t.Errorf("too many: %v", err)
	}
}

func TestANewPlaceCanStartOpen(t *testing.T) {
	r := newRevEnv(t)
	if r.place.Visibility != places.OpenVisibility {
		t.Errorf("visibility: %+v", r.place.Visibility)
	}
	lat, lon := 40.0, -3.0
	bad := places.Visibility{Place: places.AudiencePrivate, Location: places.AudiencePublic, Content: places.AudiencePrivate}
	if _, err := r.service.CreatePlace(context.Background(), r.club, places.Input{
		TypeID: r.cavidad, SubtypeID: &r.subCueva, Name: "X", AreaID: valdemanco, Lat: &lat, Lon: &lon, Visibility: &bad,
	}); !errors.Is(err, places.ErrVisibilityTooOpen) {
		t.Errorf("a visibility that contradicts itself: %v", err)
	}
	// With none, it is the club's.
	p, err := r.service.CreatePlace(context.Background(), r.club, places.Input{
		TypeID: r.cavidad, SubtypeID: &r.subCueva, Name: "Y", AreaID: valdemanco, Lat: &lat, Lon: &lon,
	})
	if err != nil || p.Visibility != (places.Visibility{Place: places.AudiencePrivate, Location: places.AudiencePrivate, Content: places.AudiencePrivate, Edit: places.AudiencePrivate}) {
		t.Errorf("by default: %+v %v", p.Visibility, err)
	}
}

func TestDeletingAPlaceDeletesItsHistoryAndReports(t *testing.T) {
	r := newRevEnv(t)
	ctx := context.Background()
	if err := r.service.Report(ctx, r.place.ID, r.ana, "para borrar"); err != nil {
		t.Fatal(err)
	}
	if err := r.service.DeletePlace(ctx, r.place.ID); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := r.tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM catalogue.place_revisions WHERE place_id = $1) + (SELECT count(*) FROM catalogue.place_reports WHERE place_id = $1)`, r.place.ID).Scan(&n); err != nil || n != 0 {
		t.Errorf("left behind: %d %v", n, err)
	}
}
