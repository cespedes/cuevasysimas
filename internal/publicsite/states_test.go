package publicsite

import (
	"regexp"
	"slices"
	"testing"

	"github.com/cespedes/cuevasysimas/internal/places"
)

// jsObject reads the pairs of an object of strings that a shared script exports (`export const NAME = { key:
// 'value', ... };`).
func jsObject(t *testing.T, script, name string) map[string]string {
	t.Helper()
	block := regexp.MustCompile(`(?s)export const ` + name + ` = \{(.*?)\};`).FindStringSubmatch(script)
	if block == nil {
		t.Fatalf("map-base.js has no %s", name)
	}
	pairs := map[string]string{}
	for _, m := range regexp.MustCompile(`(\w+):\s*'([^']*)'`).FindAllStringSubmatch(block[1], -1) {
		pairs[m[1]] = m[2]
	}
	return pairs
}

// The states of a place are named in the pages (Go) and in the maps (the shared script): the names have to be
// the same, and every state that a place may have has to be in both, with a colour, or a map would show a state
// that a page does not know, or the other way round.
func TestTheStatesAreTheSameInThePagesAndInTheMaps(t *testing.T) {
	data, err := files.ReadFile("static/js/shared/map-base.js")
	if err != nil {
		t.Fatal(err)
	}
	labels := jsObject(t, string(data), "STATE_LABELS")
	colours := jsObject(t, string(data), "STATE_COLORS")

	states := []places.State{places.StateOpen, places.StatePermitRequired, places.StateTourist, places.StateClosed}
	var inGo []string
	for _, s := range states {
		inGo = append(inGo, string(s))
		if got := stateLabel(s); got == "" || got != labels[string(s)] {
			t.Errorf("%s is %q in the pages and %q in the maps", s, got, labels[string(s)])
		}
		if stateHelp(s) == "" {
			t.Errorf("%s has no help text", s)
		}
		if colours[string(s)] == "" {
			t.Errorf("%s has no colour in the maps", s)
		}
	}
	for _, in := range []map[string]string{labels, colours} {
		var keys []string
		for k := range in {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		want := slices.Clone(inGo)
		slices.Sort(want)
		if !slices.Equal(keys, want) {
			t.Errorf("the maps know the states %v, the pages %v", keys, want)
		}
	}
	if stateLabel("nothing") != "" || stateHelp("nothing") != "" {
		t.Error("a state that does not exist has no name")
	}
}

// The kinds of the other points of a place are named in the pages (Go, the form and the table of a place) and
// in the maps (the shared script): the same kinds with the same names.
func TestTheKindsOfPointsAreTheSameInThePagesAndInTheMaps(t *testing.T) {
	data, err := files.ReadFile("static/js/shared/map-places.js")
	if err != nil {
		t.Fatal(err)
	}
	labels := jsObject(t, string(data), "POINT_KIND_LABELS")
	if len(labels) != len(pointKinds) {
		t.Errorf("the maps know the kinds %v, the pages %v", labels, pointKinds)
	}
	for _, k := range pointKinds {
		if labels[k.Value] != k.Label || pointKindLabel(k.Value) != k.Label {
			t.Errorf("%s is %q in the pages and %q in the maps", k.Value, k.Label, labels[k.Value])
		}
	}
	if pointKindLabel("nothing") != "nothing" {
		t.Error("a kind that is not known is said as it is")
	}
}
