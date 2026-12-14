package places_test

import (
	"slices"
	"testing"

	"github.com/cespedes/cuevasysimas/internal/access"
	"github.com/cespedes/cuevasysimas/internal/places"
	"github.com/cespedes/cuevasysimas/internal/testutil"
)

const (
	pri, reg, pub = places.AudiencePrivate, places.AudienceRegistered, places.AudiencePublic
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
		{"the place for anybody and the rest for the registered", open(pub, reg, reg, pri), nil},
		{"edit left out is nobody besides those granted", places.Visibility{Place: pub, Location: pub, Content: pub}, nil},
		{"location more open than a place for the registered", open(reg, pub, pri, pri), places.ErrVisibilityTooOpen},
		{"content more open than the place", open(pri, pri, reg, pri), places.ErrVisibilityTooOpen},
		{"edited by the registered a place that only the granted see", open(pri, pri, pri, reg), places.ErrVisibilityTooOpen},
		{"only those granted edit it, nothing is wrong", open(pub, pub, pub, pri), nil},
		{"anybody cannot edit", open(pub, pub, pub, pub), places.ErrInvalidVisibility},
		{"an editor that is not an audience", open(pub, pub, pub, "everyone"), places.ErrInvalidVisibility},
		{"protected for the registered", places.Visibility{Place: reg, Location: pri, Content: pri, Edit: pri, Protected: true}, places.ErrPlaceProtected},
		{"protected and edited by the registered", places.Visibility{Place: pri, Location: pri, Content: pri, Edit: reg, Protected: true}, places.ErrPlaceProtected},
		{"protected and private", places.Visibility{Place: pri, Location: pri, Content: pri, Edit: pri, Protected: true}, nil},
	}
	for _, c := range cases {
		if got := c.v.Validate(); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestGrantsAreValidated(t *testing.T) {
	good := []places.Grant{
		{Principal: "group:katiuskas-intranet/katiuskas", Level: places.GrantEdit},
		{Principal: "role:katiuskas-intranet/board", Level: places.GrantManage},
		{Principal: "org:other", Level: places.GrantSee},
		{Principal: "person:other:0b9d-4222", Level: places.GrantEdit},
	}
	if err := places.ValidateGrants(good); err != nil {
		t.Errorf("good grants: %v", err)
	}
	if err := places.ValidateGrants(nil); err != nil {
		t.Errorf("no grants: %v", err)
	}
	for name, bad := range map[string][]places.Grant{
		"a principal that is not one": {{Principal: "katiuskas", Level: places.GrantSee}},
		"an empty principal":          {{Principal: "", Level: places.GrantSee}},
		"a level that is not one":     {{Principal: "org:other", Level: "own"}},
		"no level":                    {{Principal: "org:other"}},
	} {
		if err := places.ValidateGrants(bad); err != places.ErrInvalidGrant {
			t.Errorf("%s: %v", name, err)
		}
	}
	twice := []places.Grant{{Principal: "org:other", Level: places.GrantSee}, {Principal: "org:other", Level: places.GrantEdit}}
	if err := places.ValidateGrants(twice); err != places.ErrDuplicateGrant {
		t.Errorf("twice: %v", err)
	}
	var many []places.Grant
	for i := range places.MaxGrants + 1 {
		many = append(many, places.Grant{Principal: "org:o" + string(rune('a'+i%26)) + string(rune('a'+i/26)), Level: places.GrantSee})
	}
	if err := places.ValidateGrants(many); err != places.ErrTooManyGrants {
		t.Errorf("too many: %v", err)
	}
}

// A place that a client makes for somebody is granted to the groups they belong to (to edit) and to the admins
// and the board of their issuer (to manage) and to the person themselves (to manage); one that nobody made for has none.
func TestCreatorGrants(t *testing.T) {
	got := places.CreatorGrants(access.Viewer{Issuer: "other", Subject: "s", Groups: []string{"g", "h"}})
	want := []places.Grant{
		{Principal: "person:other:s", Level: places.GrantManage},
		{Principal: "group:other/g", Level: places.GrantEdit}, {Principal: "group:other/h", Level: places.GrantEdit},
		{Principal: "role:other/admin", Level: places.GrantManage}, {Principal: "role:other/board", Level: places.GrantManage},
	}
	if !slices.Equal(got, want) {
		t.Errorf("grants %v, want %v", got, want)
	}
	if places.CreatorGrants(access.Anonymous()) != nil {
		t.Error("nobody made it, nobody is granted")
	}
}

// `club` is the old word for `private`: it is read, and an answer always says private.
func TestClubIsAnAliasOfPrivate(t *testing.T) {
	var v places.Visibility
	if err := v.UnmarshalJSONForTest(`{"place":"club","location":"club","content":"club","edit":"club","protected":false}`); err != nil {
		t.Fatal(err)
	}
	if v != (places.Visibility{Place: pri, Location: pri, Content: pri, Edit: pri}) {
		t.Errorf("read as %+v", v)
	}
}

// What every viewer may see, change and manage of each part, written out by hand from the principals and not
// from the rules: those granted see everything and edit if they are granted to; the moderators do everything;
// the registered see the levels that are registered or public and change a part, but not who made the place,
// if the place is open to editing and they can see that part; anybody else sees the public levels and changes
// nothing.
func TestRulesCrossedWithEveryViewerAndPart(t *testing.T) {
	level := map[access.Part]string{
		access.PartPlace: "place", access.PartMeasures: "place",
		access.PartCoordinates: "location", access.PartPoints: "location", access.PartAccess: "location",
		access.PartSheet: "content", access.PartFiles: "content",
		access.PartAuthors: "never",
	}
	people := append([]viewer{
		{"club admin", access.Viewer{Issuer: "intranet", Subject: "a", Groups: []string{testutil.ClubGroup}, Roles: []string{"admin"}, Trusted: true}, true},
		{"admin of another organization", access.Viewer{Issuer: "x", Subject: "q", Groups: []string{"x"}, Roles: []string{"admin"}}, false},
		{"a person granted by name", access.Viewer{Issuer: "x", Subject: "named", Groups: []string{"y"}}, false},
	}, viewers...)
	grantSets := map[string][]places.Grant{
		"none":  nil,
		"club":  clubGrants,
		"other": {{Principal: access.OrgPrincipal("x"), Level: places.GrantSee}, {Principal: access.PersonPrincipal("x", "named"), Level: places.GrantEdit}},
		"roles": {{Principal: access.RolePrincipal("x", "admin"), Level: places.GrantManage}},
	}
	level2 := map[places.GrantLevel]int{places.GrantSee: 1, places.GrantEdit: 2, places.GrantManage: 3}
	audiences := []places.Audience{pri, reg, pub}
	for gname, grants := range grantSets {
		for _, place := range audiences {
			for _, location := range audiences {
				for _, content := range audiences {
					for _, edit := range []places.Audience{pri, reg} {
						v := open(place, location, content, edit)
						if v.Validate() != nil {
							continue
						}
						at := map[string]places.Audience{"place": place, "location": location, "content": content}
						rules := places.RulesOf(v, grants)
						for _, who := range people {
							viewer := who.v
							mine := viewer.Principals(now)
							granted := 0
							for _, g := range grants {
								if slices.Contains(mine, g.Principal) {
									granted = max(granted, level2[g.Level])
								}
							}
							moderator := viewer.Trusted && viewer.Subject != "" && (slices.Contains(viewer.Roles, "admin") || slices.Contains(viewer.Roles, "board")) && (viewer.ExpiresAt.IsZero() || viewer.ExpiresAt.After(now))
							kind := viewer.KindAt(now)
							for _, part := range access.Parts {
								sees := moderator || granted >= 1
								if !sees && level[part] != "never" {
									switch at[level[part]] {
									case pub:
										sees = true
									case reg:
										sees = kind != access.KindAnonymous
									}
								}
								writes := moderator || granted >= 2 || (edit == reg && part != access.PartAuthors && kind != access.KindAnonymous)
								if got := rules.Allows(viewer, now, access.ActionSee, part); got != sees {
									t.Errorf("grants %s, %+v, %s, %s: sees %v, want %v", gname, v, who.name, part, got, sees)
								}
								item := places.ListItem{Visibility: v}.WithGrants(grants)
								if got := item.CanEdit(viewer, now, part); got != (writes && sees) {
									t.Errorf("grants %s, %+v, %s, %s: edits %v, want %v", gname, v, who.name, part, got, writes && sees)
								}
							}
							manages := moderator || granted == 3
							if got := (places.ListItem{Visibility: v}.WithGrants(grants)).CanManage(viewer, now); got != manages {
								t.Errorf("grants %s, %+v, %s: manages %v, want %v", gname, v, who.name, got, manages)
							}
						}
					}
				}
			}
		}
	}
}
