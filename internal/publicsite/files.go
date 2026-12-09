package publicsite

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/cespedes/cuevasysimas/internal/access"
	"github.com/cespedes/cuevasysimas/internal/places"
)

// The photos and documents of a place. They are shown to the people who are signed in, and only those who may
// see the content of the place and also where it is: a photo says where a place is (the entrance, the view),
// and its metadata may say so exactly (the GPS of a phone), so it is not more open than the location. A person
// who may change the content may attach one (an image or a PDF, at most 10 MiB, 20 a day), and takes away what
// they attached; whoever manages the place takes away any.

type fileView struct {
	ID        int64
	URL       string
	Name      string
	Title     string
	Size      string
	Image     bool
	CanRemove bool
}

// mayUseFiles says whether the viewer may see the files of the place (and so attach and remove them).
func mayUseFiles(p places.Place, viewer access.Viewer, now func() time.Time) bool {
	return p.CanSee(viewer, now(), access.PartFiles) && p.CanSee(viewer, now(), access.PartCoordinates)
}

// fileViews are the files of a place as the person may use them, none if they may not see them.
func (h *Handler) fileViews(r *http.Request, full places.Place) (views []fileView, canAttach bool) {
	person, ok := personOf(r)
	if !ok || !mayUseFiles(full, person.Viewer(), h.now) {
		return nil, false
	}
	list, err := h.editor.PlaceFiles(r.Context(), full.ID)
	if err != nil {
		slog.Error("could not list the files of a place", "error", err)
		return nil, false
	}
	manages := full.CanManage(person.Viewer(), h.now())
	base := placePath(full.ID, full.Name) + "/ficheros/"
	for _, f := range list {
		v := fileView{
			ID: f.ID, URL: base + strconv.FormatInt(f.ID, 10), Name: f.FileName, Size: humanSize(f.FileSize),
			Image: strings.HasPrefix(f.ContentType, "image/"), CanRemove: manages || f.UploadedByID == person.AccountID,
		}
		if f.Title != nil {
			v.Title = *f.Title
		}
		views = append(views, v)
	}
	return views, full.CanEdit(person.Viewer(), h.now(), access.PartFiles)
}

func humanSize(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d kB", n>>10)
	}
	return fmt.Sprintf("%d B", n)
}

// fileOfPlace finds the place and the file of an address, for somebody who may use the files of the place.
func (h *Handler) fileOfPlace(w http.ResponseWriter, r *http.Request) (places.Place, bool) {
	person, ok := h.signedIn(w, r)
	if !ok {
		return places.Place{}, false
	}
	p, _, ok := h.placeOf(w, r)
	if !ok {
		return places.Place{}, false
	}
	if !mayUseFiles(p, person.Viewer(), h.now) {
		h.notFound(w, r)
		return places.Place{}, false
	}
	return p, true
}

func (h *Handler) fileServe(w http.ResponseWriter, r *http.Request) {
	p, ok := h.fileOfPlace(w, r)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		h.notFound(w, r)
		return
	}
	f, file, err := h.editor.OpenPlaceFile(r.Context(), p.ID, id)
	if err != nil {
		if errors.Is(err, places.ErrFileNotFound) || errors.Is(err, os.ErrNotExist) {
			h.notFound(w, r)
			return
		}
		slog.Error("could not open a file", "error", err)
		h.message(w, r, http.StatusInternalServerError, "Fichero", "Ha habido un problema. Inténtalo de nuevo en unos minutos.")
		return
	}
	defer file.Close()
	// An image or a PDF, recognised by its bytes, is shown by the browser; the CSP of the pages (nothing may
	// be loaded) would stop its PDF viewer, and no script can run from them. Anything else is a download.
	w.Header().Del("Content-Security-Policy")
	places.ServeFile(w, r, f, file)
}

