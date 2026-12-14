package places

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/cespedes/cuevasysimas/internal/access"
	"github.com/cespedes/cuevasysimas/internal/auth"
	"github.com/cespedes/cuevasysimas/internal/httpapi"
)

type Handler struct {
	service       *Service
	authenticator *auth.Authenticator
	notifier      httpapi.MutationNotifier
}

func NewHandler(service *Service, authenticator *auth.Authenticator, notifier httpapi.MutationNotifier) *Handler {
	return &Handler{service: service, authenticator: authenticator, notifier: notifier}
}

// gate runs inside Protect, so the viewer is a person that an issuer vouches for, with a group. What each
// place lets them do is asked of the place, by guard and by the handlers that edit; here the only thing is
// that a route that changes something finds the account of whoever acts, made the first time they do.
func (h *Handler) gate(method string, next http.HandlerFunc) http.HandlerFunc {
	write := method != http.MethodGet && method != http.MethodHead
	return func(w http.ResponseWriter, r *http.Request) {
		if write {
			// Whoever changes something is an account of the catalogue, made the first time they act.
			viewer := auth.ViewerFromContext(r.Context())
			account, err := h.service.AccountOf(r.Context(), viewer)
			if err != nil {
				httpapi.WriteError(w, http.StatusForbidden, "forbidden", "this person cannot act on the catalogue")
				return
			}
			r = r.WithContext(context.WithValue(r.Context(), accountContextKey{}, account.ID))
		}
		next(w, r)
	}
}

// guard is the question of a route about one place: is it there for this viewer (404 if it is closed to
// them), and may they do the action to the part of it (403 `forbidden`)? A viewer who may manage the place may
// do anything to it; `manage` asks only that. The place is put in the context for the handler.
// actionDelete is what guard asks for deleting a place: to manage it, or to have made it and be the only one who changed it.
const actionDelete access.Action = "delete"

func (h *Handler) guard(action access.Action, part access.Part, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r, "id")
		if !ok {
			return
		}
		p, err := h.service.GetPlace(r.Context(), id)
		if err != nil {
			writeError(w, err, "could not read the place")
			return
		}
		viewer, now := auth.ViewerFromContext(r.Context()), time.Now()
		if !p.CanSee(viewer, now, access.PartPlace) {
			writeError(w, ErrNotFound, "could not read the place")
			return
		}
		allowed := false
		switch action {
		case access.ActionSee:
			allowed = p.CanSee(viewer, now, part)
		case access.ActionWrite:
			allowed = p.CanEdit(viewer, now, part)
		case access.ActionManage:
			allowed = p.CanManage(viewer, now)
		case actionDelete:
			// Whoever manages the place, or whoever made it while nobody else has touched it.
			allowed = p.CanManage(viewer, now)
			if !allowed {
				own, err := h.service.CanDeleteOwn(r.Context(), viewer, id)
				if err != nil {
					writeError(w, err, "could not read the place")
					return
				}
				allowed = own
			}
		}
		// A photo says where a place is (the entrance, the view) and its metadata may say it exactly, so the files are
		// not more open than the location: whoever may not see where the place is has no files, to see or to change.
		if part == access.PartFiles && !p.CanSee(viewer, now, access.PartCoordinates) {
			allowed = false
		}
		if !allowed {
			httpapi.WriteError(w, http.StatusForbidden, "forbidden", "insufficient permissions")
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), placeContextKey{}, p)))
	}
}

// writePlace answers with the place as the viewer may see it: after a change the person may no longer see all of
// it, and who the place is granted to is for whoever manages it.
func (h *Handler) writePlace(w http.ResponseWriter, r *http.Request, status int, p Place) {
	seen, ok := p.ViewedBy(auth.ViewerFromContext(r.Context()), time.Now())
	if !ok {
		// What was done is done, and the place is no longer one the person may see: nothing of it is said.
		httpapi.WriteJSON(w, status, map[string]any{})
		return
	}
	httpapi.WriteJSON(w, status, seen)
}

type placeContextKey struct{}

// guardedPlace is the place that guard found, as it is (not redacted): a handler that had it guarded may use it
// to know what the viewer may change.
func guardedPlace(ctx context.Context) (Place, bool) {
	p, ok := ctx.Value(placeContextKey{}).(Place)
	return p, ok
}

