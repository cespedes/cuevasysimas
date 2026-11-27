package publicplaces

import (
	"errors"
	"strconv"
	"strings"

	"github.com/cespedes/cuevasysimas/internal/areas"
)

// Filter narrows a list of places: by words (name, other names, zone and what it is, ignoring case and
// accents), by one of the zones it is in, and by the part of the map that is in view. The pages of the
// site and the routes of the API use the same one, so that a search says the same in both.
type Filter struct {
	// Query is the words, all of which have to be found.
	Query string
	// Zone is the id of a zone the place has to be in (at any level: a country, a province…); 0, any.
	Zone int64
	// BBox is the box the main coordinate has to be in; nil, anywhere. A place whose location the viewer
	// may not see has no coordinate, so a box never finds it.
	BBox *BBox
}

// BBox is a box of the map in degrees. West may be greater than East when the box crosses the
// antimeridian.
type BBox struct{ West, South, East, North float64 }

// ErrBadBBox is a box that is not four numbers in range.
var ErrBadBBox = errors.New("bbox must be west,south,east,north in degrees")

// ParseBBox reads "west,south,east,north".
func ParseBBox(s string) (*BBox, error) {
	parts := strings.Split(s, ",")
	if len(parts) != 4 {
		return nil, ErrBadBBox
	}
	var v [4]float64
	for i, p := range parts {
		f, err := strconv.ParseFloat(strings.TrimSpace(p), 64)
		if err != nil || f != f || f > 1e6 || f < -1e6 {
			return nil, ErrBadBBox
		}
		v[i] = f
	}
	b := &BBox{West: v[0], South: v[1], East: v[2], North: v[3]}
	if b.South < -90 || b.North > 90 || b.South > b.North || b.West < -180 || b.West > 180 || b.East < -180 || b.East > 180 {
		return nil, ErrBadBBox
	}
	return b, nil
}

func (b BBox) contains(lat, lon float64) bool {
	if lat < b.South || lat > b.North {
		return false
	}
	if b.West <= b.East {
		return lon >= b.West && lon <= b.East
	}
	return lon >= b.West || lon <= b.East // across the antimeridian
}

// Empty says whether the filter lets everything through.
func (f Filter) Empty() bool {
	return strings.TrimSpace(f.Query) == "" && f.Zone == 0 && f.BBox == nil
}

// Apply is the places of the list that pass the filter, in the same order.
func (f Filter) Apply(items []ListItem) []ListItem {
	if f.Empty() {
		return items
	}
	terms := strings.Fields(areas.Normalize(f.Query))
	out := make([]ListItem, 0, len(items))
	for _, it := range items {
		if f.Zone != 0 && !hasZone(it.ZoneIDs, f.Zone) {
			continue
		}
		if f.BBox != nil && (it.Coordinates == nil || !f.BBox.contains(it.Coordinates.Lat, it.Coordinates.Lon)) {
			continue
		}
		if len(terms) > 0 && !matches(it, terms) {
			continue
		}
		out = append(out, it)
	}
	return out
}

func hasZone(ids []int64, zone int64) bool {
	for _, id := range ids {
		if id == zone {
			return true
		}
	}
	return false
}

func matches(it ListItem, terms []string) bool {
	kind := it.Type
	if it.Subtype != nil && *it.Subtype != "" {
		kind = *it.Subtype
	}
	haystack := areas.Normalize(it.Name + " " + strings.Join(it.AltNames, " ") + " " + it.Where + " " + kind)
	for _, term := range terms {
		if !strings.Contains(haystack, term) {
			return false
		}
	}
	return true
}
