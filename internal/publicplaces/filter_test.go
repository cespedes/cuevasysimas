package publicplaces_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/cespedes/cuevasysimas/internal/publicplaces"
)

func item(id int64, name, where string, zones []int64, lat, lon float64) publicplaces.ListItem {
	it := publicplaces.ListItem{ID: id, Name: name, Type: "Cavidad", Where: where, ZoneIDs: zones, AltNames: []string{}}
	if lat != 0 || lon != 0 {
		it.Coordinates = &publicplaces.Coordinates{Lat: lat, Lon: lon}
	}
	return it
}

func ids(items []publicplaces.ListItem) []int64 {
	out := []int64{}
	for _, it := range items {
		out = append(out, it.ID)
	}
	return out
}

func equal(a, b []int64) bool {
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

func TestFilterByWordsZoneAndBox(t *testing.T) {
	list := []publicplaces.ListItem{
		item(1, "Cueva del Reguerillo", "Patones, Madrid, España", []int64{1, 10, 100}, 40.85, -3.45),
		item(2, "Sima de Ágreda", "Ágreda, Soria, España", []int64{1, 11, 101}, 41.8, -1.9),
		item(3, "Grotte du Ours", "Savoie, Francia", []int64{2, 20}, 45.5, 6.0),
		item(4, "Cueva sin localización", "Madrid, España", []int64{1, 10}, 0, 0), // location withheld
		item(5, "Cueva en el antimeridiano", "Taveuni, Fiyi", []int64{3}, -16.8, 179.9),
	}
	cases := []struct {
		name   string
		filter publicplaces.Filter
		want   []int64
	}{
		{"nothing", publicplaces.Filter{}, []int64{1, 2, 3, 4, 5}},
		{"words ignore case and accents", publicplaces.Filter{Query: "AGREDA"}, []int64{2}},
		{"all the words", publicplaces.Filter{Query: "cueva madrid"}, []int64{1, 4}},
		{"the zone name is searched", publicplaces.Filter{Query: "francia"}, []int64{3}},
		{"a zone at any level", publicplaces.Filter{Zone: 1}, []int64{1, 2, 4}},
		{"a deeper zone", publicplaces.Filter{Zone: 10}, []int64{1, 4}},
		{"zone and words", publicplaces.Filter{Zone: 1, Query: "sima"}, []int64{2}},
		{"a box leaves out what has no coordinate", publicplaces.Filter{BBox: &publicplaces.BBox{West: -5, South: 39, East: 0, North: 43}}, []int64{1, 2}},
		{"a box over the antimeridian", publicplaces.Filter{BBox: &publicplaces.BBox{West: 170, South: -20, East: -170, North: -10}}, []int64{5}},
		{"all three", publicplaces.Filter{Query: "cueva", Zone: 1, BBox: &publicplaces.BBox{West: -4, South: 40, East: -3, North: 41}}, []int64{1}},
		{"a zone nobody is in", publicplaces.Filter{Zone: 999}, []int64{}},
	}
	for _, c := range cases {
		if got := ids(c.filter.Apply(list)); !equal(got, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestParseBBox(t *testing.T) {
	if b, err := publicplaces.ParseBBox("-4.5, 40,-3.5,41"); err != nil || b.West != -4.5 || b.North != 41 {
		t.Errorf("a good box: %v %v", b, err)
	}
	for _, bad := range []string{"", "1,2,3", "1,2,3,4,5", "a,b,c,d", "0,10,5,5", "0,-91,5,5", "0,0,5,91", "-181,0,5,5", "NaN,0,5,5"} {
		if _, err := publicplaces.ParseBBox(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

// The routes use the same filter, and say what is wrong with one that is not.
func TestListFilters(t *testing.T) {
	e := newEnv(t)
	e.place("Cueva abierta", vis(public, public, public))
	e.place("Cueva sin ubicación", vis(public, club, club))
	h := e.handler(0)
	names := func(path string) []string {
		rec := get(h, path, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body.String())
		}
		var list []struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for _, p := range list {
			out = append(out, p.Name)
		}
		return out
	}
	if got := names("/api/v1/public/places?q=abierta"); len(got) != 1 || got[0] != "Cueva abierta" {
		t.Errorf("q: %v", got)
	}
	if got := names("/api/v1/public/places?q=valdemanco"); len(got) != 2 {
		t.Errorf("the zone is searched: %v", got)
	}
	// The box of the places (40.85, -3.65): the one whose location is closed is not in it.
	if got := names("/api/v1/public/places?bbox=-4,40,-3,41"); len(got) != 1 || got[0] != "Cueva abierta" {
		t.Errorf("bbox: %v", got)
	}
	if got := names("/api/v1/public/places?bbox=10,10,11,11"); len(got) != 0 {
		t.Errorf("an empty box: %v", got)
	}
	for _, bad := range []string{"bbox=1,2,3", "zone=x", "zone=-1"} {
		rec := get(h, "/api/v1/public/places?"+bad, "")
		if rec.Code != http.StatusBadRequest || !contains(rec.Body.String(), "invalid_filter") {
			t.Errorf("%s: %d %s", bad, rec.Code, rec.Body.String())
		}
	}
}

func contains(s, sub string) bool { return strings.Contains(s, sub) }
