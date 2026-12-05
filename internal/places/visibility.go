package places

import (
	"errors"
	"time"

	"github.com/cespedes/cuevasysimas/internal/access"
)

// Audience is who a level of a place is open to, from the most closed: the club's members alone, any
// registered person (anybody with an account, which a member of the club has too), or anybody.
type Audience string

const (
	AudienceClub       Audience = "club"
	AudienceRegistered Audience = "registered"
	AudiencePublic     Audience = "public"
)

// Valid says whether it is one of the three.
func (a Audience) Valid() bool {
	return a == AudienceClub || a == AudienceRegistered || a == AudiencePublic
}

// rank orders the audiences by how open they are: the club 0, the registered 1 and anybody 2. What is not
// an audience is the most closed.
func (a Audience) rank() int {
	switch a {
	case AudiencePublic:
		return 2
	case AudienceRegistered:
		return 1
	}
	return 0
}

// Visibility is how open a place is: three levels that say who may see each part of it, and who may edit it.
// The default of every place is the club alone for everything.
type Visibility struct {
	// Place is the place itself: that it exists, its name, type, state, zone and measures. Where it is
	// closed, who may not see it does not know it is there.
	Place Audience `json:"place"`
	// Location is the main coordinate, the other points and how to get there.
	Location Audience `json:"location"`
	// Content is the description, the technical sheet and the files.
	Content Audience `json:"content"`
	// Edit is who may change the place: the club's members alone (club) or any registered person who may
	// see it (registered). The club's members may always. It is never wider than who may see the place.
	Edit Audience `json:"edit"`
	// Protected locks the place closed (bats, archaeology, private land...): nothing of it may be open to
	// anybody but the club, nor edited by anybody else.
	Protected bool `json:"protected"`
}

// OpenVisibility is what a place made in the site starts with: the place and what is said of it are for
// anybody, where it is is for the registered (a cave that anybody could find is a cave that anybody could
// harm), and any registered person may edit it. An admin may change it.
var OpenVisibility = Visibility{Place: AudiencePublic, Location: AudienceRegistered, Content: AudiencePublic, Edit: AudienceRegistered}

var (
	// ErrInvalidVisibility is an audience that is not one of the three, or an editor that is not the club or
	// the registered.
	ErrInvalidVisibility = errors.New("each level of visibility must be club, registered or public, and who edits club or registered")
	// ErrVisibilityTooOpen is a level, or an editor, more open than the place: whoever may not see the place
	// may not see what it holds, nor change it.
	ErrVisibilityTooOpen = errors.New("the location, the content and who edits cannot be more open than the place")
	// ErrPlaceProtected is something open on a place that is protected.
	ErrPlaceProtected = errors.New("a protected place cannot have anything open to anybody but the club")
)

// normalized is the visibility with what was left out filled in: who edits is the club if it was not said,
// which is what a client that does not know of the setting means.
func (v Visibility) normalized() Visibility {
	if v.Edit == "" {
		v.Edit = AudienceClub
	}
	return v
}

// Validate checks what the database checks too, so that the answer says which rule it breaks.
func (v Visibility) Validate() error {
	v = v.normalized()
	if !v.Place.Valid() || !v.Location.Valid() || !v.Content.Valid() || (v.Edit != AudienceClub && v.Edit != AudienceRegistered) {
		return ErrInvalidVisibility
	}
	if v.Protected && (v.Place != AudienceClub || v.Location != AudienceClub || v.Content != AudienceClub || v.Edit != AudienceClub) {
		return ErrPlaceProtected
	}
	if v.Location.rank() > v.Place.rank() || v.Content.rank() > v.Place.rank() || v.Edit.rank() > v.Place.rank() {
		return ErrVisibilityTooOpen
	}
	return nil
}

// audience is the audience of the access package that an audience of a place means. A value that is
// not one of the three means nobody but the club, so that what is unknown is closed.
func (a Audience) audience() access.Audience {
	switch a {
	case AudiencePublic:
		return access.Public()
	case AudienceRegistered:
		return access.Registered()
	}
	return access.Group(access.ClubGroup)
}

// Rules are the rules of the place: each level is seen by its audience and by the club (who is in the group
// of the club may see everything and may change it); the authors and the activities are for the club alone,
// whatever else is said. Who edits is the club and, if the place says so, any registered person: a person
// may change what they may also see.
func (v Visibility) Rules() access.Rules {
	club := access.Group(access.ClubGroup)
	writers := []access.Audience{club}
	if v.Edit == AudienceRegistered {
		writers = append(writers, access.Registered())
	}
	var rules access.Rules
	for _, part := range access.Parts {
		audience := club
		switch part {
		case access.PartPlace, access.PartMeasures:
			audience = v.Place.audience()
		case access.PartCoordinates, access.PartPoints, access.PartAccess:
			audience = v.Location.audience()
		case access.PartSheet, access.PartFiles:
			audience = v.Content.audience()
		}
		rules = append(rules, access.Rule{Part: part, Action: access.ActionSee, Audience: audience})
		if audience != club {
			// The club sees what anybody sees.
			rules = append(rules, access.Rule{Part: part, Action: access.ActionSee, Audience: club})
		}
		// The authors and the activities are the club's, and so is changing them: a registered person edits
		// what the place is, not who made it.
		for _, w := range writers {
			if w == club || (part != access.PartAuthors) {
				rules = append(rules, access.Rule{Part: part, Action: access.ActionWrite, Audience: w})
			}
		}
	}
	return rules
}

// CanSee says whether the viewer may see the part of a place with this visibility, at `now`.
func (v Visibility) CanSee(viewer access.Viewer, now time.Time, part access.Part) bool {
	return v.Rules().Allows(viewer, now, access.ActionSee, part)
}

// CanEdit says whether the viewer may change the part of a place with this visibility, at `now`: a rule says
// that they may write it, and they may see it too (what a person cannot see they cannot change).
func (v Visibility) CanEdit(viewer access.Viewer, now time.Time, part access.Part) bool {
	rules := v.Rules()
	return rules.Allows(viewer, now, access.ActionWrite, part) && rules.Allows(viewer, now, access.ActionSee, part)
}
