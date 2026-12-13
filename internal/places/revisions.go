package places

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/cespedes/cuevasysimas/internal/access"
)

// Every change to a place is a revision: who made it, when, a note, and the whole state of the place after it
// (Snapshot). The database records them (migration 00004: a trigger on the places, so that whoever writes
// one, the clients' API, the site or a script, leaves one); this file reads them, edits a place against a
// revision (so that two people editing at once do not overwrite each other) and restores an earlier one.
// Restoring never deletes anything: it is a new revision that says what it restored, so a vandal and the
// person who undoes them are both in the history.

var (
	// ErrEditConflict means the place was changed by somebody else since the person opened the form.
	ErrEditConflict = errors.New("the place was changed by somebody else since you opened it")
	// ErrNothingChanged means an edit that leaves the place as it was: it makes no revision.
	ErrNothingChanged = errors.New("the edit changes nothing")
	// ErrNotEditable means the viewer may not change the place.
	ErrNotEditable = errors.New("you may not change this place")
	// ErrRevisionNotFound is a revision that is not there.
	ErrRevisionNotFound = errors.New("revision not found")
	// ErrTooManyEdits and ErrTooManyCreations say a person has changed or made too many places lately.
	ErrTooManyEdits     = errors.New("too many changes lately: try again later")
	ErrTooManyCreations = errors.New("too many places made lately: try again later")
	// ErrTextTooLong is a text longer than the limit, which keeps the history from filling with it.
	ErrTextTooLong = errors.New("a text of the place is too long")
	// ErrTooManyPoints is more points than a place may have.
	ErrTooManyPoints = errors.New("a place has at most 30 other points")
	// ErrInvalidReport is a reason that is too short or too long.
	ErrInvalidReport = errors.New("a report needs a reason of 3 to 1000 characters")
	// ErrTooManyReports says a person has reported too much lately.
	ErrTooManyReports = errors.New("too many reports lately: try again later")
)

// The limits of what a person who is not the club's can do in an hour or a day, and of the size of a place.
const (
	MaxEditsPerHour       = 30
	MaxCreationsPerDay    = 10
	MaxReportsPerDay      = 10
	MaxNameLength         = 200
	MaxTextLength         = 30000
	MaxPoints             = 30
	MaxSummaryLength      = 300
	MaxReportReasonLength = 1000
)

// SnapshotPoint is one of the other points of a place, as a revision keeps it.
type SnapshotPoint struct {
	Kind      PointKind `json:"kind"`
	Name      *string   `json:"name"`
	Lat       float64   `json:"lat"`
	Lon       float64   `json:"lon"`
	AltitudeM *int      `json:"altitude_m"`
	Note      *string   `json:"note"`
}

// Snapshot is the state of a place after a revision: what a person edits, its points, and what is not theirs
// to edit (the visibility, the OpenStreetMap element and the system), which is kept to say that it changed.
// The function catalogue.place_snapshot makes it.
type Snapshot struct {
	TypeID            int64      `json:"type_id"`
	SubtypeID         *int64     `json:"subtype_id"`
	Name              string     `json:"name"`
	AltNames          []string   `json:"alt_names"`
	State             *string    `json:"state"`
	AreaID            int64      `json:"area_id"`
	Lat               float64    `json:"lat"`
	Lon               float64    `json:"lon"`
	AltitudeM         *int       `json:"altitude_m"`
	DepthM            *int       `json:"depth_m"`
	HorizontalLengthM *int       `json:"horizontal_length_m"`
	GeologyID         *int64     `json:"geology_id"`
	Access            *string    `json:"access"`
	Description       *string    `json:"description"`
	TechnicalSheet    *string    `json:"technical_sheet"`
	SystemID          *int64     `json:"system_id"`
	OsmType           *string    `json:"osm_type"`
	OsmID             *int64     `json:"osm_id"`
	Visibility        Visibility `json:"visibility"`
	// Grants is nil in a revision made before the grants existed, which a diff does not compare.
	Grants *[]Grant        `json:"grants"`
	Points []SnapshotPoint `json:"points"`
}

