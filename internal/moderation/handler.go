// Package moderation is the part of the API for the people who look after the catalogue: the reports that people
// send about a place, what people changed lately, and what to do with somebody who abuses the site (undo what they
// changed, suspend them). It is the same thing that the pages of the moderators of the site do, as routes, so that an
// application over the API can do it too (docs/integration.md).
package moderation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/cespedes/cuevasysimas/internal/access"
	"github.com/cespedes/cuevasysimas/internal/accounts"
	"github.com/cespedes/cuevasysimas/internal/auth"
	"github.com/cespedes/cuevasysimas/internal/httpapi"
	"github.com/cespedes/cuevasysimas/internal/people"
	"github.com/cespedes/cuevasysimas/internal/places"
)

// Places is what moderating asks of the catalogue: places.Service.
type Places interface {
	AccountOf(ctx context.Context, viewer access.Viewer) (accounts.Account, error)
	ListReports(ctx context.Context, open bool, limit int) ([]places.Report, error)
	ResolveReport(ctx context.Context, id, by int64, note string) error
	RecentChanges(ctx context.Context, account int64, limit int) ([]places.RecentChange, error)
	UndoChangesOf(ctx context.Context, account, by int64, viewer access.Viewer, since time.Time, summary string) (places.Undone, error)
}

// People is what it asks of the people of the site: people.Service.
type People interface {
	Profile(ctx context.Context, account int64) (people.Profile, error)
	Suspend(ctx context.Context, account, by int64, reason string) error
	Reinstate(ctx context.Context, account int64) error
}

// Handler serves /api/v1/moderation.
type Handler struct {
	places        Places
	people        People
	authenticator *auth.Authenticator
	notifier      httpapi.MutationNotifier
	now           func() time.Time
}

func NewHandler(p Places, pe People, authenticator *auth.Authenticator, notifier httpapi.MutationNotifier) *Handler {
	return &Handler{places: p, people: pe, authenticator: authenticator, notifier: notifier, now: time.Now}
}

const (
	// listLimit is the most that a list gives: the oldest reports first, the newest changes first.
	listLimit = 100
	// maxUndoHours is as far back as a moderator may undo what a person changed.
	maxUndoHours = 168
)

// undoWindows are the periods that may be undone, in hours.
var undoWindows = map[int]bool{1: true, 24: true, maxUndoHours: true}

// RegisterRoutes: only moderators (the people of a trusted issuer who hold its role of admin or board, `me.moderator`)
// use them. A person of the site and a member of a client alike, by their cookie or their assertion.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	a := h.authenticator
	route := func(pattern string, fn http.HandlerFunc) {
		mux.Handle(pattern, a.ProtectPeople(h.moderatorOnly(fn)))
	}
	route("GET /api/v1/moderation/reports", h.listReports)
	route("POST /api/v1/moderation/reports/{id}/close", h.closeReport)
	route("GET /api/v1/moderation/changes", h.listChanges)
	route("GET /api/v1/moderation/people/{id}", h.person)
	route("POST /api/v1/moderation/people/{id}/suspend", h.suspend)
	route("POST /api/v1/moderation/people/{id}/reinstate", h.reinstate)
	route("POST /api/v1/moderation/people/{id}/undo", h.undo)
}

type accountKey struct{}

// moderatorOnly lets a moderator through, with their account (made the first time they act) in the context.
func (h *Handler) moderatorOnly(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		viewer := auth.ViewerFromContext(r.Context())
		if !viewer.Moderator(h.now()) {
			httpapi.WriteError(w, http.StatusForbidden, "forbidden", "only moderators may do this")
			return
		}
		account, err := h.places.AccountOf(r.Context(), viewer)
		if err != nil {
			httpapi.WriteError(w, http.StatusForbidden, "forbidden", "this person cannot act on the catalogue")
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), accountKey{}, account.ID)))
	}
}

func actor(r *http.Request) int64 { id, _ := r.Context().Value(accountKey{}).(int64); return id }

func login(r *http.Request) string {
	if v := auth.ViewerFromContext(r.Context()); v.Name != "" {
		return v.Name
	}
	return auth.ViewerFromContext(r.Context()).Subject
}

func (h *Handler) notify(text string) { httpapi.NotifyAsync(h.notifier, text) }

