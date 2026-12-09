package places

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/cespedes/cuevasysimas/internal/access"
)

// What the moderators do: read the reports, see what people have changed lately and undo what somebody did
// across many places. Nothing here is checked against a viewer except UndoChangesOf (which edits): whoever
// calls the rest has already decided that the person is a moderator.

var (
	// ErrReportNotFound is a report that does not exist or has been closed already.
	ErrReportNotFound = errors.New("report not found or already closed")
	// ErrInvalidResolution is a note that is too long.
	ErrInvalidResolution = errors.New("the note of a report has at most 500 characters")
)

// MaxResolutionLength is the longest note a moderator may leave when they close a report.
const MaxResolutionLength = 500

// Report is a report of a place, as the moderators read it.
type Report struct {
	ID        int64
	PlaceID   int64
	PlaceName string
	// ReporterID and Reporter are who sent it.
	ReporterID int64
	Reporter   string
	Reason     string
	CreatedAt  time.Time
	// Open says nobody has closed it. A closed one says when, by whom and the note.
	Open       bool
	ResolvedAt time.Time
	ResolvedBy string
	Resolution string
	// OtherOpen is how many more open reports the same place has.
	OtherOpen int
}

// ListReports are the open reports (the oldest first, which is the order to answer them in) or the closed ones
// (the latest first).
func (s *Service) ListReports(ctx context.Context, open bool, limit int) ([]Report, error) {
	order := "r.created_at, r.id"
	if !open {
		order = "r.resolved_at DESC, r.id DESC"
	}
	rows, err := s.repo.pool.Query(ctx, `
		SELECT r.id, r.place_id, p.name, r.account_id, ra.display_name, r.reason, r.created_at,
			r.resolved_at, COALESCE(ba.display_name, ''), COALESCE(r.resolution, ''),
			(SELECT count(*) FROM catalogue.place_reports o WHERE o.place_id = r.place_id AND o.resolved_at IS NULL AND o.id <> r.id)
		FROM catalogue.place_reports r
		JOIN catalogue.places p ON p.id = r.place_id
		JOIN catalogue.accounts ra ON ra.id = r.account_id
		LEFT JOIN catalogue.accounts ba ON ba.id = r.resolved_by
		WHERE (r.resolved_at IS NULL) = $1
		ORDER BY `+order+` LIMIT $2`, open, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Report
	for rows.Next() {
		var r Report
		var resolvedAt *time.Time
		if err := rows.Scan(&r.ID, &r.PlaceID, &r.PlaceName, &r.ReporterID, &r.Reporter, &r.Reason, &r.CreatedAt,
			&resolvedAt, &r.ResolvedBy, &r.Resolution, &r.OtherOpen); err != nil {
			return nil, err
		}
		if resolvedAt != nil {
			r.ResolvedAt = *resolvedAt
		} else {
			r.Open = true
		}
		list = append(list, r)
	}
	return list, rows.Err()
}

// CountOpenReports is how many reports wait for a moderator.
func (s *Service) CountOpenReports(ctx context.Context) (int, error) {
	var n int
	err := s.repo.pool.QueryRow(ctx, `SELECT count(*) FROM catalogue.place_reports WHERE resolved_at IS NULL`).Scan(&n)
	return n, err
}

// ResolveReport closes a report, with a note of what was done (it may be empty). ErrReportNotFound if it does
// not exist or somebody closed it first.
func (s *Service) ResolveReport(ctx context.Context, id, by int64, note string) error {
	note = strings.TrimSpace(note)
	if utf8.RuneCountInString(note) > MaxResolutionLength {
		return ErrInvalidResolution
	}
	var text *string
	if note != "" {
		text = &note
	}
	tag, err := s.repo.pool.Exec(ctx, `UPDATE catalogue.place_reports SET resolved_at = clock_timestamp(), resolved_by = $2, resolution = $3
		WHERE id = $1 AND resolved_at IS NULL`, id, by, text)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrReportNotFound
	}
	return nil
}

// RecentChange is a revision in the list of what people changed lately.
type RecentChange struct {
	PlaceID   int64
	PlaceName string
	Number    int
	AuthorID  int64
	Author    string
	CreatedAt time.Time
	// Kind is create, edit or revert; Summary is the note the author left.
	Kind    string
	Summary string
}

