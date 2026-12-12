package places

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/cespedes/cuevasysimas/internal/access"
	"github.com/cespedes/cuevasysimas/internal/auth"
	"github.com/cespedes/cuevasysimas/internal/httpapi"
)

// systemBody is what creating or editing a system takes.
type systemBody struct {
	Name        string  `json:"name"`
	Description *string `json:"description"`
}

// systemNeed is what a route of one system asks of the viewer about it.
type systemNeed int

const (
	// systemContent: they see the content of the system itself (its description and files).
	systemContent systemNeed = iota
	// systemEdit: they may change it, which is to edit every one of its cavities.
	systemEdit
)

// guardSystem is the question of a route about one system: is it there for this viewer (404 if none of its
// cavities is), and do they have what the route needs (403 `forbidden`)? The systems have no rules of their
// own: they follow those of their cavities.
func (h *Handler) guardSystem(need systemNeed, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r, "id")
		if !ok {
			return
		}
		s, err := h.service.GetSystem(r.Context(), id)
		if err != nil {
			writeError(w, err, "could not read the system")
			return
		}
		viewer, now := auth.ViewerFromContext(r.Context()), time.Now()
		if _, ok := s.ViewedBy(viewer, now); !ok {
			writeError(w, ErrSystemNotFound, "could not read the system")
			return
		}
		allowed := s.ContentOpenTo(viewer, now)
		if need == systemEdit {
			allowed = s.CanEdit(viewer, now)
		}
		if !allowed {
			httpapi.WriteError(w, http.StatusForbidden, "forbidden", "insufficient permissions")
			return
		}
		next(w, r)
	}
}

func (h *Handler) listSystems(w http.ResponseWriter, r *http.Request) {
	list, err := h.service.ListSystems(r.Context())
	if err != nil {
		writeError(w, err, "could not list the systems")
		return
	}
	places, err := h.service.ListPlaces(r.Context())
	if err != nil {
		writeError(w, err, "could not list the systems")
		return
	}
	// Only the systems the viewer may know exist, with the cavities they may know exist.
	httpapi.WriteJSON(w, http.StatusOK, SystemListVisibleTo(list, places, auth.ViewerFromContext(r.Context()), time.Now()))
}

func (h *Handler) getSystem(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	s, err := h.service.GetSystem(r.Context(), id)
	if err != nil {
		writeError(w, err, "could not read the system")
		return
	}
	// The cavities the viewer may see, each as they may see it; a system none of whose cavities they see
	// is not there for them.
	seen, ok := s.ViewedBy(auth.ViewerFromContext(r.Context()), time.Now())
	if !ok {
		writeError(w, ErrSystemNotFound, "could not read the system")
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, seen)
}

func (h *Handler) createSystem(w http.ResponseWriter, r *http.Request) {
	var body systemBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "invalid_body", "malformed JSON body")
		return
	}
	s, err := h.service.CreateSystem(r.Context(), actorAccount(r.Context()), body.Name, body.Description)
	if err != nil {
		writeError(w, err, "could not create the system")
		return
	}
	httpapi.NotifyAsync(h.notifier, fmt.Sprintf("🕳️ %s ha creado el sistema «%s».", h.actorLogin(r.Context()), s.Name))
	httpapi.WriteJSON(w, http.StatusCreated, s)
}

// systemAuditFields are the System fields an edit's notification diffs.
var systemAuditFields = []string{"Name", "Description"}

func (h *Handler) updateSystem(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body systemBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "invalid_body", "malformed JSON body")
		return
	}
	before, beforeErr := h.service.GetSystem(r.Context(), id)
	s, err := h.service.UpdateSystem(r.Context(), id, actorAccount(r.Context()), body.Name, body.Description)
	if err != nil {
		writeError(w, err, "could not edit the system")
		return
	}
	if beforeErr == nil {
		if diff := httpapi.DiffFields(before, s, systemAuditFields...); len(diff) > 0 {
			httpapi.NotifyAsync(h.notifier, fmt.Sprintf("✏️ %s ha editado el sistema «%s»:\n%s",
				h.actorLogin(r.Context()), before.Name, strings.Join(diff, "\n")))
		}
	}
	httpapi.WriteJSON(w, http.StatusOK, s)
}

func (h *Handler) deleteSystem(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	// Read before deleting, so the notice can still name it.
	s, getErr := h.service.GetSystem(r.Context(), id)
	if err := h.service.DeleteSystem(r.Context(), id); err != nil {
		writeError(w, err, "could not delete the system")
		return
	}
	if getErr == nil {
		httpapi.NotifyAsync(h.notifier, fmt.Sprintf("🗑️ %s ha borrado el sistema «%s».", h.actorLogin(r.Context()), s.Name))
	}
	w.WriteHeader(http.StatusNoContent)
}

func refNames(list []SystemPlaceRef) string {
	names := make([]string, len(list))
	for i, p := range list {
		names[i] = "«" + p.Name + "»"
	}
	return strings.Join(names, ", ")
}

// setSystemPlaces makes the cavities of a system exactly the given ones.
func (h *Handler) setSystemPlaces(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		PlaceIDs []int64 `json:"place_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "invalid_body", "malformed JSON body")
		return
	}
	if !h.mayEditPlaces(w, r, body.PlaceIDs) {
		return
	}
	before, after, err := h.service.SetSystemPlaces(r.Context(), id, actorAccount(r.Context()), body.PlaceIDs)
	if err != nil {
		writeError(w, err, "could not set the cavities of the system")
		return
	}
	if refNames(before) != refNames(after) {
		if s, err := h.service.GetSystem(r.Context(), id); err == nil {
			text := "ninguna"
			if len(after) > 0 {
				text = refNames(after)
			}
			httpapi.NotifyAsync(h.notifier, fmt.Sprintf("🕳️ %s ha cambiado las cavidades del sistema «%s»: %s.",
				h.actorLogin(r.Context()), s.Name, text))
		}
	}
	httpapi.WriteJSON(w, http.StatusOK, after)
}

// mayEditPlaces says whether the viewer may put the cavities in a system, which is to edit each of them; if not
// it has answered: a place they may not know exists is unknown to them, and one they may not edit is a 403.
// A place that is not there is left to the service to say.
func (h *Handler) mayEditPlaces(w http.ResponseWriter, r *http.Request, ids []int64) bool {
	viewer, now := auth.ViewerFromContext(r.Context()), time.Now()
	for _, id := range ids {
		p, err := h.service.GetPlace(r.Context(), id)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			writeError(w, err, "could not read the place")
			return false
		}
		if viewer.Moderator(now) {
			continue
		}
		if !p.CanSee(viewer, now, access.PartPlace) {
			writeError(w, ErrUnknownPlace, "could not set the cavities of the system")
			return false
		}
		if !p.CanEdit(viewer, now, access.PartPlace) {
			httpapi.WriteError(w, http.StatusForbidden, "forbidden", "insufficient permissions")
			return false
		}
	}
	return true
}

// systemChoice is the system a place ends up in when `sent` is asked for it and it is in `current`: what is
// asked, if it is the same, if the place leaves its system, or if the viewer may edit the system it joins;
// otherwise it stays as it was. A system that is not there is left to the service to say.
func (h *Handler) systemChoice(ctx context.Context, current, sent *int64) *int64 {
	if sent == nil || (current != nil && *current == *sent) {
		return sent
	}
	s, err := h.service.GetSystem(ctx, *sent)
	if err != nil {
		return sent
	}
	if s.CanEdit(auth.ViewerFromContext(ctx), time.Now()) {
		return sent
	}
	return current
}