func fail(w http.ResponseWriter, err error, fallback string) {
	for _, m := range []struct {
		err    error
		status int
		code   string
	}{
		{places.ErrReportNotFound, http.StatusNotFound, "not_found"},
		{people.ErrNotFound, http.StatusNotFound, "not_found"},
		{places.ErrInvalidResolution, http.StatusBadRequest, "invalid_resolution"},
		{people.ErrInvalidReason, http.StatusBadRequest, "invalid_reason"},
		{people.ErrIsModerator, http.StatusConflict, "is_moderator"},
	} {
		if errors.Is(err, m.err) {
			httpapi.WriteError(w, m.status, m.code, err.Error())
			return
		}
	}
	slog.Error(fallback, "error", err)
	httpapi.WriteError(w, http.StatusInternalServerError, "internal_error", fallback)
}

func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		httpapi.WriteError(w, http.StatusBadRequest, "invalid_id", "the id must be a positive number")
		return 0, false
	}
	return id, true
}

// ---- reports

type reportJSON struct {
	ID         int64      `json:"id"`
	PlaceID    int64      `json:"place_id"`
	PlaceName  string     `json:"place_name"`
	ReporterID int64      `json:"reporter_id"`
	Reporter   string     `json:"reporter"`
	Reason     string     `json:"reason"`
	CreatedAt  time.Time  `json:"created_at"`
	Open       bool       `json:"open"`
	OtherOpen  int        `json:"other_open"`
	ResolvedAt *time.Time `json:"resolved_at,omitempty"`
	ResolvedBy string     `json:"resolved_by,omitempty"`
	Resolution string     `json:"resolution,omitempty"`
}

func (h *Handler) listReports(w http.ResponseWriter, r *http.Request) {
	state := r.URL.Query().Get("state")
	if state != "" && state != "open" && state != "closed" {
		httpapi.WriteError(w, http.StatusBadRequest, "invalid_state", "state is open or closed")
		return
	}
	list, err := h.places.ListReports(r.Context(), state != "closed", listLimit)
	if err != nil {
		fail(w, err, "could not list the reports")
		return
	}
	out := make([]reportJSON, len(list))
	for i, rp := range list {
		out[i] = reportJSON{ID: rp.ID, PlaceID: rp.PlaceID, PlaceName: rp.PlaceName, ReporterID: rp.ReporterID, Reporter: rp.Reporter,
			Reason: rp.Reason, CreatedAt: rp.CreatedAt, Open: rp.Open, OtherOpen: rp.OtherOpen, ResolvedBy: rp.ResolvedBy, Resolution: rp.Resolution}
		if !rp.Open {
			at := rp.ResolvedAt
			out[i].ResolvedAt = &at
		}
	}
	httpapi.WriteJSON(w, http.StatusOK, out)
}

