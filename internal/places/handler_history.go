package places

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/cespedes/cuevasysimas/internal/access"
	"github.com/cespedes/cuevasysimas/internal/auth"
	"github.com/cespedes/cuevasysimas/internal/httpapi"
)

// limited is a route that changes a place for those whom the number of changes is limited: whoever registered in
// the site (the members of a club, who are vouched for by it, are not limited). Making a place counts as one
// too, and has its own limit. It runs inside the gate, which has made the account.
func (h *Handler) limited(creating bool, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if isRegistered(r.Context()) {
			if err := h.service.CheckEditRate(r.Context(), actorAccount(r.Context()), creating); err != nil {
				writeError(w, err, "could not check the number of changes")
				return
			}
		}
		next(w, r)
	}
}

// isRegistered says whether whoever asks registered in the site (they are in no group), who are limited in what
// they may do and take what a place offers to the registered.
func isRegistered(ctx context.Context) bool {
	return auth.ViewerFromContext(ctx).KindAt(time.Now()) == access.KindRegistered
}

// defaultHistory is how many revisions the history of a place gives, and maxHistory the most that it may be
// asked for.
const (
	defaultHistory = 50
	maxHistory     = 200
)

// history (GET /places/{id}/history) is the latest revisions of a place, the newest first, each with what it
// changed in the parts of the place that the viewer may see, and the number of the latest one, which is what an
// edit says it was made on. `limit` says how many (at most 200).
func (h *Handler) history(w http.ResponseWriter, r *http.Request) {
	p, ok := guardedPlace(r.Context())
	if !ok {
		httpapi.WriteError(w, http.StatusInternalServerError, "internal_error", "could not read the place")
		return
	}
	limit := defaultHistory
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > maxHistory {
			httpapi.WriteError(w, http.StatusBadRequest, "invalid_limit", fmt.Sprintf("limit must be a number from 1 to %d", maxHistory))
			return
		}
		limit = n
	}
	entries, err := h.service.History(r.Context(), p.ID, limit)
	if err != nil {
		writeError(w, err, "could not read the history of the place")
		return
	}
	latest := 0
	if len(entries) > 0 {
		latest = entries[0].Number
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{
		"latest":    latest,
		"revisions": p.ListItem.HistoryFor(entries, auth.ViewerFromContext(r.Context()), time.Now()),
	})
}

// revertBody is what restoring an earlier revision takes.
type revertBody struct {
	// Revision is the number of the revision to restore.
	Revision int `json:"revision"`
	// BaseRevision is the revision that the person saw last (Place.Revision): restoring is an edit, and a
	// place that changed since is not overwritten.
	BaseRevision *int   `json:"base_revision"`
	Summary      string `json:"summary"`
}

// revert (POST /places/{id}/revert) restores what the place said in an earlier revision, as a new revision that
// says which it restored: what the viewer may change goes back to what it was, and the rest is left as it is.
func (h *Handler) revert(w http.ResponseWriter, r *http.Request) {
	p, ok := guardedPlace(r.Context())
	if !ok {
		httpapi.WriteError(w, http.StatusInternalServerError, "internal_error", "could not read the place")
		return
	}
	var body revertBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Revision < 1 || body.BaseRevision == nil {
		httpapi.WriteError(w, http.StatusBadRequest, "invalid_body", "revision and base_revision are needed")
		return
	}
	restored, err := h.service.Revert(r.Context(), p.ID, actorAccount(r.Context()), auth.ViewerFromContext(r.Context()),
		body.Revision, *body.BaseRevision, body.Summary)
	if err == ErrNothingChanged {
		// The place already says what that revision said: it is as it was asked to be.
		restored, err = h.service.GetPlace(r.Context(), p.ID)
	} else if err == nil {
		httpapi.NotifyAsync(h.notifier, fmt.Sprintf("↩️ %s ha restaurado la versión %d del lugar «%s»%s.",
			h.actorLogin(r.Context()), body.Revision, p.Name, inWhere(p.Where)))
	}
	if err != nil {
		writeError(w, err, "could not restore the revision")
		return
	}
	h.writePlace(w, r, http.StatusOK, restored)
}

// reportBody is what saying that a place has a problem takes.
type reportBody struct {
	Reason string `json:"reason"`
}

// report (POST /places/{id}/reports) says that something is wrong in a place (a vandalised text, a wrong
// location…): the people who look after the catalogue are told. A person may report a limited number of places
// a day.
func (h *Handler) report(w http.ResponseWriter, r *http.Request) {
	p, ok := guardedPlace(r.Context())
	if !ok {
		httpapi.WriteError(w, http.StatusInternalServerError, "internal_error", "could not read the place")
		return
	}
	var body reportBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "invalid_body", "malformed JSON body")
		return
	}
	if err := h.service.Report(r.Context(), p.ID, actorAccount(r.Context()), body.Reason); err != nil {
		writeError(w, err, "could not keep the report")
		return
	}
	httpapi.NotifyAsync(h.notifier, fmt.Sprintf("🚩 %s avisa de un problema en el lugar «%s»%s: %s",
		h.actorLogin(r.Context()), p.Name, inWhere(p.Where), strings.TrimSpace(body.Reason)))
	w.WriteHeader(http.StatusNoContent)
}
