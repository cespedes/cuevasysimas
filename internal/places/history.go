package places

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"unicode/utf8"
)

// Change is one thing that a revision changed in a place, with what it was and what it is, as text for a
// person to read. A long text (the description, the sheet, how to get there) says only that it changed and
// shows the start of both.
type Change struct {
	// Field is the part that changed: name, alt_names, type, subtype, state, zone, coordinates, altitude,
	// depth, length, geology, access, description, sheet, points, visibility, grants, system or osm.
	Field    string
	Old, New string
	// Long is set for the texts, which the page shows apart.
	Long bool
}

// HistoryEntry is a revision with what it changed with respect to the one before it.
type HistoryEntry struct {
	Revision
	Changes []Change
}

// Names turns the ids in a snapshot into what they are called.
type Names struct {
	Types, Subtypes, Geologies, Areas map[int64]string
}

func (n Names) of(m map[int64]string, id *int64) string {
	if id == nil {
		return ""
	}
	if name, ok := m[*id]; ok {
		return name
	}
	return fmt.Sprintf("#%d", *id)
}

func text(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func number(n *int, unit string) string {
	if n == nil {
		return ""
	}
	return fmt.Sprintf("%d %s", *n, unit)
}

func coordinates(lat, lon float64) string { return fmt.Sprintf("%.5f, %.5f", lat, lon) }

func pointLine(p SnapshotPoint) string {
	line := string(p.Kind)
	if p.Name != nil && *p.Name != "" {
		line += " «" + *p.Name + "»"
	}
	return line + " " + coordinates(p.Lat, p.Lon)
}

func grantsText(grants []Grant) string {
	lines := make([]string, len(grants))
	for i, g := range grants {
		lines[i] = g.Principal + ": " + string(g.Level)
	}
	return strings.Join(lines, "\n")
}

func visibilityText(v Visibility) string {
	audience := func(a Audience) string {
		switch a {
		case AudiencePublic:
			return "todos"
		case AudienceRegistered:
			return "registrados"
		}
		return "privado"
	}
	s := fmt.Sprintf("lugar: %s, localización: %s, contenido: %s, edita: %s", audience(v.Place), audience(v.Location), audience(v.Content), audience(v.Edit))
	if v.Protected {
		s += ", protegido"
	}
	return s
}

// Diff is what changed from one state of a place to the next, in the order of the page.
func Diff(from, to Snapshot, n Names) []Change {
	var changes []Change
	add := func(field, old, new string) {
		if old != new {
			changes = append(changes, Change{Field: field, Old: old, New: new})
		}
	}
	long := func(field string, old, new *string) {
		if text(old) != text(new) {
			changes = append(changes, Change{Field: field, Old: text(old), New: text(new), Long: true})
		}
	}
	add("name", from.Name, to.Name)
	add("alt_names", strings.Join(from.AltNames, "; "), strings.Join(to.AltNames, "; "))
	if from.TypeID != to.TypeID {
		add("type", n.of(n.Types, &from.TypeID), n.of(n.Types, &to.TypeID))
	}
	add("subtype", n.of(n.Subtypes, from.SubtypeID), n.of(n.Subtypes, to.SubtypeID))
	add("state", text(from.State), text(to.State))
	if from.AreaID != to.AreaID {
		add("zone", n.of(n.Areas, &from.AreaID), n.of(n.Areas, &to.AreaID))
	}
	if from.Lat != to.Lat || from.Lon != to.Lon {
		add("coordinates", coordinates(from.Lat, from.Lon), coordinates(to.Lat, to.Lon))
	}
	add("altitude", number(from.AltitudeM, "m"), number(to.AltitudeM, "m"))
	add("depth", number(from.DepthM, "m"), number(to.DepthM, "m"))
	add("length", number(from.HorizontalLengthM, "m"), number(to.HorizontalLengthM, "m"))
	add("geology", n.of(n.Geologies, from.GeologyID), n.of(n.Geologies, to.GeologyID))
	long("access", from.Access, to.Access)
	long("description", from.Description, to.Description)
	long("sheet", from.TechnicalSheet, to.TechnicalSheet)
	if !reflect.DeepEqual(from.Points, to.Points) {
		lines := func(ps []SnapshotPoint) string {
			out := make([]string, len(ps))
			for i, p := range ps {
				out[i] = pointLine(p)
			}
			return strings.Join(out, "\n")
		}
		changes = append(changes, Change{Field: "points", Old: lines(from.Points), New: lines(to.Points)})
	}
	if from.Visibility != to.Visibility {
		add("visibility", visibilityText(from.Visibility), visibilityText(to.Visibility))
	}
	if from.Grants != nil && to.Grants != nil && !reflect.DeepEqual(*from.Grants, *to.Grants) {
		add("grants", grantsText(*from.Grants), grantsText(*to.Grants))
	}
	if !reflect.DeepEqual(from.SystemID, to.SystemID) {
		add("system", fmt.Sprint(from.SystemID != nil), fmt.Sprint(to.SystemID != nil))
	}
	if !reflect.DeepEqual(from.OsmType, to.OsmType) || !reflect.DeepEqual(from.OsmID, to.OsmID) {
		add("osm", fmt.Sprint(from.OsmID != nil), fmt.Sprint(to.OsmID != nil))
	}
	return changes
}

// Preview is the start of a long text, for the page to show.
func Preview(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	return string([]rune(s)[:max]) + "…"
}

// History is the latest revisions of a place, the newest first, each with what it changed.
func (s *Service) History(ctx context.Context, id int64, limit int) ([]HistoryEntry, error) {
	if _, err := s.repo.GetPlace(ctx, id); err != nil {
		return nil, err
	}
	revs, err := s.repo.ListRevisions(ctx, id, limit+1)
	if err != nil {
		return nil, err
	}
	areaIDs := make([]int64, 0, len(revs))
	for _, rev := range revs {
		areaIDs = append(areaIDs, rev.Snapshot.AreaID)
	}
	n, err := s.names(ctx, areaIDs)
	if err != nil {
		return nil, err
	}
	entries := make([]HistoryEntry, 0, min(len(revs), limit))
	for i, rev := range revs {
		if i == limit {
			break // The one before the last shown is only there to tell what the last changed.
		}
		entry := HistoryEntry{Revision: rev}
		if i+1 < len(revs) {
			entry.Changes = Diff(revs[i+1].Snapshot, rev.Snapshot, n)
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

// Revision is one revision of a place.
func (s *Service) Revision(ctx context.Context, id int64, number int) (Revision, error) {
	return s.repo.GetRevision(ctx, id, number)
}

func (s *Service) names(ctx context.Context, areaIDs []int64) (Names, error) {
	n := Names{Types: map[int64]string{}, Subtypes: map[int64]string{}, Geologies: map[int64]string{}, Areas: map[int64]string{}}
	types, err := s.repo.ListTypes(ctx)
	if err != nil {
		return n, err
	}
	for _, t := range types {
		n.Types[t.ID] = t.Name
	}
	subtypes, err := s.repo.ListSubtypes(ctx)
	if err != nil {
		return n, err
	}
	for _, t := range subtypes {
		n.Subtypes[t.ID] = t.Name
	}
	geologies, err := s.repo.ListGeologies(ctx)
	if err != nil {
		return n, err
	}
	for _, g := range geologies {
		n.Geologies[g.ID] = g.Name
	}
	rows, err := s.repo.pool.Query(ctx, `SELECT id, name FROM catalogue.areas WHERE id = ANY($1)`, areaIDs)
	if err != nil {
		return n, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return n, err
		}
		n.Areas[id] = name
	}
	return n, rows.Err()
}