// Author is whoever made a revision, as it may be said: the name they are shown by and, for a person that a
// client vouches for (a member of the club, through the intranet), the client. Who sees the name and who
// only the client is for the page to decide: the history of a place is open to the registered, and the name
// of a member of the club is not for them.
type Author struct {
	AccountID int64
	Name      string
	// Issuer is the client that vouches for them and Origin its display name, both empty for somebody who
	// registered in the site itself.
	Issuer string
	Origin string
}

// Label is how the author is said to a viewer: by name, unless a client vouches for them, and then by that
// client to everybody but the moderators and the people of the same client (an organization knows its own).
func (a Author) Label(viewer access.Viewer, now time.Time) string {
	if a.Origin == "" || viewer.Moderator(now) || (viewer.Issuer == a.Issuer && viewer.KindAt(now) != access.KindAnonymous) {
		return a.Name
	}
	return a.Origin
}

// Revision is one change to a place.
type Revision struct {
	Number    int
	Author    Author
	CreatedAt time.Time
	// Kind is baseline (what the place was when it first had a history), create, edit or revert.
	Kind    string
	Summary string
	// Reverts is the number of the revision that a revert restored, 0 for any other.
	Reverts  int
	Snapshot Snapshot
}

// ----- the repository -----

const revisionColumns = `r.number, r.account_id, a.display_name,
	COALESCE((SELECT i.issuer FROM catalogue.account_identities i
		WHERE i.account_id = a.id AND i.issuer <> $2 ORDER BY i.issuer LIMIT 1), ''),
	COALESCE((SELECT sa.display_name FROM catalogue.account_identities i
		JOIN catalogue.issuers iss ON iss.issuer = i.issuer JOIN catalogue.accounts sa ON sa.id = iss.account_id
		WHERE i.account_id = a.id AND i.issuer <> $2 ORDER BY i.issuer LIMIT 1), ''),
	r.created_at, r.kind, COALESCE(r.summary, ''), COALESCE(r.reverts, 0), r.snapshot`

func scanRevision(row pgx.Row, rev *Revision) error {
	var raw []byte
	err := row.Scan(&rev.Number, &rev.Author.AccountID, &rev.Author.Name, &rev.Author.Issuer, &rev.Author.Origin, &rev.CreatedAt,
		&rev.Kind, &rev.Summary, &rev.Reverts, &raw)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, &rev.Snapshot)
}

