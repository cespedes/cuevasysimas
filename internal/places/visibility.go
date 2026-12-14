package places

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/cespedes/cuevasysimas/internal/access"
)

// Audience is who a level of a place is open to, from the most closed: only those it is granted to
// (private), any registered person (anybody with an account, which everybody a client vouches for has too),
// or anybody.
type Audience string

const (
	AudiencePrivate    Audience = "private"
	AudienceRegistered Audience = "registered"
	AudiencePublic     Audience = "public"
)

// Valid says whether it is one of the three.
func (a Audience) Valid() bool {
	return a == AudiencePrivate || a == AudienceRegistered || a == AudiencePublic
}

// rank orders the audiences by how open they are: private 0, registered 1 and anybody 2. What is not an
// audience is the most closed.
func (a Audience) rank() int {
	switch a {
	case AudiencePublic:
		return 2
	case AudienceRegistered:
		return 1
	}
	return 0
}

// UnmarshalJSON reads an audience. `club` is the old name of `private`, which the first client sends until it
// is changed: it is accepted, and an answer always says `private`.
func (a *Audience) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	if s == "club" {
		s = string(AudiencePrivate)
	}
	*a = Audience(s)
	return nil
}

// Visibility is how open a place is: three levels that say who may see each part of it, and who may edit it.
// The default of every place is private for everything: only those that the place grants access to.
type Visibility struct {
	// Place is the place itself: that it exists, its name, type, state, zone and measures. Where it is
	// closed, who may not see it does not know it is there.
	Place Audience `json:"place"`
	// Location is the main coordinate, the other points and how to get there.
	Location Audience `json:"location"`
	// Content is the description, the technical sheet and the files.
	Content Audience `json:"content"`
	// Edit is who may change the place besides those it is granted to: nobody (private) or any registered
	// person who may see it (registered). It is never wider than who may see the place.
	Edit Audience `json:"edit"`
	// Protected locks the place closed (bats, archaeology, private land...): nothing of it may be open to
	// anybody but those it is granted to, nor edited by anybody else.
	Protected bool `json:"protected"`
}

// OpenVisibility is what a place made in the site starts with: the place and what is said of it are for
// anybody, where it is is for the registered (a cave that anybody could find is a cave that anybody could
// harm), and any registered person may edit it. A moderator may change it.
var OpenVisibility = Visibility{Place: AudiencePublic, Location: AudienceRegistered, Content: AudiencePublic, Edit: AudienceRegistered}

var (
	// ErrInvalidVisibility is an audience that is not one of the three, or an editor that is not private or
	// registered.
	ErrInvalidVisibility = errors.New("each level of visibility must be private, registered or public, and who edits private or registered")
	// ErrVisibilityTooOpen is a level, or an editor, more open than the place: whoever may not see the place
	// may not see what it holds, nor change it.
	ErrVisibilityTooOpen = errors.New("the location, the content and who edits cannot be more open than the place")
	// ErrPlaceProtected is something open to anybody but those the place is granted to on a place that is
	// protected.
	ErrPlaceProtected = errors.New("a protected place cannot have anything open to anybody but those it is granted to")
)

// normalized is the visibility with what was left out filled in: who edits is nobody besides those the place is
// granted to if it was not said, which is what a client that does not know of the setting means.
func (v Visibility) normalized() Visibility {
	if v.Edit == "" {
		v.Edit = AudiencePrivate
	}
	return v
}

// Validate checks what the database checks too, so that the answer says which rule it breaks.
func (v Visibility) Validate() error {
	v = v.normalized()
	if !v.Place.Valid() || !v.Location.Valid() || !v.Content.Valid() || (v.Edit != AudiencePrivate && v.Edit != AudienceRegistered) {
		return ErrInvalidVisibility
	}
	if v.Protected && (v.Place != AudiencePrivate || v.Location != AudiencePrivate || v.Content != AudiencePrivate || v.Edit != AudiencePrivate) {
		return ErrPlaceProtected
	}
	if v.Location.rank() > v.Place.rank() || v.Content.rank() > v.Place.rank() || v.Edit.rank() > v.Place.rank() {
		return ErrVisibilityTooOpen
	}
	return nil
}

// GrantLevel is what a grant lets a principal do: see everything of the place, also edit it, also manage it
// (change how open it is, who is granted, and delete it). Each includes the one before.
type GrantLevel string

const (
	GrantSee    GrantLevel = "see"
	GrantEdit   GrantLevel = "edit"
	GrantManage GrantLevel = "manage"
)

// Valid says whether it is one of the three.
func (l GrantLevel) Valid() bool { return l == GrantSee || l == GrantEdit || l == GrantManage }

// Grant gives a principal (access.PersonPrincipal, OrgPrincipal, GroupPrincipal or RolePrincipal: a person, an
// organization, a group of one or a role in it) a level of access to a place.
type Grant struct {
	Principal string     `json:"principal"`
	Level     GrantLevel `json:"level"`
}

// MaxGrants is the most grants a place may have.
const MaxGrants = 50

var (
	// ErrInvalidGrant is a grant whose principal is not one, or whose level is not see, edit or manage.
	ErrInvalidGrant = errors.New("a grant is a principal (person:<issuer>:<subject>, org:<issuer>, group:<issuer>/<group> or role:<issuer>/<role>) and a level (see, edit or manage)")
	// ErrDuplicateGrant is two grants to the same principal.
	ErrDuplicateGrant = errors.New("a principal can be granted only once")
	// ErrTooManyGrants is more grants than a place may have.
	ErrTooManyGrants = fmt.Errorf("a place has at most %d grants", MaxGrants)
)

