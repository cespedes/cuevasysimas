package publicsite

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/cespedes/cuevasysimas/internal/access"
	"github.com/cespedes/cuevasysimas/internal/people"
	"github.com/cespedes/cuevasysimas/internal/places"
)

// Moderation is what the pages of the moderators ask of the catalogue: places.Service.
type Moderation interface {
	ListReports(ctx context.Context, open bool, limit int) ([]places.Report, error)
	CountOpenReports(ctx context.Context) (int, error)
	ResolveReport(ctx context.Context, id, by int64, note string) error
	RecentChanges(ctx context.Context, account int64, limit int) ([]places.RecentChange, error)
	UndoChangesOf(ctx context.Context, account, by int64, viewer access.Viewer, since time.Time, summary string) (places.Undone, error)
}

// Moderators is what they ask of the people: people.Service.
type Moderators interface {
	Profile(ctx context.Context, account int64) (people.Profile, error)
	Suspend(ctx context.Context, account, by int64, reason string) error
	Reinstate(ctx context.Context, account int64) error
}

// WithModeration gives the moderators of the site (the people who hold the role, see the command moderator) their
// pages: the reports to read and close, what people changed lately, and what to do with somebody who abuses
// the site: undo what they changed and suspend them. It needs the editing (WithEditing).
func (h *Handler) WithModeration(m Moderation, p Moderators) *Handler {
	h.moderation, h.moderators = m, p
	return h
}

const (
	reportsPerPage = 100
	changesPerPage = 100
)

func (h *Handler) registerModerationRoutes(mux *http.ServeMux, host string) {
	if h.people == nil || h.editor == nil || h.moderation == nil || h.moderators == nil {
		return
	}
	get := func(path string, fn http.HandlerFunc) {
		mux.Handle("GET "+host+path, h.route(h.moderatorOnly(fn), false))
	}
	post := func(path string, fn http.HandlerFunc) {
		mux.Handle("POST "+host+path, h.route(h.edits.Limit(h.sameOrigin(h.moderatorOnly(fn))).ServeHTTP, false))
	}
	get("/moderacion", h.moderationPage)
	mux.Handle("GET "+host+"/app/moderacion", h.routeWith(h.moderatorOnly(h.appModeration), appPolicy))
	post("/moderacion/avisos/{id}/cerrar", h.closeReport)
	get("/moderacion/personas/{id}", h.personPage)
	post("/moderacion/personas/{id}/suspender", h.suspendPerson)
	post("/moderacion/personas/{id}/reactivar", h.reinstatePerson)
	post("/moderacion/personas/{id}/deshacer", h.undoPerson)
}

// moderatorOnly lets a moderator through. Somebody who is not signed in is sent to sign in; somebody who is but
// is not a moderator gets the page that says nothing is there, so that these addresses are not a hint.
func (h *Handler) moderatorOnly(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, ok := personOf(r)
		if !ok {
			http.Redirect(w, r, "/entrar", http.StatusSeeOther)
			return
		}
		if !p.Moderator {
			h.notFound(w, r)
			return
		}
		next(w, r)
	}
}

// appModeration is the moderation page of the application: only the shell, whose script (static/js/app) does the rest
// through the API, which lets in only moderators, as this page does.
func (h *Handler) appModeration(w http.ResponseWriter, r *http.Request) {
	data := h.newPage(r, "Moderación", "", "")
	data.Canonical, data.NoIndex, data.Script = "", true, "/static/js/app/moderation-page.js"
	data.PlaceURL, data.PlainURL = "/", "/moderacion"
	h.render(w, http.StatusOK, "app_place", data)
}

// ---- views

type reportView struct {
	ID         int64
	PlaceName  string
	PlaceLink  string
	ReporterID int64
	Reporter   string
	Reason     string
	When       string
	Open       bool
	OtherOpen  int
	ResolvedBy string
	ResolvedAt string
	Resolution string
}

type changeRow struct {
	PlaceName string
	PlaceLink string
	Number    int
	AuthorID  int64
	Author    string
	When      string
	Kind      string
	Summary   string
}

type skippedView struct {
	PlaceName string
	PlaceLink string
	Why       string
}

type undoneView struct {
	Restored     []skippedView
	Skipped      []skippedView
	Unchanged    int
	FilesRemoved int
	Hours        int
}

type profileView struct {
	ID          int64
	Name        string
	Site        bool
	Moderator   bool
	Suspended   bool
	Since       string
	SuspendedBy string
	Reason      string
	Registered  string
}

// moderationView is what the pages of the moderators show.
type moderationView struct {
	// Tab is reports, closed or changes.
	Tab     string
	Reports []reportView
	Changes []changeRow
	// Open is how many reports wait, whatever the tab.
	Open    int
	Profile *profileView
	Undone  *undoneView
	// Author is the account the changes are of, if the list is of one.
	Author string
}

