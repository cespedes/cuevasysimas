package places

import (
	"github.com/cespedes/cuevasysimas/internal/areas"
	"net/http"
	"time"

	"github.com/cespedes/cuevasysimas/internal/access"
	"github.com/cespedes/cuevasysimas/internal/auth"
	"github.com/cespedes/cuevasysimas/internal/httpapi"
)

// me (GET /me) is who is asking and what they may do with the catalogue, for an application to show what
// it offers: the name they are shown by, whether they are a member of an organization (a group of an issuer) or
// registered in the site, and, for the latter, the limits of what they may do.
func (h *Handler) me(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		httpapi.WriteError(w, http.StatusUnauthorized, "unauthorized", "invalid or expired token")
		return
	}
	viewer := auth.ViewerOf(user)
	now := time.Now()
	kind := viewer.KindAt(now)
	answer := map[string]any{
		"name":      user.Name,
		"issuer":    user.Issuer,
		"kind":      string(kind),
		"groups":    nonNil(user.Groups),
		"roles":     nonNil(user.Roles),
		"moderator": viewer.Moderator(now),
		"can": map[string]bool{
			"create_places":         true,
			"manage_reference_data": (kind == access.KindMember && user.IsAdmin()) || viewer.Moderator(now),
			"moderate":              viewer.Moderator(now),
			"manage_systems":        true,
			"manage_osm":            true,
			// Anybody adds a zone below another, except in Spain, whose zones are loaded, and except a country.
			"add_zones_anywhere": user.IsAdmin(),
		},
	}
	if kind == access.KindRegistered {
		answer["limits"] = map[string]int{
			"changes_per_hour": MaxEditsPerHour, "places_per_day": MaxCreationsPerDay,
			"reports_per_day": MaxReportsPerDay, "files_per_day": MaxUploadsPerDay,
			"points_per_place": MaxPoints, "zones_per_day": areas.MaxZonesPerDay,
		}
	}
	httpapi.WriteJSON(w, http.StatusOK, answer)
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
