package places_test

import (
	"testing"

	"github.com/cespedes/cuevasysimas/internal/access"
	"github.com/cespedes/cuevasysimas/internal/places"
)

const (
	cl, reg, pub = places.AudienceClub, places.AudienceRegistered, places.AudiencePublic
)

func open(place, location, content, edit places.Audience) places.Visibility {
	return places.Visibility{Place: place, Location: location, Content: content, Edit: edit}
}

func TestOpenVisibilityValidate(t *testing.T) {
	cases := []struct {
		name string
		v    places.Visibility
		want error
	}{
		{"the default of a place made in the site", places.OpenVisibility, nil},
		{"open to the registered only", open(reg, reg, reg, reg), nil},
		{"the place for anybody and the rest for the registered", open(pub, reg, reg, cl), nil},
		{"edit left out is the club", places.Visibility{Place: pub, Location: pub, Content: pub}, nil},
		{"location more open than a place for the registered", open(reg, pub, cl, cl), places.ErrVisibilityTooOpen},
		{"content more open than the place", open(cl, cl, reg, cl), places.ErrVisibilityTooOpen},
		{"edited by the registered a place that only the club sees", open(cl, cl, cl, reg), places.ErrVisibilityTooOpen},
		{"nobody edits it but the club, nothing is wrong", open(pub, pub, pub, cl), nil},
		{"anybody cannot edit", open(pub, pub, pub, pub), places.ErrInvalidVisibility},
		{"an editor that is not an audience", open(pub, pub, pub, "everyone"), places.ErrInvalidVisibility},
		{"protected for the registered", places.Visibility{Place: reg, Location: cl, Content: cl, Edit: cl, Protected: true}, places.ErrPlaceProtected},
		{"protected and edited by the registered", places.Visibility{Place: cl, Location: cl, Content: cl, Edit: reg, Protected: true}, places.ErrPlaceProtected},
		{"protected and closed", places.Visibility{Place: cl, Location: cl, Content: cl, Edit: cl, Protected: true}, nil},
	}
	for _, c := range cases {
		if got := c.v.Validate(); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// What every viewer may see and change of each part, written out by hand: the club does everything; the
// registered see the levels that are registered or public and change a part, but not who made the place, if
// the place is open to editing and they can see that part; anybody else sees the public levels and changes
// nothing.
func TestOpenRulesCrossedWithEveryViewerAndPart(t *testing.T) {
	level := map[access.Part]string{
		access.PartPlace: "place", access.PartMeasures: "place",
		access.PartCoordinates: "location", access.PartPoints: "location", access.PartAccess: "location",
		access.PartSheet: "content", access.PartFiles: "content",
		access.PartAuthors: "never",
	}
	audiences := []places.Audience{cl, reg, pub}
	for _, place := range audiences {
		for _, location := range audiences {
			for _, content := range audiences {
				for _, edit := range []places.Audience{cl, reg} {
					v := open(place, location, content, edit)
					if v.Validate() != nil {
						continue
					}
					at := map[string]places.Audience{"place": place, "location": location, "content": content}
					for _, who := range viewers {
						for _, part := range access.Parts {
							sees := who.club
							editor := who.club
							if !who.club && level[part] != "never" {
								switch who.name {
								case "registered":
									sees = at[level[part]] != cl
									editor = edit == reg && sees
								case "anonymous", "another group", "expired club member":
									sees = at[level[part]] == pub
								}
							}
							// Somebody in a group that is not the club is a registered person too.
							if who.name == "another group" && level[part] != "never" {
								sees = at[level[part]] != cl
								editor = edit == reg && sees
							}
							if got := v.CanSee(who.v, now, part); got != sees {
								t.Errorf("%+v, %s, %s: sees %v, want %v", v, who.name, part, got, sees)
							}
							if got := v.CanEdit(who.v, now, part); got != editor {
								t.Errorf("%+v, %s, %s: edits %v, want %v", v, who.name, part, got, editor)
							}
						}
					}
				}
			}
		}
	}
}