// RegisterRoutes: whoever an issuer vouches for, with a group, reads the places that they may see, creates
// places (which start private, granted to their groups) and changes those that the place lets them (edit, or
// manage for how open it is, who is granted and deleting it), with their points and files, each by what the
// place says. The systems follow the places they link (guardSystem); the reference data and the zones that
// exist are for the people of the trusted issuers, whose admins manage the reference data. A client asks the names
// of the places it keeps and says which it uses, with any assertion about somebody in a group who may know
// the place.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	a := h.authenticator
	edit, see := access.ActionWrite, access.ActionSee
	mux.Handle("GET /api/v1/me", a.ProtectPeople(h.me))
	mux.Handle("GET /api/v1/places/types", a.ProtectPeople(h.gate("GET", h.listTypes)))
	mux.Handle("POST /api/v1/places/types", a.ProtectTrustedOrModerators(h.gate("POST", h.createType), "admin"))
	mux.Handle("PUT /api/v1/places/types/{id}", a.ProtectTrustedOrModerators(h.gate("PUT", h.renameType), "admin"))
	mux.Handle("DELETE /api/v1/places/types/{id}", a.ProtectTrustedOrModerators(h.gate("DELETE", h.deleteType), "admin"))

	mux.Handle("GET /api/v1/places/geologies", a.ProtectPeople(h.gate("GET", h.listGeologies)))
	mux.Handle("POST /api/v1/places/geologies", a.ProtectTrustedOrModerators(h.gate("POST", h.createGeology), "admin"))
	mux.Handle("PUT /api/v1/places/geologies/{id}", a.ProtectTrustedOrModerators(h.gate("PUT", h.renameGeology), "admin"))
	mux.Handle("DELETE /api/v1/places/geologies/{id}", a.ProtectTrustedOrModerators(h.gate("DELETE", h.deleteGeology), "admin"))

	mux.Handle("GET /api/v1/places/subtypes", a.ProtectPeople(h.gate("GET", h.listSubtypes)))
	mux.Handle("POST /api/v1/places/subtypes", a.ProtectTrustedOrModerators(h.gate("POST", h.createSubtype), "admin"))
	mux.Handle("PUT /api/v1/places/subtypes/{id}", a.ProtectTrustedOrModerators(h.gate("PUT", h.renameSubtype), "admin"))
	mux.Handle("DELETE /api/v1/places/subtypes/{id}", a.ProtectTrustedOrModerators(h.gate("DELETE", h.deleteSubtype), "admin"))

	mux.Handle("GET /api/v1/places", a.ProtectPeople(h.gate("GET", h.list)))
	mux.Handle("POST /api/v1/places", a.ProtectPeople(h.gate("POST", h.limited(true, h.create))))
	mux.Handle("GET /api/v1/places/{id}", a.ProtectPeople(h.gate("GET", h.get)))
	mux.Handle("PUT /api/v1/places/{id}", a.ProtectPeople(h.guard(edit, access.PartPlace, h.gate("PUT", h.limited(false, h.update)))))
	mux.Handle("PATCH /api/v1/places/{id}", a.ProtectPeople(h.guard(edit, access.PartPlace, h.gate("PATCH", h.limited(false, h.patch)))))
	mux.Handle("GET /api/v1/places/{id}/history", a.ProtectPeople(h.guard(see, access.PartPlace, h.gate("GET", h.history))))
	mux.Handle("POST /api/v1/places/{id}/revert", a.ProtectPeople(h.guard(edit, access.PartPlace, h.gate("POST", h.limited(false, h.revert)))))
	mux.Handle("POST /api/v1/places/{id}/reports", a.ProtectPeople(h.guard(see, access.PartPlace, h.gate("POST", h.report))))
	mux.Handle("PUT /api/v1/places/{id}/settings/visibility", a.ProtectPeople(h.guard(access.ActionManage, access.PartPlace, h.gate("PUT", h.setVisibility))))
	mux.Handle("GET /api/v1/places/{id}/settings/grants", a.ProtectPeople(h.guard(access.ActionManage, access.PartPlace, h.gate("GET", h.getGrants))))
	mux.Handle("PUT /api/v1/places/{id}/settings/grants", a.ProtectPeople(h.guard(access.ActionManage, access.PartPlace, h.gate("PUT", h.setGrants))))
	mux.Handle("DELETE /api/v1/places/{id}", a.ProtectPeople(h.guard(actionDelete, access.PartPlace, h.gate("DELETE", h.delete))))
	mux.Handle("PUT /api/v1/places/{id}/links/osm", a.ProtectPeople(h.guard(edit, access.PartPlace, h.gate("PUT", h.limited(false, h.linkOsm)))))
	mux.Handle("DELETE /api/v1/places/{id}/links/osm", a.ProtectPeople(h.guard(edit, access.PartPlace, h.gate("DELETE", h.limited(false, h.unlinkOsm)))))
	mux.Handle("POST /api/v1/places/{id}/links/osm/review", a.ProtectPeople(h.guard(edit, access.PartPlace, h.gate("POST", h.limited(false, h.reviewOsm)))))

	// What a client that uses places asks and says: the names of the places it keeps the ids of, and which it uses.
	mux.Handle("GET /api/v1/places/refs", a.Protect(h.refs))
	mux.Handle("PUT /api/v1/places/{id}/references/{key}", a.Protect(h.addReference))
	mux.Handle("DELETE /api/v1/places/{id}/references/{key}", a.Protect(h.removeReference))

	mux.Handle("POST /api/v1/places/{id}/points", a.ProtectPeople(h.guard(edit, access.PartPoints, h.gate("POST", h.limited(false, h.addPoint)))))
	mux.Handle("PUT /api/v1/places/{id}/points/{pointId}", a.ProtectPeople(h.guard(edit, access.PartPoints, h.gate("PUT", h.limited(false, h.updatePoint)))))
	mux.Handle("DELETE /api/v1/places/{id}/points/{pointId}", a.ProtectPeople(h.guard(edit, access.PartPoints, h.gate("DELETE", h.limited(false, h.deletePoint)))))

	mux.Handle("GET /api/v1/places/{id}/files", a.ProtectPeople(h.guard(see, access.PartFiles, h.gate("GET", h.listFiles(placeOwner)))))
	mux.Handle("POST /api/v1/places/{id}/files", a.ProtectPeople(h.guard(edit, access.PartFiles, h.gate("POST", h.addFile(placeOwner)))))
	mux.Handle("GET /api/v1/places/{id}/files/{fileId}/file", a.ProtectPeople(h.guard(see, access.PartFiles, h.gate("GET", h.file(placeOwner)))))
	mux.Handle("DELETE /api/v1/places/{id}/files/{fileId}", a.ProtectPeople(h.guard(edit, access.PartFiles, h.gate("DELETE", h.deleteFile(placeOwner)))))

	// Systems link caves of any place: each viewer sees the cavities they may see, and changes a system only
	// if they may edit every one of its cavities (guardSystem).
	mux.Handle("GET /api/v1/systems", a.ProtectPeople(h.gate("GET", h.listSystems)))
	mux.Handle("POST /api/v1/systems", a.ProtectPeople(h.gate("POST", h.createSystem)))
	mux.Handle("GET /api/v1/systems/{id}", a.ProtectPeople(h.gate("GET", h.getSystem)))
	mux.Handle("PUT /api/v1/systems/{id}", a.ProtectPeople(h.gate("PUT", h.guardSystem(systemEdit, h.updateSystem))))
	mux.Handle("DELETE /api/v1/systems/{id}", a.ProtectPeople(h.gate("DELETE", h.guardSystem(systemEdit, h.deleteSystem)), "admin", "board"))
	mux.Handle("PUT /api/v1/systems/{id}/places", a.ProtectPeople(h.gate("PUT", h.guardSystem(systemEdit, h.setSystemPlaces))))
	mux.Handle("GET /api/v1/systems/{id}/files", a.ProtectPeople(h.gate("GET", h.guardSystem(systemContent, h.listFiles(systemOwner)))))
	mux.Handle("POST /api/v1/systems/{id}/files", a.ProtectPeople(h.gate("POST", h.guardSystem(systemEdit, h.addFile(systemOwner)))))
	mux.Handle("GET /api/v1/systems/{id}/files/{fileId}/file", a.ProtectPeople(h.gate("GET", h.guardSystem(systemContent, h.file(systemOwner)))))
	mux.Handle("DELETE /api/v1/systems/{id}/files/{fileId}", a.ProtectPeople(h.gate("DELETE", h.guardSystem(systemEdit, h.deleteFile(systemOwner)))))
}

