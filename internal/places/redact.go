package places

import (
	"time"

	"github.com/cespedes/cuevasysimas/internal/access"
)

// What a viewer may know of a place is decided here, from the visibility of the place, and nowhere
// else. A place the viewer may not see at all (its level `place` is closed to them) is not there for
// them: the functions answer ok=false and the caller treats it as it would a place that does not exist
// (404, left out of a list, not counted). Of a place they may see, each part they may not is left out
// of what they are given (empty or zero) and named in Withheld. For a member of the club nothing is
// ever left out.

// withheld are the parts of a place with this visibility that the viewer may not see; ok is whether
// they may see the place at all.
func (it ListItem) withheld(viewer access.Viewer, now time.Time) (parts []access.Part, ok bool) {
	rules := it.Rules()
	if !rules.Allows(viewer, now, access.ActionSee, access.PartPlace) {
		return nil, false
	}
	for _, part := range access.Parts {
		if !rules.Allows(viewer, now, access.ActionSee, part) {
			parts = append(parts, part)
		}
	}
	return parts, true
}

func hides(parts []access.Part, part access.Part) bool {
	for _, p := range parts {
		if p == part {
			return true
		}
	}
	return false
}

// redact leaves out of the listing's data what is withheld.
func (it *ListItem) redact(parts []access.Part) {
	it.Withheld = parts
	if hides(parts, access.PartCoordinates) {
		// The element of OpenStreetMap a place is gives its coordinates away, and so does knowing it moved.
		it.Lat, it.Lon, it.AltitudeM, it.OsmChanged = 0, 0, nil, false
	}
	if hides(parts, access.PartMeasures) {
		it.DepthM, it.HorizontalLengthM, it.GeologyID, it.Geology = nil, nil, nil, nil
	}
}

// ViewedBy is the listing's data of the place as the viewer may see it, and whether they may know it
// exists.
func (it ListItem) ViewedBy(viewer access.Viewer, now time.Time) (ListItem, bool) {
	parts, ok := it.withheld(viewer, now)
	if !ok {
		return ListItem{}, false
	}
	it.redact(parts)
	return it, true
}

// VisibleTo is the places of a list that the viewer may know exist, each as they may see it.
func VisibleTo(list []ListItem, viewer access.Viewer, now time.Time) []ListItem {
	out := make([]ListItem, 0, len(list))
	for _, it := range list {
		if seen, ok := it.ViewedBy(viewer, now); ok {
			out = append(out, seen)
		}
	}
	return out
}

// ViewedBy is the place as the viewer may see it, and whether they may know it exists.
func (p Place) ViewedBy(viewer access.Viewer, now time.Time) (Place, bool) {
	parts, ok := p.ListItem.withheld(viewer, now)
	if !ok {
		return Place{}, false
	}
	p.ListItem.redact(parts)
	if hides(parts, access.PartCoordinates) {
		p.OsmType, p.OsmID, p.OsmChanges = nil, nil, nil
	}
	if hides(parts, access.PartPoints) {
		p.Points = []Point{}
	}
	if hides(parts, access.PartAccess) {
		p.Access = nil
	}
	if hides(parts, access.PartSheet) {
		p.Description, p.TechnicalSheet = nil, nil
	}
	if hides(parts, access.PartFiles) {
		p.FileCount = 0
	}
	if hides(parts, access.PartAuthors) {
		p.CreatedBy, p.CreatedAt = "", time.Time{}
		p.UpdatedBy, p.UpdatedAt = "", time.Time{}
	}
	// Who the place is granted to is for whoever manages it.
	if !p.ListItem.CanManage(viewer, now) {
		p.Grants = nil
	}
	return p, true
}

// ViewedBy is the cavity of a system as the viewer may see it, and whether they may know it exists.
func (p SystemPlace) ViewedBy(viewer access.Viewer, now time.Time) (SystemPlace, bool) {
	parts, ok := p.ListItem.withheld(viewer, now)
	if !ok {
		return SystemPlace{}, false
	}
	p.ListItem.redact(parts)
	if hides(parts, access.PartPoints) {
		p.Points = []Point{}
	}
	if hides(parts, access.PartAccess) {
		p.Access = nil
	}
	if hides(parts, access.PartSheet) {
		p.Description, p.TechnicalSheet = nil, nil
	}
	if hides(parts, access.PartFiles) {
		p.Files = []File{}
	}
	return p, true
}