// ValidateGrants checks a list of grants, which replaces the grants of a place.
func ValidateGrants(grants []Grant) error {
	if len(grants) > MaxGrants {
		return ErrTooManyGrants
	}
	seen := map[string]bool{}
	for _, g := range grants {
		if !access.ValidPrincipal(g.Principal) || !g.Level.Valid() {
			return ErrInvalidGrant
		}
		if seen[g.Principal] {
			return ErrDuplicateGrant
		}
		seen[g.Principal] = true
	}
	return nil
}

// sortedGrants is the grants in the order the database keeps them (by principal).
func sortedGrants(grants []Grant) []Grant {
	out := append([]Grant(nil), grants...)
	sort.Slice(out, func(i, j int) bool { return out[i].Principal < out[j].Principal })
	return out
}

// OwnerGrant is the grant that whoever makes a place has on it: they manage it. It is to the person, not to the
// groups they are in, so it stays with them whatever groups they leave or join. It is none for a viewer that cannot
// be named as a principal.
func OwnerGrant(creator access.Viewer) []Grant {
	if creator.Issuer == "" || creator.Subject == "" {
		return nil
	}
	principal := access.PersonPrincipal(creator.Issuer, creator.Subject)
	if !access.ValidPrincipal(principal) {
		return nil
	}
	return []Grant{{Principal: principal, Level: GrantManage}}
}

// CreatorGrants are the grants that a place starts with when a client makes it for somebody: the groups
// they belong to may edit it, the people who hold the role of admin or board of their issuer manage it, and
// so does the person who made it. A place that nobody made for (it is made in the site) starts with none.
func CreatorGrants(creator access.Viewer) []Grant {
	if creator.Issuer == "" {
		return nil
	}
	grants := OwnerGrant(creator)
	for _, g := range creator.Groups {
		grants = append(grants, Grant{Principal: access.GroupPrincipal(creator.Issuer, g), Level: GrantEdit})
	}
	for _, role := range []string{access.RoleAdmin, access.RoleBoard} {
		grants = append(grants, Grant{Principal: access.RolePrincipal(creator.Issuer, role), Level: GrantManage})
	}
	return grants
}

// levelAudience is the audience that a level of visibility means, and whether it is any (a private level is
// for those granted only).
func levelAudience(a Audience) (access.Audience, bool) {
	switch a {
	case AudiencePublic:
		return access.Public(), true
	case AudienceRegistered:
		return access.Registered(), true
	}
	return access.Audience{}, false
}

// RulesOf are the rules of a place with this visibility and these grants: each level is seen by its audience;
// whoever is granted anything sees every part; who edits is whoever is granted `edit` or `manage` and, if the
// place says so, any registered person; whoever is granted `manage` manages it; and the moderators of the
// catalogue do everything. Who made it and when are for those granted, and for the moderators, whatever else
// is said, and nobody else may change them.
func RulesOf(v Visibility, grants []Grant) access.Rules {
	var any, editors, managers []string
	for _, g := range grants {
		any = append(any, g.Principal)
		if g.Level == GrantEdit || g.Level == GrantManage {
			editors = append(editors, g.Principal)
		}
		if g.Level == GrantManage {
			managers = append(managers, g.Principal)
		}
	}
	granted, moderators := access.Principals(any...), access.Moderators()
	var rules access.Rules
	for _, part := range access.Parts {
		var level Audience
		switch part {
		case access.PartPlace, access.PartMeasures:
			level = v.Place
		case access.PartCoordinates, access.PartPoints, access.PartAccess:
			level = v.Location
		case access.PartSheet, access.PartFiles:
			level = v.Content
		default:
			level = AudiencePrivate
		}
		if a, ok := levelAudience(level); ok {
			rules = append(rules, access.Rule{Part: part, Action: access.ActionSee, Audience: a})
		}
		rules = append(rules,
			access.Rule{Part: part, Action: access.ActionSee, Audience: granted},
			access.Rule{Part: part, Action: access.ActionSee, Audience: moderators},
			access.Rule{Part: part, Action: access.ActionWrite, Audience: access.Principals(editors...)},
			access.Rule{Part: part, Action: access.ActionWrite, Audience: moderators})
		if part != access.PartAuthors && v.Edit == AudienceRegistered {
			rules = append(rules, access.Rule{Part: part, Action: access.ActionWrite, Audience: access.Registered()})
		}
	}
	return append(rules,
		access.Rule{Part: access.PartPlace, Action: access.ActionManage, Audience: access.Principals(managers...)},
		access.Rule{Part: access.PartPlace, Action: access.ActionManage, Audience: moderators})
}

// WithGrants is the item granted to those principals. The repository says who a place is granted to; an item
// made by hand (a test, a caller that has none from the catalogue) says it here.
func (it ListItem) WithGrants(grants []Grant) ListItem {
	it.grants = grants
	return it
}

// Rules are the rules of the place: see RulesOf.
func (it ListItem) Rules() access.Rules { return RulesOf(it.Visibility, it.grants) }

// CanSee says whether the viewer may see the part of the place, at `now`.
func (it ListItem) CanSee(viewer access.Viewer, now time.Time, part access.Part) bool {
	return it.Rules().Allows(viewer, now, access.ActionSee, part)
}

// CanEdit says whether the viewer may change the part of the place, at `now`: a rule says that they may write
// it, and they may see it too (what a person cannot see they cannot change).
func (it ListItem) CanEdit(viewer access.Viewer, now time.Time, part access.Part) bool {
	rules := it.Rules()
	return rules.Allows(viewer, now, access.ActionWrite, part) && rules.Allows(viewer, now, access.ActionSee, part)
}

// CanManage says whether the viewer may change how open the place is, who is granted access to it, and
// delete it, at `now`.
func (it ListItem) CanManage(viewer access.Viewer, now time.Time) bool {
	return it.Rules().Allows(viewer, now, access.ActionManage, access.PartPlace)
}