// actorLogin is how a notice names who acts: the name the issuer gave of the person (for the club, their
// login). The catalogue does not look people up.
func (h *Handler) actorLogin(ctx context.Context) string {
	if name := auth.ViewerFromContext(ctx).Name; name != "" {
		return name
	}
	return "alguien"
}

type accountContextKey struct{}

// actorAccount is the id of the account of whoever is changing something: what the catalogue keeps of who
// did it. A route that changes something has it from the gate, which makes the account the first time a
// person acts.
func actorAccount(ctx context.Context) int64 {
	id, _ := ctx.Value(accountContextKey{}).(int64)
	return id
}

func writeError(w http.ResponseWriter, err error, fallback string) {
	type mapping struct {
		err    error
		status int
		code   string
	}
	for _, m := range []mapping{
		{ErrNotFound, http.StatusNotFound, "not_found"},
		{ErrEditConflict, http.StatusConflict, "edit_conflict"},
		{ErrNotEditable, http.StatusForbidden, "forbidden"},
		{ErrTextTooLong, http.StatusBadRequest, "text_too_long"},
		{ErrTooManyPoints, http.StatusBadRequest, "too_many_points"},
		{ErrRevisionNotFound, http.StatusNotFound, "not_found"},
		{ErrTooManyEdits, http.StatusTooManyRequests, "too_many_changes"},
		{ErrTooManyCreations, http.StatusTooManyRequests, "too_many_changes"},
		{ErrFileTypeNotAllowed, http.StatusBadRequest, "file_type_not_allowed"},
		{ErrTooManyUploads, http.StatusTooManyRequests, "too_many_uploads"},
		{ErrInvalidReport, http.StatusBadRequest, "invalid_report"},
		{ErrTooManyReports, http.StatusTooManyRequests, "too_many_reports"},
		{ErrPointNotFound, http.StatusNotFound, "not_found"},
		{ErrFileNotFound, http.StatusNotFound, "not_found"},
		{ErrEmptyFile, http.StatusBadRequest, "file_required"},
		{ErrTitleTooLong, http.StatusBadRequest, "file_title_too_long"},
		{ErrNotYours, http.StatusForbidden, "place_file_not_yours"},
		{ErrTypeNotFound, http.StatusNotFound, "not_found"},
		{ErrUnknownType, http.StatusBadRequest, "unknown_place_type"},
		{ErrUnknownOsmElement, http.StatusBadRequest, "unknown_osm_element"},
		{ErrOsmElementInUse, http.StatusConflict, "osm_element_in_use"},
		{ErrNotLinked, http.StatusConflict, "place_not_linked"},
		{ErrTypeRequired, http.StatusBadRequest, "place_type_required"},
		{ErrAreaRequired, http.StatusBadRequest, "place_area_required"},
		{ErrUnknownArea, http.StatusBadRequest, "unknown_area"},
		{ErrBlankName, http.StatusBadRequest, "place_name_required"},
		{ErrGeologyNotFound, http.StatusNotFound, "not_found"},
		{ErrUnknownGeology, http.StatusBadRequest, "unknown_geology"},
		{ErrBlankGeologyName, http.StatusBadRequest, "geology_name_required"},
		{ErrDuplicateGeology, http.StatusConflict, "duplicate_geology"},
		{ErrGeologyInUse, http.StatusConflict, "geology_in_use"},
		{ErrSubtypeNotFound, http.StatusNotFound, "not_found"},
		{ErrUnknownSubtype, http.StatusBadRequest, "unknown_subtype"},
		{ErrSubtypeRequired, http.StatusBadRequest, "place_subtype_required"},
		{ErrBlankSubtypeName, http.StatusBadRequest, "subtype_name_required"},
		{ErrDuplicateSubtype, http.StatusConflict, "duplicate_subtype"},
		{ErrSubtypeInUse, http.StatusConflict, "subtype_in_use"},
		{ErrInvalidAltNames, http.StatusBadRequest, "invalid_alt_names"},
		{ErrSystemNotFound, http.StatusNotFound, "not_found"},
		{ErrBlankSystemName, http.StatusBadRequest, "system_name_required"},
		{ErrSystemNameLength, http.StatusBadRequest, "system_name_too_long"},
		{ErrDuplicateSystem, http.StatusConflict, "duplicate_system"},
		{ErrUnknownSystem, http.StatusBadRequest, "unknown_system"},
		{ErrNotACavity, http.StatusBadRequest, "not_a_cavity"},
		{ErrUnknownPlace, http.StatusBadRequest, "unknown_place"},
		{ErrInvalidState, http.StatusBadRequest, "invalid_place_state"},
		{ErrInvalidCoords, http.StatusBadRequest, "invalid_coordinates"},
		{ErrInvalidAltitude, http.StatusBadRequest, "invalid_altitude"},
		{ErrInvalidMeasure, http.StatusBadRequest, "invalid_place_measure"},
		{ErrFieldsForKind, http.StatusBadRequest, "invalid_place_fields"},
		{ErrInvalidPointKind, http.StatusBadRequest, "invalid_point_kind"},
		{ErrBlankTypeName, http.StatusBadRequest, "place_type_name_required"},
		{ErrDuplicateType, http.StatusConflict, "duplicate_place_type"},
		{ErrTypeInUse, http.StatusConflict, "place_type_in_use"},
		{ErrFixedType, http.StatusConflict, "fixed_place_type"},
		{ErrInUse, http.StatusConflict, "place_in_use"},
		{ErrInvalidReference, http.StatusBadRequest, "invalid_reference"},
		{ErrInvalidVisibility, http.StatusBadRequest, "invalid_place_visibility"},
		{ErrVisibilityTooOpen, http.StatusBadRequest, "visibility_too_open"},
		{ErrPlaceProtected, http.StatusBadRequest, "place_protected"},
		{ErrInvalidGrant, http.StatusBadRequest, "invalid_grant"},
		{ErrDuplicateGrant, http.StatusBadRequest, "duplicate_grant"},
		{ErrTooManyGrants, http.StatusBadRequest, "too_many_grants"},
	} {
		if errors.Is(err, m.err) {
			httpapi.WriteError(w, m.status, m.code, err.Error())
			return
		}
	}
	httpapi.WriteError(w, http.StatusInternalServerError, "internal_error", fallback)
}