func (h *Handler) fileUpload(w http.ResponseWriter, r *http.Request) {
	person, ok := personOf(r)
	if !ok {
		http.Redirect(w, r, "/entrar", http.StatusSeeOther)
		return
	}
	p, _, ok := h.placeOf(w, r)
	if !ok {
		return
	}
	viewer := person.Viewer()
	if !mayUseFiles(p, viewer, h.now) || !p.CanEdit(viewer, h.now(), access.PartFiles) {
		h.message(w, r, http.StatusForbidden, "Fichero", "No se pueden añadir ficheros a este lugar desde aquí.")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, places.MaxFileSize+1<<20)
	if err := r.ParseMultipartForm(4 << 20); err != nil {
		var big *http.MaxBytesError
		if errors.As(err, &big) {
			h.message(w, r, http.StatusRequestEntityTooLarge, "Fichero", "El fichero es demasiado grande: como mucho 10 MB.")
			return
		}
		h.message(w, r, http.StatusBadRequest, "Fichero", "No se ha entendido el formulario.")
		return
	}
	defer r.MultipartForm.RemoveAll()
	upload, header, err := r.FormFile("file")
	if err != nil {
		h.message(w, r, http.StatusUnprocessableEntity, "Fichero", "Elige un fichero.")
		return
	}
	defer upload.Close()
	if header.Size > places.MaxFileSize {
		h.message(w, r, http.StatusRequestEntityTooLarge, "Fichero", "El fichero es demasiado grande: como mucho 10 MB.")
		return
	}
	content, err := io.ReadAll(io.LimitReader(upload, places.MaxFileSize+1))
	if err != nil {
		h.message(w, r, http.StatusBadRequest, "Fichero", "No se ha podido leer el fichero.")
		return
	}
	var title *string
	if t := strings.TrimSpace(r.FormValue("title")); t != "" {
		title = &t
	}
	f, err := h.editor.AttachPlaceFile(r.Context(), p.ID, person.AccountID, title, header.Filename, content)
	switch {
	case errors.Is(err, places.ErrEmptyFile):
		h.message(w, r, http.StatusUnprocessableEntity, "Fichero", "El fichero está vacío.")
	case errors.Is(err, places.ErrFileTooLarge):
		h.message(w, r, http.StatusRequestEntityTooLarge, "Fichero", "El fichero es demasiado grande: como mucho 10 MB.")
	case errors.Is(err, places.ErrFileTypeNotAllowed):
		h.message(w, r, http.StatusUnsupportedMediaType, "Fichero", "Solo se pueden añadir imágenes (JPEG, PNG, GIF o WebP) y PDF.")
	case errors.Is(err, places.ErrTitleTooLong):
		h.message(w, r, http.StatusUnprocessableEntity, "Fichero", fmt.Sprintf("El pie es demasiado largo: como mucho %d caracteres.", places.MaxFileTitleLength))
	case errors.Is(err, places.ErrTooManyUploads):
		h.message(w, r, http.StatusTooManyRequests, "Fichero", "Has añadido muchos ficheros hoy. Espera un poco antes de añadir más.")
	case err != nil:
		slog.Error("could not attach a file", "error", err)
		h.message(w, r, http.StatusInternalServerError, "Fichero", "Ha habido un problema. Inténtalo de nuevo en unos minutos.")
	default:
		h.notify(fmt.Sprintf("📎 %s ha adjuntado «%s» al lugar «%s»: %s", person.DisplayName, f.FileName, p.Name, h.canonical(h.placeLink(p))))
		http.Redirect(w, r, h.placeLink(p)+"?aviso=fichero", http.StatusSeeOther)
	}
}

func (h *Handler) fileRemove(w http.ResponseWriter, r *http.Request) {
	p, ok := h.fileOfPlace(w, r)
	if !ok {
		return
	}
	person, _ := personOf(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		h.notFound(w, r)
		return
	}
	f, err := h.editor.DetachPlaceFile(r.Context(), p.ID, id, person.AccountID, p.CanManage(person.Viewer(), h.now()))
	switch {
	case errors.Is(err, places.ErrFileNotFound):
		h.notFound(w, r)
	case errors.Is(err, places.ErrNotYours):
		h.message(w, r, http.StatusForbidden, "Fichero", "Solo puede quitar un fichero quien lo añadió o quien administra el lugar.")
	case err != nil:
		slog.Error("could not remove a file", "error", err)
		h.message(w, r, http.StatusInternalServerError, "Fichero", "Ha habido un problema. Inténtalo de nuevo en unos minutos.")
	default:
		h.notify(fmt.Sprintf("🗑️ %s ha quitado «%s» del lugar «%s»: %s", person.DisplayName, f.FileName, p.Name, h.canonical(h.placeLink(p))))
		http.Redirect(w, r, h.placeLink(p)+"?aviso=quitado", http.StatusSeeOther)
	}
}
