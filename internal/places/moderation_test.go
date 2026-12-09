package places_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/cespedes/cuevasysimas/internal/access"
	"github.com/cespedes/cuevasysimas/internal/places"
)

var moderatorViewer = access.Viewer{Issuer: access.SiteIssuer, Subject: "mod", Trusted: true, Roles: []string{access.RoleAdmin}}

// rename changes the name of a place as the person's form would.
func (r *revEnv) rename(p places.Place, by int64, viewer access.Viewer, name string) places.Place {
	r.t.Helper()
	cur, err := r.service.GetPlace(context.Background(), p.ID)
	if err != nil {
		r.t.Fatal(err)
	}
	e := r.sent(cur)
	e.Input.Name = name
	out, err := r.service.Edit(context.Background(), p.ID, by, viewer, e)
	if err != nil {
		r.t.Fatalf("rename %q by %d: %v", name, by, err)
	}
	return out
}

// makePlace makes a place open to the registered, as the site does, by that account.
func (r *revEnv) makePlace(name string, by int64) places.Place {
	r.t.Helper()
	lat, lon := 40.85, -3.65
	desc := "Un lugar."
	v := places.OpenVisibility
	p, err := r.service.CreatePlace(context.Background(), by, places.Input{
		TypeID: r.cavidad, SubtypeID: &r.subCueva, Name: name, AreaID: valdemanco, Lat: &lat, Lon: &lon,
		Description: &desc, State: "open", Visibility: &v, Grants: places.CreatorGrants(clubViewer),
	})
	if err != nil {
		r.t.Fatal(err)
	}
	return p
}

func (r *revEnv) nameOf(p places.Place) string {
	r.t.Helper()
	cur, err := r.service.GetPlace(context.Background(), p.ID)
	if err != nil {
		r.t.Fatal(err)
	}
	return cur.Name
}

// A report waits until a moderator closes it, once, and says who did and what they wrote.
func TestReportQueue(t *testing.T) {
	r := newRevEnv(t)
	ctx := context.Background()
	bea := siteAccount(t, r.tx, "Bea")
	mod := siteAccount(t, r.tx, "Mod")
	if err := r.service.Report(ctx, r.place.ID, r.ana, "El texto es publicidad"); err != nil {
		t.Fatal(err)
	}
	if err := r.service.Report(ctx, r.place.ID, bea, "Está repetido"); err != nil {
		t.Fatal(err)
	}
	if n, err := r.service.CountOpenReports(ctx); err != nil || n != 2 {
		t.Fatalf("two wait: %d %v", n, err)
	}
	open, err := r.service.ListReports(ctx, true, 10)
	if err != nil || len(open) != 2 {
		t.Fatalf("open: %+v %v", open, err)
	}
	if open[0].Reason != "El texto es publicidad" || open[0].Reporter != "Ana" || open[0].ReporterID != r.ana || open[0].PlaceName != "Cueva del Agua" ||
		!open[0].Open || open[0].OtherOpen != 1 || open[1].Reporter != "Bea" {
		t.Errorf("the oldest first, each with the others of its place: %+v", open)
	}

	if err := r.service.ResolveReport(ctx, open[0].ID, mod, strings.Repeat("x", places.MaxResolutionLength+1)); !errors.Is(err, places.ErrInvalidResolution) {
		t.Errorf("a long note: %v", err)
	}
	if err := r.service.ResolveReport(ctx, open[0].ID, mod, "  Borrado el texto  "); err != nil {
		t.Fatal(err)
	}
	if err := r.service.ResolveReport(ctx, open[0].ID, mod, ""); !errors.Is(err, places.ErrReportNotFound) {
		t.Errorf("closing twice: %v", err)
	}
	if err := r.service.ResolveReport(ctx, 987654, mod, ""); !errors.Is(err, places.ErrReportNotFound) {
		t.Errorf("a report that does not exist: %v", err)
	}
	if err := r.service.ResolveReport(ctx, open[1].ID, mod, ""); err != nil {
		t.Fatal(err)
	}

	if n, _ := r.service.CountOpenReports(ctx); n != 0 {
		t.Errorf("none waits: %d", n)
	}
	if left, _ := r.service.ListReports(ctx, true, 10); len(left) != 0 {
		t.Errorf("open: %+v", left)
	}
	closed, err := r.service.ListReports(ctx, false, 10)
	if err != nil || len(closed) != 2 {
		t.Fatalf("closed: %+v %v", closed, err)
	}
	if closed[1].Open || closed[1].ResolvedBy != "Mod" || closed[1].Resolution != "Borrado el texto" || closed[1].ResolvedAt.IsZero() || closed[0].Resolution != "" {
		t.Errorf("who closed it and what they wrote, the latest closed first: %+v", closed)
	}
}