// pathID reads a numeric path value, answering 400 itself if it is not one.
func pathID(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "invalid_id", "id must be numeric")
		return 0, false
	}
	return id, true
}

// ----- types -----

type typeBody struct {
	Name string `json:"name"`
	// HasState is for a new type only: whether its places have a state. It does not change afterwards.
	HasState bool `json:"has_state"`
}

func (h *Handler) listTypes(w http.ResponseWriter, r *http.Request) {
	list, err := h.service.ListTypes(r.Context())
	if err != nil {
		writeError(w, err, "could not list the types")
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, list)
}

func (h *Handler) createType(w http.ResponseWriter, r *http.Request) {
	var body typeBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "invalid_body", "malformed JSON body")
		return
	}
	t, err := h.service.CreateType(r.Context(), body.Name, body.HasState)
	if err != nil {
		writeError(w, err, "could not create the type")
		return
	}
	httpapi.NotifyAsync(h.notifier, fmt.Sprintf("🏷️ %s ha añadido el tipo de lugar «%s».", h.actorLogin(r.Context()), t.Name))
	httpapi.WriteJSON(w, http.StatusCreated, t)
}

func (h *Handler) renameType(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body typeBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "invalid_body", "malformed JSON body")
		return
	}
	before, beforeErr := h.service.GetType(r.Context(), id)
	t, err := h.service.RenameType(r.Context(), id, body.Name)
	if err != nil {
		writeError(w, err, "could not rename the type")
		return
	}
	if beforeErr == nil && before.Name != t.Name {
		httpapi.NotifyAsync(h.notifier, fmt.Sprintf("✏️ %s ha cambiado el tipo de lugar «%s» por «%s».",
			h.actorLogin(r.Context()), before.Name, t.Name))
	}
	httpapi.WriteJSON(w, http.StatusOK, t)
}

func (h *Handler) deleteType(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	t, getErr := h.service.GetType(r.Context(), id)
	if err := h.service.DeleteType(r.Context(), id); err != nil {
		writeError(w, err, "could not delete the type")
		return
	}
	if getErr == nil {
		httpapi.NotifyAsync(h.notifier, fmt.Sprintf("🗑️ %s ha borrado el tipo de lugar «%s».", h.actorLogin(r.Context()), t.Name))
	}
	w.WriteHeader(http.StatusNoContent)
}

// ----- geologies -----

func (h *Handler) listGeologies(w http.ResponseWriter, r *http.Request) {
	list, err := h.service.ListGeologies(r.Context())
	if err != nil {
		writeError(w, err, "could not list the geologies")
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, list)
}

func (h *Handler) createGeology(w http.ResponseWriter, r *http.Request) {
	var body typeBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "invalid_body", "malformed JSON body")
		return
	}
	g, err := h.service.CreateGeology(r.Context(), body.Name)
	if err != nil {
		writeError(w, err, "could not create the geology")
		return
	}
	httpapi.NotifyAsync(h.notifier, fmt.Sprintf("🪨 %s ha añadido la geología «%s» a los lugares.", h.actorLogin(r.Context()), g.Name))
	httpapi.WriteJSON(w, http.StatusCreated, g)
}

func (h *Handler) renameGeology(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body typeBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "invalid_body", "malformed JSON body")
		return
	}
	before, beforeErr := h.service.GetGeology(r.Context(), id)
	g, err := h.service.RenameGeology(r.Context(), id, body.Name)
	if err != nil {
		writeError(w, err, "could not rename the geology")
		return
	}
	if beforeErr == nil && before.Name != g.Name {
		httpapi.NotifyAsync(h.notifier, fmt.Sprintf("✏️ %s ha cambiado la geología «%s» por «%s».",
			h.actorLogin(r.Context()), before.Name, g.Name))
	}
	httpapi.WriteJSON(w, http.StatusOK, g)
}

func (h *Handler) deleteGeology(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	g, getErr := h.service.GetGeology(r.Context(), id)
	if err := h.service.DeleteGeology(r.Context(), id); err != nil {
		writeError(w, err, "could not delete the geology")
		return
	}
	if getErr == nil {
		httpapi.NotifyAsync(h.notifier, fmt.Sprintf("🗑️ %s ha borrado la geología «%s».", h.actorLogin(r.Context()), g.Name))
	}
	w.WriteHeader(http.StatusNoContent)
}

// ----- subtypes -----

func (h *Handler) listSubtypes(w http.ResponseWriter, r *http.Request) {
	list, err := h.service.ListSubtypes(r.Context())
	if err != nil {
		writeError(w, err, "could not list the subtypes")
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, list)
}

func (h *Handler) createSubtype(w http.ResponseWriter, r *http.Request) {
	var body typeBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "invalid_body", "malformed JSON body")
		return
	}
	g, err := h.service.CreateSubtype(r.Context(), body.Name)
	if err != nil {
		writeError(w, err, "could not create the subtype")
		return
	}
	httpapi.NotifyAsync(h.notifier, fmt.Sprintf("🧭 %s ha añadido el subtipo de cavidad «%s».", h.actorLogin(r.Context()), g.Name))
	httpapi.WriteJSON(w, http.StatusCreated, g)
}

func (h *Handler) renameSubtype(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body typeBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "invalid_body", "malformed JSON body")
		return
	}
	before, beforeErr := h.service.GetSubtype(r.Context(), id)
	g, err := h.service.RenameSubtype(r.Context(), id, body.Name)
	if err != nil {
		writeError(w, err, "could not rename the subtype")
		return
	}
	if beforeErr == nil && before.Name != g.Name {
		httpapi.NotifyAsync(h.notifier, fmt.Sprintf("✏️ %s ha cambiado el subtipo de cavidad «%s» por «%s».",
			h.actorLogin(r.Context()), before.Name, g.Name))
	}
	httpapi.WriteJSON(w, http.StatusOK, g)
}