func (h *Handler) reportViews(list []places.Report) []reportView {
	out := make([]reportView, len(list))
	for i, rp := range list {
		v := reportView{
			ID: rp.ID, PlaceName: rp.PlaceName, PlaceLink: placePath(rp.PlaceID, rp.PlaceName), ReporterID: rp.ReporterID,
			Reporter: rp.Reporter, Reason: rp.Reason, When: rp.CreatedAt.Local().Format("02/01/2006 15:04"), Open: rp.Open,
			OtherOpen: rp.OtherOpen, ResolvedBy: rp.ResolvedBy, Resolution: rp.Resolution,
		}
		if !rp.Open {
			v.ResolvedAt = rp.ResolvedAt.Local().Format("02/01/2006 15:04")
		}
		out[i] = v
	}
	return out
}

func changeRows(list []places.RecentChange) []changeRow {
	out := make([]changeRow, len(list))
	for i, c := range list {
		out[i] = changeRow{
			PlaceName: c.PlaceName, PlaceLink: placePath(c.PlaceID, c.PlaceName), Number: c.Number, AuthorID: c.AuthorID, Author: c.Author,
			When: c.CreatedAt.Local().Format("02/01/2006 15:04"), Kind: c.Kind, Summary: c.Summary,
		}
	}
	return out
}

func (h *Handler) profileView(p people.Profile) *profileView {
	v := &profileView{ID: p.AccountID, Name: p.Name, Site: p.Site, Moderator: p.Moderator, Suspended: p.Suspended, Reason: p.Reason, SuspendedBy: p.SuspendedBy}
	if p.Suspended {
		v.Since = p.SuspendedAt.Local().Format("02/01/2006 15:04")
	}
	if !p.CreatedAt.IsZero() {
		v.Registered = p.CreatedAt.Local().Format("02/01/2006")
	}
	return v
}

func (h *Handler) moderationData(r *http.Request, title string, v *moderationView) page {
	data := h.accountPageData(r, title)
	v.Open = data.OpenReports
	data.Mod = v
	return data
}

func (h *Handler) failed(w http.ResponseWriter, r *http.Request, title, what string, err error) {
	slog.Error(what, "error", err)
	h.message(w, r, http.StatusInternalServerError, title, "Ha habido un problema. Inténtalo de nuevo en unos minutos.")
}

// ---- the lists

func (h *Handler) moderationPage(w http.ResponseWriter, r *http.Request) {
	tab := r.URL.Query().Get("ver")
	if tab != "cerrados" && tab != "cambios" {
		tab = "avisos"
	}
	v := &moderationView{Tab: tab}
	switch tab {
	case "avisos", "cerrados":
		list, err := h.moderation.ListReports(r.Context(), tab == "avisos", reportsPerPage)
		if err != nil {
			h.failed(w, r, "Moderación", "could not list the reports", err)
			return
		}
		v.Reports = h.reportViews(list)
	case "cambios":
		list, err := h.moderation.RecentChanges(r.Context(), 0, changesPerPage)
		if err != nil {
			h.failed(w, r, "Moderación", "could not list the changes", err)
			return
		}
		v.Changes = changeRows(list)
	}
	h.render(w, http.StatusOK, "moderation", h.moderationData(r, "Moderación", v))
}

func (h *Handler) closeReport(w http.ResponseWriter, r *http.Request) {
	person, _ := personOf(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || r.ParseForm() != nil {
		h.message(w, r, http.StatusBadRequest, "Moderación", "No se ha entendido el formulario.")
		return
	}
	err = h.moderation.ResolveReport(r.Context(), id, person.AccountID, r.PostForm.Get("note"))
	switch {
	case errors.Is(err, places.ErrReportNotFound):
		h.message(w, r, http.StatusNotFound, "Moderación", "Ese aviso ya estaba cerrado o no existe.", "Vuelve a la lista de avisos.")
	case errors.Is(err, places.ErrInvalidResolution):
		h.message(w, r, http.StatusUnprocessableEntity, "Moderación", "La nota es demasiado larga: como mucho 500 caracteres.")
	case err != nil:
		h.failed(w, r, "Moderación", "could not close a report", err)
	default:
		http.Redirect(w, r, "/moderacion", http.StatusSeeOther)
	}
}

// ---- a person

func (h *Handler) accountOf(w http.ResponseWriter, r *http.Request) (people.Profile, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		h.notFound(w, r)
		return people.Profile{}, false
	}
	p, err := h.moderators.Profile(r.Context(), id)
	if errors.Is(err, people.ErrNotFound) {
		h.notFound(w, r)
		return people.Profile{}, false
	}
	if err != nil {
		h.failed(w, r, "Persona", "could not read a profile", err)
		return people.Profile{}, false
	}
	return p, true
}

func (h *Handler) renderPerson(w http.ResponseWriter, r *http.Request, status int, p people.Profile, undone *undoneView, problem string) {
	list, err := h.moderation.RecentChanges(r.Context(), p.AccountID, changesPerPage)
	if err != nil {
		h.failed(w, r, "Persona", "could not list the changes of a person", err)
		return
	}
	v := &moderationView{Tab: "persona", Changes: changeRows(list), Profile: h.profileView(p), Undone: undone, Author: p.Name}
	data := h.moderationData(r, p.Name, v)
	data.Error = problem
	h.render(w, status, "moderation_person", data)
}