// ListRevisions are the latest revisions of a place, the newest first.
func (r *Repository) ListRevisions(ctx context.Context, placeID int64, limit int) ([]Revision, error) {
	rows, err := r.pool.Query(ctx, `SELECT `+revisionColumns+` FROM catalogue.place_revisions r
		JOIN catalogue.accounts a ON a.id = r.account_id WHERE r.place_id = $1 ORDER BY r.number DESC LIMIT $3`,
		placeID, access.SiteIssuer, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Revision
	for rows.Next() {
		var rev Revision
		if err := scanRevision(rows, &rev); err != nil {
			return nil, err
		}
		list = append(list, rev)
	}
	return list, rows.Err()
}

// GetRevision is one revision of a place.
func (r *Repository) GetRevision(ctx context.Context, placeID int64, number int) (Revision, error) {
	var rev Revision
	err := scanRevision(r.pool.QueryRow(ctx, `SELECT `+revisionColumns+` FROM catalogue.place_revisions r
		JOIN catalogue.accounts a ON a.id = r.account_id WHERE r.place_id = $1 AND r.number = $3`,
		placeID, access.SiteIssuer, number), &rev)
	if errors.Is(err, pgx.ErrNoRows) {
		return Revision{}, ErrRevisionNotFound
	}
	return rev, err
}

// LatestRevision is the number of the last revision of a place, which a form carries so that the edit can tell
// whether somebody else changed the place meanwhile.
func (r *Repository) LatestRevision(ctx context.Context, placeID int64) (int, error) {
	var n int
	err := r.pool.QueryRow(ctx, `SELECT COALESCE(max(number), 0) FROM catalogue.place_revisions WHERE place_id = $1`, placeID).Scan(&n)
	return n, err
}

// RecentChanges counts what an account did lately: the revisions that it made since `since` (those of
// kind `kind`, or all but the baselines if it is empty), which is what the limits count.
func (r *Repository) RecentChanges(ctx context.Context, account int64, since time.Time, kind string) (int, error) {
	var n int
	err := r.pool.QueryRow(ctx, `SELECT count(*) FROM catalogue.place_revisions
		WHERE account_id = $1 AND created_at > $2 AND kind <> 'baseline' AND ($3 = '' OR kind = $3)`, account, since, kind).Scan(&n)
	return n, err
}

// ApplyEdit changes a place and its points in one transaction against the revision the person saw: if the
// place has changed since (its last revision is not `base`) nothing is written and the answer is
// ErrEditConflict, unless the edit is unconditional (the person did not say which revision they saw). The points are replaced only if they are not the same, and an edit that changes nothing
// is ErrNothingChanged. The revision that the database records takes the note, the kind and what it restored
// from settings of this transaction.
func (r *Repository) ApplyEdit(ctx context.Context, id int64, by int64, t Type, in Input, points []PointInput,
	base int, unconditional bool, kind, summary string, reverts int) (Place, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return Place{}, err
	}
	defer tx.Rollback(ctx)
	if err := lockPlace(ctx, tx, id); err != nil {
		return Place{}, err
	}
	var latest int
	if err := tx.QueryRow(ctx, `SELECT COALESCE(max(number), 0) FROM catalogue.place_revisions WHERE place_id = $1`, id).Scan(&latest); err != nil {
		return Place{}, err
	}
	if !unconditional && latest != base {
		return Place{}, ErrEditConflict
	}
	var before []byte
	if err := tx.QueryRow(ctx, `SELECT catalogue.place_snapshot($1)`, id).Scan(&before); err != nil {
		return Place{}, err
	}
	var was Snapshot
	if err := json.Unmarshal(before, &was); err != nil {
		return Place{}, err
	}
	if !samePoints(was.Points, points) {
		if _, err := tx.Exec(ctx, `DELETE FROM catalogue.place_points WHERE place_id = $1`, id); err != nil {
			return Place{}, err
		}
		for _, p := range points {
			if _, err := tx.Exec(ctx, `INSERT INTO catalogue.place_points (place_id, kind, name, lat, lon, altitude_m, note)
				VALUES ($1, $2, $3, $4, $5, $6, $7)`, id, p.Kind, p.Name, *p.Lat, *p.Lon, p.AltitudeM, p.Note); err != nil {
				return Place{}, err
			}
		}
	}
	for name, value := range map[string]string{
		"catalogue.revision_summary": summary, "catalogue.revision_kind": kind,
		"catalogue.revision_reverts": fmt.Sprint(reverts),
	} {
		if _, err := tx.Exec(ctx, `SELECT set_config($1, $2, true)`, name, value); err != nil {
			return Place{}, err
		}
	}
	if _, err := tx.Exec(ctx, `
		UPDATE catalogue.places SET type_id = $2, kind = $3, has_state = $4, name = $5, alt_names = $6,
			state = NULLIF($7, ''), subtype_id = $8, area_id = $9, lat = $10, lon = $11,
			altitude_m = $12, access = $13, description = $14, depth_m = $15, horizontal_length_m = $16,
			geology_id = $17, technical_sheet = $18, system_id = $20, updated_by = $19, updated_at = clock_timestamp()
		WHERE id = $1`, id, in.TypeID, t.Kind, t.HasState, in.Name, in.AltNames, in.State, in.SubtypeID,
		in.AreaID, *in.Lat, *in.Lon, in.AltitudeM, in.Access, in.Description, in.DepthM,
		in.HorizontalLengthM, in.GeologyID, in.TechnicalSheet, by, in.SystemID); err != nil {
		if isForeignKeyViolation(err) {
			return Place{}, ErrUnknownType
		}
		return Place{}, err
	}
	// The settings are of the transaction, which in a test is shared: leave them as they were found.
	for _, name := range []string{"catalogue.revision_summary", "catalogue.revision_kind", "catalogue.revision_reverts"} {
		if _, err := tx.Exec(ctx, `SELECT set_config($1, '', true)`, name); err != nil {
			return Place{}, err
		}
	}
	var after []byte
	if err := tx.QueryRow(ctx, `SELECT catalogue.place_snapshot($1)`, id).Scan(&after); err != nil {
		return Place{}, err
	}
	var now Snapshot
	if err := json.Unmarshal(after, &now); err != nil {
		return Place{}, err
	}
	if reflect.DeepEqual(was, now) {
		// Nothing changed (the update only touched the row): take back the revision that it made.
		return Place{}, ErrNothingChanged
	}
	if err := tx.Commit(ctx); err != nil {
		return Place{}, err
	}
	return r.GetPlace(ctx, id)
}