func (h *Handler) deleteSubtype(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	g, getErr := h.service.GetSubtype(r.Context(), id)
	if err := h.service.DeleteSubtype(r.Context(), id); err != nil {
		writeError(w, err, "could not delete the subtype")
		return
	}
	if getErr == nil {
		httpapi.NotifyAsync(h.notifier, fmt.Sprintf("🗑️ %s ha borrado el subtipo de cavidad «%s».", h.actorLogin(r.Context()), g.Name))
	}
	w.WriteHeader(http.StatusNoContent)
}

// ----- places -----

// placeBody is what creating or editing a place takes.
type placeBody struct {
	TypeID            int64    `json:"type_id"`
	Name              string   `json:"name"`
	AltNames          []string `json:"alt_names"`
	State             string   `json:"state"`
	SubtypeID         *int64   `json:"subtype_id"`
	SystemID          *int64   `json:"system_id"`
	AreaID            int64    `json:"area_id"`
	Lat               *float64 `json:"lat"`
	Lon               *float64 `json:"lon"`
	AltitudeM         *int     `json:"altitude_m"`
	Access            *string  `json:"access"`
	Description       *string  `json:"description"`
	DepthM            *int     `json:"depth_m"`
	HorizontalLengthM *int     `json:"horizontal_length_m"`
	GeologyID         *int64   `json:"geology_id"`
	TechnicalSheet    *string  `json:"technical_sheet"`
	// OsmType and OsmID are for a place made from an element of the OpenStreetMap mirror; only a creation
	// takes them, an edit does not read them.
	OsmType *string `json:"osm_type"`
	OsmID   *int64  `json:"osm_id"`
	// Visibility and Grants are never read from a request: they are set apart (settings/visibility and
	// settings/grants).
	Visibility *Visibility `json:"-"`
	Grants     []Grant     `json:"-"`
}

func (b placeBody) input() Input { return Input(b) }

// inWhere ends a notice that names a place with where it is (" en Madrid, Comunidad de Madrid, España"),
// or with nothing if its zone is not known.
func inWhere(where string) string {
	if where == "" {
		return ""
	}
	return " en " + where
}

// placeAuditFields are the Place fields an edit's notification diffs: those Input can change (the type
// by its name).
var placeAuditFields = []string{
	"TypeName", "Subtype", "System", "Name", "AltNames", "State", "Where", "Lat", "Lon", "AltitudeM", "Access",
	"Description", "DepthM", "HorizontalLengthM", "Geology", "TechnicalSheet",
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	list, err := h.service.ListPlaces(r.Context())
	if err != nil {
		writeError(w, err, "could not list the places")
		return
	}
	// Only the places the viewer may know exist, each as they may see it.
	httpapi.WriteJSON(w, http.StatusOK, VisibleTo(list, auth.ViewerFromContext(r.Context()), time.Now()))
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	p, err := h.service.GetPlace(r.Context(), id)
	if err != nil {
		writeError(w, err, "could not read the place")
		return
	}
	// A place the viewer may not see is not there for them.
	seen, ok := p.ViewedBy(auth.ViewerFromContext(r.Context()), time.Now())
	if !ok {
		writeError(w, ErrNotFound, "could not read the place")
		return
	}
	viewer, now := auth.ViewerFromContext(r.Context()), time.Now()
	for _, part := range access.Parts {
		if p.CanEdit(viewer, now, part) {
			seen.Editable = append(seen.Editable, part)
		}
	}
	seen.Manageable = p.CanManage(viewer, now)
	seen.Deletable = seen.Manageable
	if !seen.Deletable {
		own, err := h.service.CanDeleteOwn(r.Context(), viewer, p.ID)
		if err != nil {
			writeError(w, err, "could not read the place")
			return
		}
		seen.Deletable = own
	}
	httpapi.WriteJSON(w, http.StatusOK, seen)
}

// setVisibility (PUT /places/{id}/settings/visibility, a longer path because /places/{id}/visibility would clash with the
// reference data under /places/types) changes how open a place is: admin and board only, the whole of it at once. It is a
// change of the place like any other, so it says who and when, and it is announced.
func (h *Handler) setVisibility(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body Visibility
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "invalid_body", "malformed JSON body")
		return
	}
	before, beforeErr := h.service.GetPlace(r.Context(), id)
	p, err := h.service.SetVisibility(r.Context(), id, actorAccount(r.Context()), body)
	if err != nil {
		writeError(w, err, "could not change the visibility of the place")
		return
	}
	if beforeErr == nil {
		if changes := visibilityChanges(before.Visibility, p.Visibility); changes != "" {
			httpapi.NotifyAsync(h.notifier, fmt.Sprintf("👁️ %s ha cambiado la visibilidad del lugar «%s»%s: %s.",
				h.actorLogin(r.Context()), p.Name, inWhere(p.Where), changes))
		}
	}
	h.writePlace(w, r, http.StatusOK, p)
}

// getGrants (GET /places/{id}/settings/grants) says who the place is granted to: whoever manages it may read it.
func (h *Handler) getGrants(w http.ResponseWriter, r *http.Request) {
	p, _ := guardedPlace(r.Context())
	grants := sortedGrants(p.grants)
	httpapi.WriteJSON(w, http.StatusOK, grants)
}

// setGrants (PUT /places/{id}/settings/grants) replaces who the place is granted to: a list of {principal, level}.
// It is a change of the place like any other, and it is announced.
func (h *Handler) setGrants(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body []Grant
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body == nil {
		httpapi.WriteError(w, http.StatusBadRequest, "invalid_body", "the body is a list of grants")
		return
	}
	before, _ := guardedPlace(r.Context())
	p, err := h.service.SetGrants(r.Context(), id, actorAccount(r.Context()), body)
	if err != nil {
		writeError(w, err, "could not change who the place is granted to")
		return
	}
	if !equalGrants(before.grants, p.grants) {
		httpapi.NotifyAsync(h.notifier, fmt.Sprintf("🔑 %s ha cambiado a quién se concede el lugar «%s»%s: %s.",
			h.actorLogin(r.Context()), p.Name, inWhere(p.Where), grantsSummary(p.grants)))
	}
	h.writePlace(w, r, http.StatusOK, p)
}