// ViewedBy is the system as the viewer may see it, and whether they may know it exists. It has the
// cavities they may see, each as they may see it: a system links caves, so showing one that is closed
// would say where another is. A system none of whose cavities they see is not there for them. What
// belongs to the system itself (its description and files) follows the most closed of its cavities:
// they get it only if they see the content of every one, and who wrote it only if they see who wrote
// every one. The moderators see every system whole, and a system with no cavities is there for anybody
// who is vouched for, though who made it is for the people of the trusted issuers.
func (s System) ViewedBy(viewer access.Viewer, now time.Time) (System, bool) {
	if viewer.Moderator(now) {
		return s, true
	}
	anonymous := viewer.KindAt(now) == access.KindAnonymous
	if len(s.Places) == 0 {
		if anonymous {
			return System{}, false
		}
		if !viewer.Trusted {
			s.CreatedBy, s.CreatedAt = "", time.Time{}
			s.UpdatedBy, s.UpdatedAt = "", time.Time{}
		}
		return s, true
	}
	seen := make([]SystemPlace, 0, len(s.Places))
	allContent, allAuthors := true, true
	for _, p := range s.Places {
		v, ok := p.ViewedBy(viewer, now)
		if !ok {
			allContent, allAuthors = false, false
			continue
		}
		if hides(v.Withheld, access.PartSheet) || hides(v.Withheld, access.PartFiles) {
			allContent = false
		}
		if hides(v.Withheld, access.PartAuthors) {
			allAuthors = false
		}
		seen = append(seen, v)
	}
	if len(seen) == 0 {
		return System{}, false
	}
	s.Places = seen
	if !allContent {
		s.Description, s.FileCount = nil, 0
	}
	if !allAuthors || anonymous {
		s.CreatedBy, s.CreatedAt = "", time.Time{}
		s.UpdatedBy, s.UpdatedAt = "", time.Time{}
	}
	return s, true
}

// ContentOpenTo says whether the viewer sees the content of the system itself (its description and its
// files): that of every one of its cavities, or none to hide if it has none.
func (s System) ContentOpenTo(viewer access.Viewer, now time.Time) bool {
	if viewer.Moderator(now) {
		return true
	}
	if viewer.KindAt(now) == access.KindAnonymous {
		return false
	}
	for _, p := range s.Places {
		v, ok := p.ViewedBy(viewer, now)
		if !ok || hides(v.Withheld, access.PartSheet) || hides(v.Withheld, access.PartFiles) {
			return false
		}
	}
	return true
}

// CanEdit says whether the viewer may change the system (its name, description, files and cavities): the
// moderators may, and so may whoever may edit every one of its cavities, any person vouched for if it has
// none. The system gathers cavities that may belong to different organizations, so nobody takes one of
// them in their hands by editing a system.
func (s System) CanEdit(viewer access.Viewer, now time.Time) bool {
	if viewer.Moderator(now) {
		return true
	}
	if viewer.KindAt(now) == access.KindAnonymous {
		return false
	}
	for _, p := range s.Places {
		if !p.ListItem.CanEdit(viewer, now, access.PartPlace) {
			return false
		}
	}
	return true
}

// SystemListVisibleTo is the systems of a list that the viewer may know exist, with only the cavities they
// may know exist (`places` are all of the catalogue's, to say which those are). A system with no cavities
// is there for anybody vouched for.
func SystemListVisibleTo(list []SystemListItem, places []ListItem, viewer access.Viewer, now time.Time) []SystemListItem {
	if viewer.Moderator(now) {
		return list
	}
	visible := map[int64]bool{}
	for _, it := range places {
		if _, ok := it.ViewedBy(viewer, now); ok {
			visible[it.ID] = true
		}
	}
	out := make([]SystemListItem, 0, len(list))
	for _, s := range list {
		if len(s.Places) == 0 {
			if viewer.KindAt(now) != access.KindAnonymous {
				out = append(out, s)
			}
			continue
		}
		refs := make([]SystemPlaceRef, 0, len(s.Places))
		for _, ref := range s.Places {
			if visible[ref.ID] {
				refs = append(refs, ref)
			}
		}
		if len(refs) > 0 {
			s.Places = refs
			out = append(out, s)
		}
	}
	return out
}
