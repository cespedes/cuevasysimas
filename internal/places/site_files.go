package places

import (
	"context"
	"errors"
	"os"
	"time"
)

// What the people of the site may attach to a place. The clients' API takes any file (a client answers for
// its people), but anybody who registers may use the site, so it takes only what a browser shows safely (a
// PDF or an image, recognised by its bytes) and not too many a day.

// MaxUploadsPerDay is how many files a person of the site may attach in a day.
const MaxUploadsPerDay = 20

var (
	// ErrFileTypeNotAllowed is a file that is neither an image nor a PDF.
	ErrFileTypeNotAllowed = errors.New("only images (JPEG, PNG, GIF, WebP) and PDFs can be attached")
	// ErrTooManyUploads says a person has attached too many files lately.
	ErrTooManyUploads = errors.New("too many files attached lately: try again later")
)

// PlaceFiles are the files of a place, oldest first.
func (s *Service) PlaceFiles(ctx context.Context, placeID int64) ([]File, error) {
	return s.ListFiles(ctx, placeOwner(placeID))
}

// AttachPlaceFile attaches a file to a place for a person of the site: an image or a PDF, at most
// MaxUploadsPerDay a day. The place must be there (ErrNotFound); who may attach is for the caller to decide.
func (s *Service) AttachPlaceFile(ctx context.Context, placeID, account int64, title *string, name string, content []byte) (File, error) {
	if len(content) == 0 {
		return File{}, ErrEmptyFile
	}
	if len(content) > MaxFileSize {
		return File{}, ErrFileTooLarge
	}
	if !Viewable(detectType(cleanName(name), content)) {
		return File{}, ErrFileTypeNotAllowed
	}
	if n, err := s.repo.RecentUploads(ctx, account, time.Now().Add(-24*time.Hour)); err != nil {
		return File{}, err
	} else if n >= MaxUploadsPerDay {
		return File{}, ErrTooManyUploads
	}
	return s.AddFile(ctx, placeOwner(placeID), account, title, name, content)
}

// DetachPlaceFile removes a file of a place: whoever attached it may, and so may whoever is privileged (who
// manages the place).
func (s *Service) DetachPlaceFile(ctx context.Context, placeID, fileID, account int64, privileged bool) (File, error) {
	return s.RemoveFile(ctx, placeOwner(placeID), fileID, account, privileged)
}

// OpenPlaceFile is a file of a place and its open bytes, which the caller closes.
func (s *Service) OpenPlaceFile(ctx context.Context, placeID, fileID int64) (File, *os.File, error) {
	return s.OpenFile(ctx, placeOwner(placeID), fileID)
}

// RecentUploads counts the files an account has attached since `since`, to places and systems.
func (r *Repository) RecentUploads(ctx context.Context, account int64, since time.Time) (int, error) {
	var n int
	err := r.pool.QueryRow(ctx, `SELECT count(*) FROM catalogue.place_files WHERE uploaded_by = $1 AND created_at > $2`, account, since).Scan(&n)
	return n, err
}

// uploadsSince are the files of places that an account attached since `since`, as (place, file) ids.
func (r *Repository) uploadsSince(ctx context.Context, account int64, since time.Time) ([][2]int64, error) {
	rows, err := r.pool.Query(ctx, `SELECT place_id, id FROM catalogue.place_files
		WHERE uploaded_by = $1 AND created_at >= $2 AND place_id IS NOT NULL ORDER BY id`, account, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out [][2]int64
	for rows.Next() {
		var ids [2]int64
		if err := rows.Scan(&ids[0], &ids[1]); err != nil {
			return nil, err
		}
		out = append(out, ids)
	}
	return out, rows.Err()
}