func equalGrants(a, b []Grant) bool {
	a, b = sortedGrants(a), sortedGrants(b)
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func grantsSummary(grants []Grant) string {
	if len(grants) == 0 {
		return "a nadie"
	}
	parts := make([]string, len(grants))
	for i, g := range sortedGrants(grants) {
		parts[i] = g.Principal + " (" + string(g.Level) + ")"
	}
	return strings.Join(parts, ", ")
}

// visibilityChanges says what changed between two visibilities, for the notice; empty if nothing did.
func visibilityChanges(before, after Visibility) string {
	audience := func(a Audience) string {
		switch a {
		case AudiencePublic:
			return "público"
		case AudienceRegistered:
			return "para las personas registradas"
		}
		return "privado"
	}
	var changes []string
	for _, level := range []struct {
		name          string
		before, after Audience
	}{
		{"el lugar", before.Place, after.Place},
		{"la localización", before.Location, after.Location},
		{"el contenido", before.Content, after.Content},
	} {
		if level.before != level.after {
			changes = append(changes, fmt.Sprintf("%s pasa de %s a %s", level.name, audience(level.before), audience(level.after)))
		}
	}
	if before.Edit != after.Edit {
		if after.Edit == AudienceRegistered {
			changes = append(changes, "cualquier persona registrada puede editarlo")
		} else {
			changes = append(changes, "solo pueden editarlo las personas a las que se ha concedido")
		}
	}
	if before.Protected != after.Protected {
		if after.Protected {
			changes = append(changes, "queda protegido")
		} else {
			changes = append(changes, "deja de estar protegido")
		}
	}
	return strings.Join(changes, "; ")
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	var body placeBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "invalid_body", "malformed JSON body")
		return
	}
	in := body.input()
	// A place that a client makes is private, granted to the groups of whoever makes it (who edit it) and to
	// the admins and the board of their issuer (who manage it). One that a person of the site makes starts as
	// it does in the site: open, as far as the site opens it, and granted to nobody.
	in.Grants = CreatorGrants(auth.ViewerFromContext(r.Context()))
	if isRegistered(r.Context()) {
		if err := CheckSize(in, nil); err != nil {
			writeError(w, err, "could not create the place")
			return
		}
		in.Visibility, in.Grants = &OpenVisibility, nil
	}
	in.SystemID = h.systemChoice(r.Context(), nil, in.SystemID)
	p, err := h.service.CreatePlace(r.Context(), actorAccount(r.Context()), in)
	if err != nil {
		writeError(w, err, "could not create the place")
		return
	}
	httpapi.NotifyAsync(h.notifier, fmt.Sprintf("📍 %s ha añadido el lugar «%s» (%s)%s.",
		h.actorLogin(r.Context()), p.Name, p.TypeName, inWhere(p.Where)))
	h.writePlace(w, r, http.StatusCreated, p)
}

// updateBody is what editing a place takes: the place as it should be, and, if the person says them, the
// revision they saw and a note on the change.
type updateBody struct {
	placeBody
	// BaseRevision is the revision of the place that the person saw (Place.Revision): if the place has
	// changed since, nothing is written and the answer is 409 `edit_conflict`. Without it the edit is made on
	// the place as it is.
	BaseRevision *int `json:"base_revision"`
	// Summary is a note on the change, kept in the history.
	Summary string `json:"summary"`
	// Points, if it is there, are all the other points of the place, which replace its own in the same
	// revision. Without it the points are left as they are (they have their own routes).
	Points *[]pointBody `json:"points"`
}

// editedPlace answers a request that edited a place: with the place, and, if the edit changed nothing, with
// the place as it was (an edit that is already done is not a failure).
func (h *Handler) editedPlace(w http.ResponseWriter, r *http.Request, id int64, before Place, beforeErr error, p Place, err error) {
	if errors.Is(err, ErrNothingChanged) {
		p, err = h.service.GetPlace(r.Context(), id)
	}
	if err != nil {
		writeError(w, err, "could not edit the place")
		return
	}
	if beforeErr == nil {
		if diff := httpapi.DiffFields(before, p, placeAuditFields...); len(diff) > 0 {
			httpapi.NotifyAsync(h.notifier, fmt.Sprintf("✏️ %s ha editado el lugar «%s»%s:\n%s",
				h.actorLogin(r.Context()), before.Name, inWhere(before.Where), strings.Join(diff, "\n")))
		}
	}
	h.writePlace(w, r, http.StatusOK, p)
}

// update (PUT /places/{id}) is the one way of editing a place, for everybody: only the parts of the place
// that the viewer may change are changed (the rest stays as it is, whatever the body says), and the change is a
// revision of the history, with its note, made on the revision that the person says they saw.
func (h *Handler) update(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body updateBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "invalid_body", "malformed JSON body")
		return
	}
	before, beforeErr := h.service.GetPlace(r.Context(), id)
	in := body.placeBody.input()
	in.OsmType, in.OsmID = nil, nil // The element a place is does not change with an edit.
	if beforeErr == nil {
		// The system is one of the parts they may edit.
		in.SystemID = h.systemChoice(r.Context(), before.SystemID, in.SystemID)
	}
	e := Edit{Summary: body.Summary, Input: in, SetSystem: true, KeepPoints: body.Points == nil, Unconditional: body.BaseRevision == nil}
	if body.BaseRevision != nil {
		e.Base = *body.BaseRevision
	}
	if body.Points != nil {
		e.Points = make([]PointInput, len(*body.Points))
		for i, pt := range *body.Points {
			e.Points[i] = pt.input()
		}
	}
	p, err := h.service.Edit(r.Context(), id, actorAccount(r.Context()), auth.ViewerFromContext(r.Context()), e)
	h.editedPlace(w, r, id, before, beforeErr, p, err)
}

// patchFields are the fields of a place that a partial edit may name: those of an edit, but not the
// OpenStreetMap element (a place is linked with its own routes).
var patchFields = map[string]bool{
	"type_id": true, "name": true, "alt_names": true, "state": true, "subtype_id": true,
	"system_id": true, "area_id": true, "lat": true, "lon": true, "altitude_m": true, "access": true,
	"description": true, "depth_m": true, "horizontal_length_m": true, "geology_id": true,
	"technical_sheet": true,
}