func samePoints(was []SnapshotPoint, points []PointInput) bool {
	if len(was) != len(points) {
		return false
	}
	for i, p := range points {
		w := was[i]
		if string(w.Kind) != p.Kind || w.Lat != *p.Lat || w.Lon != *p.Lon || !reflect.DeepEqual(w.Name, p.Name) ||
			!reflect.DeepEqual(w.AltitudeM, p.AltitudeM) || !reflect.DeepEqual(w.Note, p.Note) {
			return false
		}
	}
	return true
}

// InsertReport keeps a report of a place.
func (r *Repository) InsertReport(ctx context.Context, placeID, account int64, reason string) error {
	_, err := r.pool.Exec(ctx, `INSERT INTO catalogue.place_reports (place_id, account_id, reason) VALUES ($1, $2, $3)`, placeID, account, reason)
	return err
}

// RecentReports counts the reports an account has made since `since`.
func (r *Repository) RecentReports(ctx context.Context, account int64, since time.Time) (int, error) {
	var n int
	err := r.pool.QueryRow(ctx, `SELECT count(*) FROM catalogue.place_reports WHERE account_id = $1 AND created_at > $2`, account, since).Scan(&n)
	return n, err
}

// ----- the service -----

// Edit is what a person sends when they edit a place: the whole of what the form shows, which the service
// puts over the place as it is, but only for the parts of the place the person may change. Base is the number
// of the last revision they saw.
type Edit struct {
	Base    int
	Summary string
	Input   Input
	Points  []PointInput
	// Unconditional is an edit of somebody who did not say which revision they saw (a client of the API that
	// sends no base): it is made on the place as it is, and Base is not looked at.
	Unconditional bool
	// KeepPoints leaves the other points of the place as they are, whatever Points says: for an edit that
	// is not about them.
	KeepPoints bool
	// SetSystem takes the system from Input.SystemID, if the viewer may edit the place. The pages of the site
	// never change it: it is for the clients, whose places belong to systems.
	SetSystem bool
}

// editableParts are the parts of the place that the viewer may change.
func editableParts(p ListItem, viewer access.Viewer, now time.Time) map[access.Part]bool {
	parts := map[access.Part]bool{}
	for _, part := range access.Parts {
		parts[part] = p.CanEdit(viewer, now, part)
	}
	return parts
}

// restrictInput puts what was sent over what the place is, for the parts that the person may change: the rest
// stays as it is. The system and the OpenStreetMap element are never taken from what was sent.
func restrictInput(current, sent Input, parts map[access.Part]bool) Input {
	in := current
	if parts[access.PartPlace] {
		in.TypeID, in.Name, in.AltNames, in.State, in.SubtypeID, in.AreaID = sent.TypeID, sent.Name, sent.AltNames, sent.State, sent.SubtypeID, sent.AreaID
	}
	if parts[access.PartMeasures] {
		in.DepthM, in.HorizontalLengthM, in.GeologyID = sent.DepthM, sent.HorizontalLengthM, sent.GeologyID
	}
	if parts[access.PartCoordinates] {
		in.Lat, in.Lon, in.AltitudeM = sent.Lat, sent.Lon, sent.AltitudeM
	}
	if parts[access.PartAccess] {
		in.Access = sent.Access
	}
	if parts[access.PartSheet] {
		in.Description, in.TechnicalSheet = sent.Description, sent.TechnicalSheet
	}
	return in
}