// RecentChanges are the latest changes to any place, the newest first, of one account if `account` is not 0.
// The baselines (the state a place had when it first had a history) are not changes.
func (s *Service) RecentChanges(ctx context.Context, account int64, limit int) ([]RecentChange, error) {
	rows, err := s.repo.pool.Query(ctx, `
		SELECT r.place_id, p.name, r.number, r.account_id, a.display_name, r.created_at, r.kind, COALESCE(r.summary, '')
		FROM catalogue.place_revisions r
		JOIN catalogue.places p ON p.id = r.place_id
		JOIN catalogue.accounts a ON a.id = r.account_id
		WHERE r.kind <> 'baseline' AND ($1 = 0 OR r.account_id = $1)
		ORDER BY r.created_at DESC, r.id DESC LIMIT $2`, account, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []RecentChange
	for rows.Next() {
		var c RecentChange
		if err := rows.Scan(&c.PlaceID, &c.PlaceName, &c.Number, &c.AuthorID, &c.Author, &c.CreatedAt, &c.Kind, &c.Summary); err != nil {
			return nil, err
		}
		list = append(list, c)
	}
	return list, rows.Err()
}

// Why a place was left as it was by UndoChangesOf.
const (
	// SkipChangedSince: somebody else changed the place after the person did, so going back would undo their
	// work too. A moderator looks at it by hand.
	SkipChangedSince = "changed_since"
	// SkipCreated: the person made the place, so there is nothing before them to go back to.
	SkipCreated = "created"
	// SkipFailed: the place could not be restored (it was deleted, or a limit was hit).
	SkipFailed = "failed"
)

// Skipped is a place that UndoChangesOf did not touch.
type Skipped struct {
	PlaceID   int64
	PlaceName string
	Reason    string
}

// Undone is what UndoChangesOf did.
type Undone struct {
	// Restored are the places that went back to how they were before the person.
	Restored []Skipped
	// Skipped are those that did not, and why.
	Skipped []Skipped
	// Unchanged counts the places that were already as they were before the person.
	Unchanged int
	// FilesRemoved counts the photos and documents of the person that were removed, in the same period.
	FilesRemoved int
}

// maxUndoPlaces is the most places one undo touches: a vandal that changed more is a case for a person to look at.
const maxUndoPlaces = 200

// UndoChangesOf also removes the files that the account attached in the period, which are theirs whatever
// happened to the text of the place.
//
// It puts back every place that the account changed since `since` to how it was before their
// changes, as one new revision each (a revert, so that nothing is lost and the history shows it), made by `by`
// with the note `summary`. It only goes back over a place when the account's changes are the latest ones in it:
// a place that somebody else has changed since is left alone and reported, and so is one that the account made.
func (s *Service) UndoChangesOf(ctx context.Context, account, by int64, viewer access.Viewer, since time.Time, summary string) (Undone, error) {
	rows, err := s.repo.pool.Query(ctx, `
		SELECT DISTINCT r.place_id FROM catalogue.place_revisions r WHERE r.account_id = $1 AND r.created_at >= $2 AND r.kind <> 'baseline'
		ORDER BY r.place_id LIMIT $3`, account, since, maxUndoPlaces)
	if err != nil {
		return Undone{}, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return Undone{}, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return Undone{}, err
	}
	var out Undone
	for _, id := range ids {
		item := Skipped{PlaceID: id}
		revs, err := s.repo.ListRevisions(ctx, id, 500)
		if err != nil {
			return out, err
		}
		place, err := s.repo.GetPlace(ctx, id)
		if errors.Is(err, ErrNotFound) {
			continue // Deleted since.
		}
		if err != nil {
			return out, err
		}
		item.PlaceName = place.Name
		if len(revs) == 0 {
			continue
		}
		latest := revs[0]
		if latest.Author.AccountID != account {
			item.Reason = SkipChangedSince
			out.Skipped = append(out.Skipped, item)
			continue
		}
		// Walk back over their latest changes, to the last one that is not theirs or that is older than `since`.
		var target *Revision
		for i := range revs {
			if revs[i].Author.AccountID != account || revs[i].CreatedAt.Before(since) {
				target = &revs[i]
				break
			}
		}
		if target == nil {
			item.Reason = SkipCreated
			out.Skipped = append(out.Skipped, item)
			continue
		}
		back, err := s.Revert(ctx, id, by, viewer, target.Number, latest.Number, summary)
		switch {
		case errors.Is(err, ErrNothingChanged):
			out.Unchanged++
		case errors.Is(err, ErrEditConflict), errors.Is(err, ErrNotEditable), errors.Is(err, ErrRevisionNotFound),
			errors.Is(err, ErrTextTooLong), errors.Is(err, ErrTooManyPoints):
			item.Reason = SkipFailed
			out.Skipped = append(out.Skipped, item)
		case err != nil:
			return out, err
		default:
			item.PlaceName = back.Name // The name it has now.
			out.Restored = append(out.Restored, item)
		}
	}
	// The files go last: removing one is a change of the place by the moderator, which would make the places
	// above look as if somebody else had changed them.
	uploads, err := s.repo.uploadsSince(ctx, account, since)
	if err != nil {
		return out, err
	}
	for _, u := range uploads {
		switch _, err := s.RemoveFile(ctx, placeOwner(u[0]), u[1], by, true); {
		case err == nil:
			out.FilesRemoved++
		case errors.Is(err, ErrFileNotFound):
		default:
			return out, err
		}
	}
	return out, nil
}