// patch (PATCH /places/{id}) changes only the fields the body names and leaves the rest of the place as
// it is: a field that is not there is not touched, and one that is there as null is cleared. The result
// has to be a valid place, exactly as for a whole edit, and the change is a revision like any other. The body
// may also say `base_revision` and `summary`, as a whole edit does.
func (h *Handler) patch(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	raw, err := io.ReadAll(r.Body)
	var named map[string]json.RawMessage
	if err != nil || json.Unmarshal(raw, &named) != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "invalid_body", "malformed JSON body")
		return
	}
	var base *int
	var summary string
	if v, has := named["base_revision"]; has {
		base = new(int)
		if json.Unmarshal(v, base) != nil {
			httpapi.WriteError(w, http.StatusBadRequest, "invalid_body", "base_revision must be a number")
			return
		}
		delete(named, "base_revision")
	}
	if v, has := named["summary"]; has {
		if json.Unmarshal(v, &summary) != nil {
			httpapi.WriteError(w, http.StatusBadRequest, "invalid_body", "summary must be a text")
			return
		}
		delete(named, "summary")
	}
	if len(named) == 0 {
		httpapi.WriteError(w, http.StatusBadRequest, "invalid_body", "no field to change")
		return
	}
	for field := range named {
		if !patchFields[field] {
			httpapi.WriteError(w, http.StatusBadRequest, "invalid_body", "unknown field "+field)
			return
		}
	}
	fields, _ := json.Marshal(named)
	before, beforeErr := h.service.GetPlace(r.Context(), id)
	p, err := h.service.Patch(r.Context(), id, actorAccount(r.Context()), auth.ViewerFromContext(r.Context()), base, summary,
		func(current Input) (Input, error) {
			// Decoding into a body that already has the place's values changes only what the JSON names.
			// (a copy: decoding writes through the pointers that it finds, which are those of `current` too)
			body := placeBody(cloneInput(current))
			if err := json.Unmarshal(fields, &body); err != nil {
				return Input{}, errInvalidBody
			}
			merged := body.input()
			if beforeErr == nil {
				// The system is one of the parts they may edit; the rest is restricted by the edit.
				merged.SystemID = h.systemChoice(r.Context(), before.SystemID, merged.SystemID)
			}
			return merged, nil
		})
	if errors.Is(err, errInvalidBody) {
		httpapi.WriteError(w, http.StatusBadRequest, "invalid_body", "a field has the wrong type")
		return
	}
	h.editedPlace(w, r, id, before, beforeErr, p, err)
}

// cloneInput is a copy of the input that shares no pointer with it.
func cloneInput(in Input) Input {
	copyOf := func(p *string) *string {
		if p == nil {
			return nil
		}
		v := *p
		return &v
	}
	copyInt := func(p *int) *int {
		if p == nil {
			return nil
		}
		v := *p
		return &v
	}
	copyID := func(p *int64) *int64 {
		if p == nil {
			return nil
		}
		v := *p
		return &v
	}
	copyFloat := func(p *float64) *float64 {
		if p == nil {
			return nil
		}
		v := *p
		return &v
	}
	out := in
	out.AltNames = append([]string(nil), in.AltNames...)
	out.SubtypeID, out.SystemID, out.GeologyID, out.OsmID = copyID(in.SubtypeID), copyID(in.SystemID), copyID(in.GeologyID), copyID(in.OsmID)
	out.Lat, out.Lon = copyFloat(in.Lat), copyFloat(in.Lon)
	out.AltitudeM, out.DepthM, out.HorizontalLengthM = copyInt(in.AltitudeM), copyInt(in.DepthM), copyInt(in.HorizontalLengthM)
	out.Access, out.Description, out.TechnicalSheet, out.OsmType = copyOf(in.Access), copyOf(in.Description), copyOf(in.TechnicalSheet), copyOf(in.OsmType)
	return out
}

// errInvalidBody is a field of a partial edit with a value of the wrong type.
var errInvalidBody = errors.New("invalid body")

