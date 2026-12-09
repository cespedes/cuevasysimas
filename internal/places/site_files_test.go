package places_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/cespedes/cuevasysimas/internal/access"
	"github.com/cespedes/cuevasysimas/internal/places"
)

var (
	pngBytes = append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{0}, 64)...)
	pdfBytes = append([]byte("%PDF-1.4\n"), bytes.Repeat([]byte("x"), 64)...)
)

// The people of the site attach images and PDFs only, a few a day; the history says what was done to the files.
func TestAttachingAFileFromTheSite(t *testing.T) {
	r := newRevEnv(t)
	ctx := context.Background()
	caption := "La boca, vista desde el camino"

	f, err := r.service.AttachPlaceFile(ctx, r.place.ID, r.ana, &caption, `C:\fotos\boca.png`, pngBytes)
	if err != nil || f.FileName != "boca.png" || f.ContentType != "image/png" || *f.Title != caption || f.UploadedByID != r.ana {
		t.Fatalf("an image: %+v %v", f, err)
	}
	if _, err := r.service.AttachPlaceFile(ctx, r.place.ID, r.ana, nil, "topo.pdf", pdfBytes); err != nil {
		t.Errorf("a PDF: %v", err)
	}
	// The type is what the bytes are, not what the name says.
	for name, content := range map[string][]byte{
		"script.png": []byte("<script>alert(1)</script>"), "datos.csv": []byte("a,b\n1,2\n"), "libro.zip": []byte("PK\x03\x04rest"), "page.html": []byte("<html></html>"),
	} {
		if _, err := r.service.AttachPlaceFile(ctx, r.place.ID, r.ana, nil, name, content); !errors.Is(err, places.ErrFileTypeNotAllowed) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := r.service.AttachPlaceFile(ctx, r.place.ID, r.ana, nil, "vacio.png", nil); !errors.Is(err, places.ErrEmptyFile) {
		t.Errorf("empty: %v", err)
	}
	if _, err := r.service.AttachPlaceFile(ctx, r.place.ID, r.ana, nil, "grande.png", append(pngBytes, make([]byte, places.MaxFileSize)...)); !errors.Is(err, places.ErrFileTooLarge) {
		t.Errorf("large: %v", err)
	}
	long := strings.Repeat("x", places.MaxFileTitleLength+1)
	if _, err := r.service.AttachPlaceFile(ctx, r.place.ID, r.ana, &long, "boca.png", pngBytes); !errors.Is(err, places.ErrTitleTooLong) {
		t.Errorf("a long caption: %v", err)
	}
	if _, err := r.service.AttachPlaceFile(ctx, 987654, r.ana, nil, "boca.png", pngBytes); !errors.Is(err, places.ErrNotFound) {
		t.Errorf("a place that is not there: %v", err)
	}

	// Each addition is a revision with a note and no change of state, by whoever attached.
	h := r.history(10)
	if len(h) != 3 || h[0].Summary != "Fichero añadido: topo.pdf" || h[1].Summary != "Fichero añadido: boca.png" || h[0].Kind != "edit" ||
		h[0].Author.AccountID != r.ana || len(h[0].Changes) != 0 {
		t.Fatalf("history: %+v", h)
	}

	list, err := r.service.PlaceFiles(ctx, r.place.ID)
	if err != nil || len(list) != 2 {
		t.Fatalf("files: %+v %v", list, err)
	}
	if got, file, err := r.service.OpenPlaceFile(ctx, r.place.ID, list[0].ID); err != nil || got.ID != list[0].ID {
		t.Fatalf("open: %v", err)
	} else {
		file.Close()
	}

	// Taking one away: who attached it, or whoever is privileged.
	if _, err := r.service.DetachPlaceFile(ctx, r.place.ID, list[0].ID, r.club, false); !errors.Is(err, places.ErrNotYours) {
		t.Errorf("somebody else: %v", err)
	}
	if _, err := r.service.DetachPlaceFile(ctx, r.place.ID, list[0].ID, r.club, true); err != nil {
		t.Errorf("a manager: %v", err)
	}
	if _, err := r.service.DetachPlaceFile(ctx, r.place.ID, list[1].ID, r.ana, false); err != nil {
		t.Errorf("who attached it: %v", err)
	}
	if _, err := r.service.DetachPlaceFile(ctx, r.place.ID, list[1].ID, r.ana, false); !errors.Is(err, places.ErrFileNotFound) {
		t.Errorf("twice: %v", err)
	}
	if h := r.history(10); h[0].Summary != "Fichero quitado: topo.pdf" || h[1].Summary != "Fichero quitado: boca.png" {
		t.Errorf("history after removing: %+v", h[:2])
	}
}

func TestTheUploadsOfADayAreLimited(t *testing.T) {
	r := newRevEnv(t)
	ctx := context.Background()
	for i := range places.MaxUploadsPerDay {
		if _, err := r.service.AttachPlaceFile(ctx, r.place.ID, r.ana, nil, "foto.png", pngBytes); err != nil {
			t.Fatalf("upload %d: %v", i, err)
		}
	}
	if _, err := r.service.AttachPlaceFile(ctx, r.place.ID, r.ana, nil, "foto.png", pngBytes); !errors.Is(err, places.ErrTooManyUploads) {
		t.Errorf("one more: %v", err)
	}
	if _, err := r.service.AttachPlaceFile(ctx, r.place.ID, r.club, nil, "foto.png", pngBytes); err != nil {
		t.Errorf("somebody else is not limited by her: %v", err)
	}
	// A day later she can again.
	if _, err := r.tx.Exec(ctx, `UPDATE catalogue.place_files SET created_at = $2 WHERE uploaded_by = $1`, r.ana, time.Now().Add(-25*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := r.service.AttachPlaceFile(ctx, r.place.ID, r.ana, nil, "foto.png", pngBytes); err != nil {
		t.Errorf("a day later: %v", err)
	}
}

// Undoing what a person did also removes the files they attached in that period, whatever happened to the text.
func TestUndoingRemovesTheirFiles(t *testing.T) {
	r := newRevEnv(t)
	ctx := context.Background()
	bea := siteAccount(t, r.tx, "Bea")
	mod := siteAccount(t, r.tx, "Mod")
	since := time.Now().Add(-time.Hour)

	old, err := r.service.AttachPlaceFile(ctx, r.place.ID, r.ana, nil, "vieja.png", pngBytes)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.tx.Exec(ctx, `UPDATE catalogue.place_files SET created_at = now() - interval '3 days' WHERE id = $1`, old.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := r.service.AttachPlaceFile(ctx, r.place.ID, r.ana, nil, "spam1.png", pngBytes); err != nil {
		t.Fatal(err)
	}
	other := r.makePlace("Sima del Pino", r.club)
	if _, err := r.service.AttachPlaceFile(ctx, other.ID, r.ana, nil, "spam2.png", pngBytes); err != nil {
		t.Fatal(err)
	}
	// Bea changed the first place after her: the text is left alone, the files of Ana still go.
	r.rename(r.place, bea, access.Viewer{Issuer: access.SiteIssuer, Subject: "bea"}, "Cueva de Bea")
	if _, err := r.service.AttachPlaceFile(ctx, r.place.ID, bea, nil, "buena.png", pngBytes); err != nil {
		t.Fatal(err)
	}

	res, err := r.service.UndoChangesOf(ctx, r.ana, mod, moderatorViewer, since, "Cambios deshechos por moderación")
	if err != nil {
		t.Fatal(err)
	}
	if res.FilesRemoved != 2 {
		t.Errorf("two files of the period: %+v", res)
	}
	left, _ := r.service.PlaceFiles(ctx, r.place.ID)
	names := []string{}
	for _, f := range left {
		names = append(names, f.FileName)
	}
	if strings.Join(names, ",") != "vieja.png,buena.png" {
		t.Errorf("an old file of hers and Bea's stay: %v", names)
	}
	if gone, _ := r.service.PlaceFiles(ctx, other.ID); len(gone) != 0 {
		t.Errorf("the other place: %+v", gone)
	}
}