// The list of changes has every change but the baselines, newest first, of everybody or of one account.
func TestRecentChanges(t *testing.T) {
	r := newRevEnv(t)
	ctx := context.Background()
	bea := siteAccount(t, r.tx, "Bea")
	r.rename(r.place, r.ana, registeredViewer, "Cueva de Ana")
	r.rename(r.place, bea, access.Viewer{Issuer: access.SiteIssuer, Subject: "bea"}, "Cueva de Bea")

	all, err := r.service.RecentChanges(ctx, 0, 10)
	if err != nil || len(all) != 3 {
		t.Fatalf("all: %+v %v", all, err)
	}
	if all[0].Author != "Bea" || all[0].Number != 3 || all[0].Kind != "edit" || all[0].PlaceName != "Cueva de Bea" || all[2].Kind != "create" {
		t.Errorf("newest first: %+v", all)
	}
	if mine, _ := r.service.RecentChanges(ctx, r.ana, 10); len(mine) != 1 || mine[0].AuthorID != r.ana {
		t.Errorf("of one account: %+v", mine)
	}
	if one, _ := r.service.RecentChanges(ctx, 0, 1); len(one) != 1 {
		t.Errorf("a limit: %+v", one)
	}
}

// Undoing what a person did puts back every place they changed, but only where theirs are the latest changes.
func TestUndoChangesOf(t *testing.T) {
	r := newRevEnv(t)
	ctx := context.Background()
	bea := siteAccount(t, r.tx, "Bea")
	beaViewer := access.Viewer{Issuer: access.SiteIssuer, Subject: "bea"}
	mod := siteAccount(t, r.tx, "Mod")
	since := time.Now().Add(-time.Hour)

	// A place that Ana vandalised twice: it goes back to how the club left it.
	p1 := r.place
	r.rename(p1, r.ana, registeredViewer, "VENDO PISOS")
	r.rename(p1, r.ana, registeredViewer, "VENDO PISOS BARATOS")
	// A place she changed and Bea changed after: Bea's work is not undone, and it is told.
	p2 := r.makePlace("Sima del Pino", r.club)
	r.rename(p2, r.ana, registeredViewer, "Sima vandalizada")
	r.rename(p2, bea, beaViewer, "Sima del Pino (arreglada)")
	// A place Ana made: there is nothing before her to go back to.
	p3 := r.makePlace("Hecha por Ana", r.ana)
	r.rename(p3, r.ana, registeredViewer, "Hecha por Ana 2")
	// A place whose first change by Ana is old: only what is inside the window goes, and the old one stays, so
	// the place goes back to how it was after it.
	p4 := r.makePlace("Torca del Haya", r.club)
	r.rename(p4, r.ana, registeredViewer, "Torca vieja de Ana")
	if _, err := r.tx.Exec(ctx, `UPDATE catalogue.place_revisions SET created_at = now() - interval '3 days' WHERE place_id = $1 AND number = 2`, p4.ID); err != nil {
		t.Fatal(err)
	}
	r.rename(p4, r.ana, registeredViewer, "Torca de Ana, otra vez")
	// A place that Ana did not touch.
	p5 := r.makePlace("Cueva tranquila", r.club)
	r.rename(p5, bea, beaViewer, "Cueva tranquila de Bea")

	res, err := r.service.UndoChangesOf(ctx, r.ana, mod, moderatorViewer, since, "Cambios deshechos por moderación")
	if err != nil {
		t.Fatal(err)
	}
	restored := map[int64]bool{}
	for _, s := range res.Restored {
		restored[s.PlaceID] = true
	}
	skipped := map[int64]string{}
	for _, s := range res.Skipped {
		skipped[s.PlaceID] = s.Reason
	}
	if len(res.Restored) != 2 || !restored[p1.ID] || !restored[p4.ID] {
		t.Errorf("restored: %+v", res.Restored)
	}
	if len(res.Skipped) != 2 || skipped[p2.ID] != places.SkipChangedSince || skipped[p3.ID] != places.SkipCreated {
		t.Errorf("skipped: %+v", res.Skipped)
	}
	if got := r.nameOf(p1); got != "Cueva del Agua" {
		t.Errorf("back to the club's: %q", got)
	}
	if got := r.nameOf(p2); got != "Sima del Pino (arreglada)" {
		t.Errorf("Bea's work stays: %q", got)
	}
	if got := r.nameOf(p3); got != "Hecha por Ana 2" {
		t.Errorf("what she made stays: %q", got)
	}
	if got := r.nameOf(p4); got != "Torca vieja de Ana" {
		t.Errorf("only inside the window: %q", got)
	}
	if got := r.nameOf(p5); got != "Cueva tranquila de Bea" {
		t.Errorf("what she did not touch: %q", got)
	}

	// Nothing is lost: the undo is a revert in the history, by the moderator, with the note, and it can be undone.
	h, err := r.service.History(ctx, p1.ID, 10)
	if err != nil || len(h) != 4 || h[0].Kind != "revert" || h[0].Reverts != 1 || h[0].Author.Name != "Mod" || h[0].Summary != "Cambios deshechos por moderación" {
		t.Fatalf("history: %+v %v", h, err)
	}

	// Doing it again finds the places as they were left: nothing is left to do.
	again, err := r.service.UndoChangesOf(ctx, r.ana, mod, moderatorViewer, since, "otra vez")
	if err != nil || len(again.Restored) != 0 {
		t.Errorf("again: %+v %v", again, err)
	}
}