// linkOsm (PUT /places/{id}/links/osm: not /places/{id}/osm, which the routes of the types would clash with) says which element of the OpenStreetMap mirror a place is ({osm_type, osm_id}), instead of the one
// it was; it answers with the place.
func (h *Handler) linkOsm(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		OsmType string `json:"osm_type"`
		OsmID   int64  `json:"osm_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "invalid_body", "malformed JSON body")
		return
	}
	p, err := h.service.LinkOsm(r.Context(), id, actorAccount(r.Context()), body.OsmType, body.OsmID)
	if err != nil {
		writeError(w, err, "could not link the place to the OpenStreetMap element")
		return
	}
	httpapi.NotifyAsync(h.notifier, fmt.Sprintf("🔗 %s ha vinculado el lugar «%s»%s con un elemento de OpenStreetMap (%s %d).",
		h.actorLogin(r.Context()), p.Name, inWhere(p.Where), body.OsmType, body.OsmID))
	h.writePlace(w, r, http.StatusOK, p)
}

// reviewOsm says that what changed in the OpenStreetMap element of a place has been looked at: what it is now
// is what the place has seen of it. It answers with the place.
func (h *Handler) reviewOsm(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	p, err := h.service.ReviewOsm(r.Context(), id)
	if err != nil {
		writeError(w, err, "could not mark the changes of the OpenStreetMap element as seen")
		return
	}
	h.writePlace(w, r, http.StatusOK, p)
}

// unlinkOsm takes away the link of a place to an element of the OpenStreetMap mirror.
func (h *Handler) unlinkOsm(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	p, err := h.service.UnlinkOsm(r.Context(), id, actorAccount(r.Context()))
	if err != nil {
		writeError(w, err, "could not unlink the place from OpenStreetMap")
		return
	}
	httpapi.NotifyAsync(h.notifier, fmt.Sprintf("🔗 %s ha desvinculado el lugar «%s»%s de OpenStreetMap.",
		h.actorLogin(r.Context()), p.Name, inWhere(p.Where)))
	h.writePlace(w, r, http.StatusOK, p)
}

func (h *Handler) delete(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	// Read before deleting, so the notice can still name it.
	p, getErr := h.service.GetPlace(r.Context(), id)
	if err := h.service.DeletePlace(r.Context(), id); err != nil {
		writeError(w, err, "could not delete the place")
		return
	}
	if getErr == nil {
		httpapi.NotifyAsync(h.notifier, fmt.Sprintf("🗑️ %s ha borrado el lugar «%s»%s.",
			h.actorLogin(r.Context()), p.Name, inWhere(p.Where)))
	}
	w.WriteHeader(http.StatusNoContent)
}

// ----- points -----

type pointBody struct {
	Kind      string   `json:"kind"`
	Name      *string  `json:"name"`
	Lat       *float64 `json:"lat"`
	Lon       *float64 `json:"lon"`
	AltitudeM *int     `json:"altitude_m"`
	Note      *string  `json:"note"`
}

func (b pointBody) input() PointInput { return PointInput(b) }

// pointLabel names a point in a notice: its name, or what kind of point it is.
func pointLabel(p Point) string {
	if p.Name != nil {
		return *p.Name
	}
	return string(p.Kind)
}

// pointFits says whether a point may be saved by whoever asks: the people who registered in the site have the
// size of a place limited (the number of its points and the length of their texts), as in a whole edit. It answers
// the error itself if it does not.
func (h *Handler) pointFits(w http.ResponseWriter, r *http.Request, adding bool, in PointInput) bool {
	if !isRegistered(r.Context()) {
		return true
	}
	err := CheckSize(Input{}, []PointInput{in})
	if p, ok := guardedPlace(r.Context()); err == nil && ok && adding && len(p.Points) >= MaxPoints {
		err = ErrTooManyPoints
	}
	if err != nil {
		writeError(w, err, "could not save the point")
		return false
	}
	return true
}

func (h *Handler) addPoint(w http.ResponseWriter, r *http.Request) {
	placeID, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body pointBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "invalid_body", "malformed JSON body")
		return
	}
	if !h.pointFits(w, r, true, body.input()) {
		return
	}
	pt, err := h.service.AddPoint(r.Context(), placeID, actorAccount(r.Context()), body.input())
	if err != nil {
		writeError(w, err, "could not add the point")
		return
	}
	if p, err := h.service.GetPlace(r.Context(), placeID); err == nil {
		httpapi.NotifyAsync(h.notifier, fmt.Sprintf("📍 %s ha añadido el punto «%s» (%s) al lugar «%s»%s.",
			h.actorLogin(r.Context()), pointLabel(pt), pt.Kind, p.Name, inWhere(p.Where)))
	}
	httpapi.WriteJSON(w, http.StatusCreated, pt)
}

func (h *Handler) updatePoint(w http.ResponseWriter, r *http.Request) {
	placeID, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	id, ok := pathID(w, r, "pointId")
	if !ok {
		return
	}
	var body pointBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "invalid_body", "malformed JSON body")
		return
	}
	if !h.pointFits(w, r, false, body.input()) {
		return
	}
	pt, err := h.service.UpdatePoint(r.Context(), placeID, id, actorAccount(r.Context()), body.input())
	if err != nil {
		writeError(w, err, "could not edit the point")
		return
	}
	if p, err := h.service.GetPlace(r.Context(), placeID); err == nil {
		httpapi.NotifyAsync(h.notifier, fmt.Sprintf("✏️ %s ha cambiado el punto «%s» (%s) del lugar «%s»%s.",
			h.actorLogin(r.Context()), pointLabel(pt), pt.Kind, p.Name, inWhere(p.Where)))
	}
	httpapi.WriteJSON(w, http.StatusOK, pt)
}

func (h *Handler) deletePoint(w http.ResponseWriter, r *http.Request) {
	placeID, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	id, ok := pathID(w, r, "pointId")
	if !ok {
		return
	}
	// Read before deleting, so the notice can still name it.
	pt, getErr := h.service.GetPoint(r.Context(), placeID, id)
	if err := h.service.DeletePoint(r.Context(), placeID, id, actorAccount(r.Context())); err != nil {
		writeError(w, err, "could not delete the point")
		return
	}
	if p, err := h.service.GetPlace(r.Context(), placeID); err == nil && getErr == nil {
		httpapi.NotifyAsync(h.notifier, fmt.Sprintf("🗑️ %s ha quitado el punto «%s» (%s) del lugar «%s»%s.",
			h.actorLogin(r.Context()), pointLabel(pt), pt.Kind, p.Name, inWhere(p.Where)))
	}
	w.WriteHeader(http.StatusNoContent)
}

// MaxRefIDs is how many places one request may ask the names of.
const MaxRefIDs = 200

// refs gives the names of the places with the ids in ?ids=1,2,3, by name, as the person that the assertion is
// about may know them: a place that is closed to them, or that is not there, is not in the answer.
func (h *Handler) refs(w http.ResponseWriter, r *http.Request) {
	var ids []int64
	if raw := strings.TrimSpace(r.URL.Query().Get("ids")); raw != "" {
		for _, part := range strings.Split(raw, ",") {
			id, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64)
			if err != nil || id <= 0 {
				httpapi.WriteError(w, http.StatusBadRequest, "invalid_id", "ids must be numbers, separated by commas")
				return
			}
			ids = append(ids, id)
		}
	}
	if len(ids) > MaxRefIDs {
		httpapi.WriteError(w, http.StatusBadRequest, "too_many_ids", "at most 200 places at a time")
		return
	}
	list, err := h.service.PlaceRefs(r.Context(), auth.ViewerFromContext(r.Context()), ids)
	if err != nil {
		writeError(w, err, "could not name the places")
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, list)
}

// knownPlace answers the id of the place of the path if the person that the assertion is about may know it
// exists, and 404 otherwise.
func (h *Handler) knownPlace(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return 0, false
	}
	p, err := h.service.GetPlace(r.Context(), id)
	if err != nil {
		writeError(w, err, "could not read the place")
		return 0, false
	}
	if _, ok := p.ViewedBy(auth.ViewerFromContext(r.Context()), time.Now()); !ok {
		writeError(w, ErrNotFound, "could not read the place")
		return 0, false
	}
	return id, true
}

// addReference says that the client the assertion comes from uses the place in the way that the key says (an
// activity that goes there, for the intranet). It is idempotent, and the place is then not deleted.
func (h *Handler) addReference(w http.ResponseWriter, r *http.Request) {
	id, ok := h.knownPlace(w, r)
	if !ok {
		return
	}
	issuer := auth.ViewerFromContext(r.Context()).Issuer
	if err := h.service.AddReference(r.Context(), id, issuer, r.PathValue("key")); err != nil {
		writeError(w, err, "could not make the reference")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// removeReference says that the client no longer uses the place in that way; one that was not there is no error.
func (h *Handler) removeReference(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	issuer := auth.ViewerFromContext(r.Context()).Issuer
	if err := h.service.RemoveReference(r.Context(), id, issuer, r.PathValue("key")); err != nil {
		writeError(w, err, "could not remove the reference")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