func (h *Handler) closeReport(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body struct {
		Note string `json:"note"`
	}
	if r.ContentLength != 0 {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			httpapi.WriteError(w, http.StatusBadRequest, "invalid_body", "malformed JSON body")
			return
		}
	}
	if err := h.places.ResolveReport(r.Context(), id, actor(r), body.Note); err != nil {
		fail(w, err, "could not close the report")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- changes

type changeJSON struct {
	PlaceID   int64     `json:"place_id"`
	PlaceName string    `json:"place_name"`
	Number    int       `json:"number"`
	AuthorID  int64     `json:"author_id"`
	Author    string    `json:"author"`
	CreatedAt time.Time `json:"created_at"`
	Kind      string    `json:"kind"`
	Summary   string    `json:"summary,omitempty"`
}

func changesJSON(list []places.RecentChange) []changeJSON {
	out := make([]changeJSON, len(list))
	for i, c := range list {
		out[i] = changeJSON{PlaceID: c.PlaceID, PlaceName: c.PlaceName, Number: c.Number, AuthorID: c.AuthorID, Author: c.Author,
			CreatedAt: c.CreatedAt, Kind: c.Kind, Summary: c.Summary}
	}
	return out
}

func (h *Handler) listChanges(w http.ResponseWriter, r *http.Request) {
	var account int64
	if v := r.URL.Query().Get("account"); v != "" {
		var err error
		if account, err = strconv.ParseInt(v, 10, 64); err != nil || account < 1 {
			httpapi.WriteError(w, http.StatusBadRequest, "invalid_id", "account must be a positive number")
			return
		}
	}
	list, err := h.places.RecentChanges(r.Context(), account, listLimit)
	if err != nil {
		fail(w, err, "could not list the changes")
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, changesJSON(list))
}

// ---- people

type profileJSON struct {
	ID          int64      `json:"id"`
	Name        string     `json:"name"`
	Site        bool       `json:"site"`
	Moderator   bool       `json:"moderator"`
	Suspended   bool       `json:"suspended"`
	SuspendedAt *time.Time `json:"suspended_at,omitempty"`
	SuspendedBy string     `json:"suspended_by,omitempty"`
	Reason      string     `json:"reason,omitempty"`
	CreatedAt   *time.Time `json:"created_at,omitempty"`
}

func profileOf(p people.Profile) profileJSON {
	out := profileJSON{ID: p.AccountID, Name: p.Name, Site: p.Site, Moderator: p.Moderator, Suspended: p.Suspended, SuspendedBy: p.SuspendedBy, Reason: p.Reason}
	if p.Suspended {
		at := p.SuspendedAt
		out.SuspendedAt = &at
	}
	if !p.CreatedAt.IsZero() {
		at := p.CreatedAt
		out.CreatedAt = &at
	}
	return out
}

func (h *Handler) person(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	p, err := h.people.Profile(r.Context(), id)
	if err != nil {
		fail(w, err, "could not read the person")
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, profileOf(p))
}

func (h *Handler) suspend(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body struct {
		Reason string `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "invalid_body", "malformed JSON body")
		return
	}
	p, err := h.people.Profile(r.Context(), id)
	if err != nil {
		fail(w, err, "could not read the person")
		return
	}
	if err := h.people.Suspend(r.Context(), id, actor(r), body.Reason); err != nil {
		if errors.Is(err, people.ErrNotFound) {
			// The account exists, but it is not of a person of the site: their organization is the one to decide.
			httpapi.WriteError(w, http.StatusConflict, "not_a_site_person", "this person did not register in the site")
			return
		}
		fail(w, err, "could not suspend the person")
		return
	}
	h.notify(fmt.Sprintf("⛔ %s ha suspendido a %s: %s", login(r), p.Name, strings.TrimSpace(body.Reason)))
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) reinstate(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	p, err := h.people.Profile(r.Context(), id)
	if err != nil {
		fail(w, err, "could not read the person")
		return
	}
	if err := h.people.Reinstate(r.Context(), id); err != nil {
		fail(w, err, "could not reinstate the person")
		return
	}
	h.notify(fmt.Sprintf("✅ %s ha reactivado a %s", login(r), p.Name))
	w.WriteHeader(http.StatusNoContent)
}

type skippedJSON struct {
	PlaceID   int64  `json:"place_id"`
	PlaceName string `json:"place_name"`
	Reason    string `json:"reason,omitempty"`
}

type undoneJSON struct {
	Restored     []skippedJSON `json:"restored"`
	Skipped      []skippedJSON `json:"skipped"`
	Unchanged    int           `json:"unchanged"`
	FilesRemoved int           `json:"files_removed"`
}

func (h *Handler) undo(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body struct {
		Hours int `json:"hours"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "invalid_body", "malformed JSON body")
		return
	}
	if !undoWindows[body.Hours] {
		httpapi.WriteError(w, http.StatusBadRequest, "invalid_hours", "hours is 1, 24 or 168")
		return
	}
	p, err := h.people.Profile(r.Context(), id)
	if err != nil {
		fail(w, err, "could not read the person")
		return
	}
	res, err := h.places.UndoChangesOf(r.Context(), id, actor(r), auth.ViewerFromContext(r.Context()),
		h.now().Add(-time.Duration(body.Hours)*time.Hour), "Cambios deshechos por moderación")
	if err != nil {
		fail(w, err, "could not undo the changes of the person")
		return
	}
	out := undoneJSON{Restored: []skippedJSON{}, Skipped: []skippedJSON{}, Unchanged: res.Unchanged, FilesRemoved: res.FilesRemoved}
	for _, s := range res.Restored {
		out.Restored = append(out.Restored, skippedJSON{PlaceID: s.PlaceID, PlaceName: s.PlaceName})
	}
	for _, s := range res.Skipped {
		out.Skipped = append(out.Skipped, skippedJSON{PlaceID: s.PlaceID, PlaceName: s.PlaceName, Reason: s.Reason})
	}
	h.notify(fmt.Sprintf("↩️ %s ha deshecho los cambios de %s de las últimas %d horas: %d lugares restaurados, %d sin tocar, %d ficheros quitados",
		login(r), p.Name, body.Hours, len(res.Restored), len(res.Skipped), res.FilesRemoved))
	httpapi.WriteJSON(w, http.StatusOK, out)
}