// overlay is the input that results from putting what the person sent over the place as it is, for the parts
// they may change; the rest stays as it was, and so do the points when they may not change them. It leaves
// the OpenStreetMap element and the system alone: they are not edited here.
func overlay(current Place, sent Input, sentPoints []PointInput, parts map[access.Part]bool) (Input, []PointInput) {
	in := restrictInput(inputOf(current), sent, parts)
	points := make([]PointInput, len(current.Points))
	for i, p := range current.Points {
		lat, lon := p.Lat, p.Lon
		points[i] = PointInput{Kind: string(p.Kind), Name: p.Name, Lat: &lat, Lon: &lon, AltitudeM: p.AltitudeM, Note: p.Note}
	}
	if parts[access.PartPoints] {
		points = sentPoints
	}
	return in, points
}

func tooLong(s *string) bool { return s != nil && utf8.RuneCountInString(*s) > MaxTextLength }

// CheckSize says ErrTextTooLong or ErrTooManyPoints for a place, with its other points, that is bigger than a
// person who registered in the site may make it (the members of a club are not limited, and do not ask).
func CheckSize(in Input, points []PointInput) error {
	if utf8.RuneCountInString(strings.TrimSpace(in.Name)) > MaxNameLength || tooLong(in.Access) || tooLong(in.Description) || tooLong(in.TechnicalSheet) {
		return ErrTextTooLong
	}
	if len(points) > MaxPoints {
		return ErrTooManyPoints
	}
	for _, p := range points {
		if utf8.RuneCountInString(derefText(p.Note)) > MaxTextLength || utf8.RuneCountInString(derefText(p.Name)) > MaxNameLength {
			return ErrTextTooLong
		}
	}
	return nil
}

// Edit changes a place as a person sends it, if they may: what they may not change is left as it is. It
// answers ErrEditConflict if the place was changed since they opened it, and ErrNothingChanged if what they sent
// is what the place already says.
func (s *Service) Edit(ctx context.Context, id, by int64, viewer access.Viewer, e Edit) (Place, error) {
	return s.apply(ctx, id, by, viewer, e, "edit", 0)
}

func (s *Service) apply(ctx context.Context, id, by int64, viewer access.Viewer, e Edit, kind string, reverts int) (Place, error) {
	current, err := s.repo.GetPlace(ctx, id)
	if err != nil {
		return Place{}, err
	}
	now := time.Now()
	parts := editableParts(current.ListItem, viewer, now)
	if !parts[access.PartPlace] {
		return Place{}, ErrNotEditable
	}
	summary := strings.TrimSpace(e.Summary)
	if utf8.RuneCountInString(summary) > MaxSummaryLength {
		return Place{}, ErrTextTooLong
	}
	if e.KeepPoints {
		parts[access.PartPoints] = false
	}
	in, points := overlay(current, e.Input, e.Points, parts)
	if e.SetSystem {
		in.SystemID = e.Input.SystemID
	}
	// The size of a place is limited for the people who registered in the site, who may edit any place that is
	// open to them; the members of a club, who are vouched for by it, are not.
	limited := viewer.KindAt(now) == access.KindRegistered
	if limited && (utf8.RuneCountInString(strings.TrimSpace(in.Name)) > MaxNameLength || tooLong(in.Access) || tooLong(in.Description) || tooLong(in.TechnicalSheet)) {
		return Place{}, ErrTextTooLong
	}
	if limited && len(points) > MaxPoints {
		return Place{}, ErrTooManyPoints
	}
	if in, err = clean(in); err != nil {
		return Place{}, err
	}
	cleaned := make([]PointInput, len(points))
	for i, p := range points {
		if cleaned[i], err = cleanPoint(p); err != nil {
			return Place{}, err
		}
		if limited && (utf8.RuneCountInString(derefText(cleaned[i].Note)) > MaxTextLength || utf8.RuneCountInString(derefText(cleaned[i].Name)) > MaxNameLength) {
			return Place{}, ErrTextTooLong
		}
	}
	t, in, err := s.typeOf(ctx, in)
	if err != nil {
		return Place{}, err
	}
	return s.repo.ApplyEdit(ctx, id, by, t, in, cleaned, e.Base, e.Unconditional, kind, summary, reverts)
}