func (h *Handler) personPage(w http.ResponseWriter, r *http.Request) {
	p, ok := h.accountOf(w, r)
	if !ok {
		return
	}
	h.renderPerson(w, r, http.StatusOK, p, nil, "")
}

func (h *Handler) suspendPerson(w http.ResponseWriter, r *http.Request) {
	me, _ := personOf(r)
	p, ok := h.accountOf(w, r)
	if !ok {
		return
	}
	if r.ParseForm() != nil {
		h.message(w, r, http.StatusBadRequest, "Persona", "No se ha entendido el formulario.")
		return
	}
	err := h.moderators.Suspend(r.Context(), p.AccountID, me.AccountID, r.PostForm.Get("reason"))
	switch {
	case errors.Is(err, people.ErrInvalidReason):
		h.renderPerson(w, r, http.StatusUnprocessableEntity, p, nil, "Cuenta el motivo en unas pocas frases (entre 3 y 500 caracteres).")
	case errors.Is(err, people.ErrIsModerator):
		h.renderPerson(w, r, http.StatusConflict, p, nil, "Un moderador no se puede suspender.")
	case errors.Is(err, people.ErrNotFound):
		h.renderPerson(w, r, http.StatusConflict, p, nil, "Esta persona no se registró en el sitio: si pertenece a otra organización, es esa organización quien decide.")
	case err != nil:
		h.failed(w, r, "Persona", "could not suspend a person", err)
	default:
		h.notify(fmt.Sprintf("⛔ %s ha suspendido a %s: %s", me.DisplayName, p.Name, strings.TrimSpace(r.PostForm.Get("reason"))))
		http.Redirect(w, r, fmt.Sprintf("/moderacion/personas/%d", p.AccountID), http.StatusSeeOther)
	}
}

func (h *Handler) reinstatePerson(w http.ResponseWriter, r *http.Request) {
	me, _ := personOf(r)
	p, ok := h.accountOf(w, r)
	if !ok {
		return
	}
	err := h.moderators.Reinstate(r.Context(), p.AccountID)
	switch {
	case errors.Is(err, people.ErrNotFound):
		h.notFound(w, r)
	case err != nil:
		h.failed(w, r, "Persona", "could not reinstate a person", err)
	default:
		h.notify(fmt.Sprintf("✅ %s ha reactivado a %s", me.DisplayName, p.Name))
		http.Redirect(w, r, fmt.Sprintf("/moderacion/personas/%d", p.AccountID), http.StatusSeeOther)
	}
}

// undoWindows are the periods a moderator may undo, in hours.
var undoWindows = map[int]bool{1: true, 24: true, 168: true}

func (h *Handler) undoPerson(w http.ResponseWriter, r *http.Request) {
	me, _ := personOf(r)
	p, ok := h.accountOf(w, r)
	if !ok {
		return
	}
	if r.ParseForm() != nil {
		h.message(w, r, http.StatusBadRequest, "Persona", "No se ha entendido el formulario.")
		return
	}
	hours, err := strconv.Atoi(r.PostForm.Get("hours"))
	if err != nil || !undoWindows[hours] {
		h.message(w, r, http.StatusBadRequest, "Persona", "Elige hasta cuándo deshacer los cambios.")
		return
	}
	res, err := h.moderation.UndoChangesOf(r.Context(), p.AccountID, me.AccountID, me.Viewer(), h.now().Add(-time.Duration(hours)*time.Hour),
		"Cambios deshechos por moderación")
	if err != nil {
		h.failed(w, r, "Persona", "could not undo the changes of a person", err)
		return
	}
	view := &undoneView{Unchanged: res.Unchanged, FilesRemoved: res.FilesRemoved, Hours: hours}
	for _, s := range res.Restored {
		view.Restored = append(view.Restored, skippedView{PlaceName: s.PlaceName, PlaceLink: placePath(s.PlaceID, s.PlaceName)})
	}
	for _, s := range res.Skipped {
		view.Skipped = append(view.Skipped, skippedView{PlaceName: s.PlaceName, PlaceLink: placePath(s.PlaceID, s.PlaceName), Why: skipText[s.Reason]})
	}
	h.notify(fmt.Sprintf("↩️ %s ha deshecho los cambios de %s de las últimas %d horas: %d lugares restaurados, %d sin tocar, %d ficheros quitados",
		me.DisplayName, p.Name, hours, len(res.Restored), len(res.Skipped), res.FilesRemoved))
	h.renderPerson(w, r, http.StatusOK, p, view, "")
}

var skipText = map[string]string{
	places.SkipChangedSince: "otra persona lo ha cambiado después",
	places.SkipCreated:      "lo creó esta persona: no hay nada anterior a lo que volver",
	places.SkipFailed:       "no se ha podido restaurar",
}