func derefText(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// Revert restores a revision of a place: what the person may change goes back to what it was then, as a new
// revision that says which it restored. The visibility, the OpenStreetMap element and the system are never
// restored.
func (s *Service) Revert(ctx context.Context, id, by int64, viewer access.Viewer, number int, base int, summary string) (Place, error) {
	rev, err := s.repo.GetRevision(ctx, id, number)
	if err != nil {
		return Place{}, err
	}
	snap := rev.Snapshot
	in := Input{
		TypeID: snap.TypeID, Name: snap.Name, AltNames: snap.AltNames, SubtypeID: snap.SubtypeID, AreaID: snap.AreaID,
		Lat: &snap.Lat, Lon: &snap.Lon, AltitudeM: snap.AltitudeM, DepthM: snap.DepthM,
		HorizontalLengthM: snap.HorizontalLengthM, GeologyID: snap.GeologyID, Access: snap.Access,
		Description: snap.Description, TechnicalSheet: snap.TechnicalSheet,
	}
	if snap.State != nil {
		in.State = *snap.State
	}
	points := make([]PointInput, len(snap.Points))
	for i, p := range snap.Points {
		lat, lon := p.Lat, p.Lon
		points[i] = PointInput{Kind: string(p.Kind), Name: p.Name, Lat: &lat, Lon: &lon, AltitudeM: p.AltitudeM, Note: p.Note}
	}
	return s.apply(ctx, id, by, viewer, Edit{Base: base, Summary: summary, Input: in, Points: points}, "revert", number)
}

// LatestRevision is the number of the last revision of a place.
func (s *Service) LatestRevision(ctx context.Context, id int64) (int, error) {
	return s.repo.LatestRevision(ctx, id)
}

// CheckEditRate says ErrTooManyEdits if the account has changed places too often lately, and, if creating, that
// it has made too many. The site applies it to the people who registered in it; the club's members, through
// the clients' API, are not limited.
func (s *Service) CheckEditRate(ctx context.Context, account int64, creating bool) error {
	now := time.Now()
	if n, err := s.repo.RecentChanges(ctx, account, now.Add(-time.Hour), ""); err != nil {
		return err
	} else if n >= MaxEditsPerHour {
		return ErrTooManyEdits
	}
	if creating {
		if n, err := s.repo.RecentChanges(ctx, account, now.Add(-24*time.Hour), "create"); err != nil {
			return err
		} else if n >= MaxCreationsPerDay {
			return ErrTooManyCreations
		}
	}
	return nil
}

// Report keeps a report that a person made of a place: something is wrong in it. The people who look after the
// catalogue are told by the caller.
func (s *Service) Report(ctx context.Context, placeID, account int64, reason string) error {
	reason = strings.TrimSpace(reason)
	if n := utf8.RuneCountInString(reason); n < 3 || n > MaxReportReasonLength {
		return ErrInvalidReport
	}
	if n, err := s.repo.RecentReports(ctx, account, time.Now().Add(-24*time.Hour)); err != nil {
		return err
	} else if n >= MaxReportsPerDay {
		return ErrTooManyReports
	}
	var exists bool
	if err := s.repo.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM catalogue.places WHERE id = $1)`, placeID).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return ErrNotFound
	}
	return s.repo.InsertReport(ctx, placeID, account, reason)
}
