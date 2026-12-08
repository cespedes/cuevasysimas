// Package access decides who may see and change what, for the catalogue of places and whatever comes
// after it. It knows nothing about any club or organization: a Viewer is an assertion made by some issuer
// (the intranet of a club is the first), the rules say which audiences may do which action on which part of a
// resource, and a question about them is always answered by Rules.Allows, never by a handler or by the
// frontend.
//
// A person is known by principals, which an issuer's assertion gives them and which are named with the issuer
// so that two organizations that call a group the same do not mix: the person themselves, the organization
// (the issuer, everybody it vouches for), each group they are in and each role they hold there. An audience is
// anybody (public), anybody who has an account (registered), whoever has any of some principals, or the
// moderators of the catalogue. Nothing is public unless a rule says so: no rule, no access.
package access

import (
	"regexp"
	"strings"
	"time"
	"unicode"
)

// SiteIssuer is the issuer of the people who registered in the site itself, which is the catalogue.
const SiteIssuer = "cuevasysimas"

// The roles that the catalogue asks of the people of the issuers that look after it (the trusted ones): an
// admin or a board member of those moderates the catalogue. They are the same words the intranet of the first
// club uses; another issuer that wants moderators gives them the same.
const (
	RoleAdmin = "admin"
	RoleBoard = "board"
)

// Viewer is who is asking: an assertion made by an issuer (the intranet signs people in and says who
// they are), not a row of a table of people. An anonymous viewer has no subject; a registered one has a
// subject and no groups; a member of a group has it in Groups.
type Viewer struct {
	// Issuer is who made the assertion, and Subject who the viewer is for that issuer. The catalogue
	// never reads anything of the person from the subject: it is a name, nothing else.
	Issuer  string
	Subject string
	// Name is how the issuer calls the person, which the catalogue shows as the author of a change. The
	// issuer may change it, and the catalogue keeps the last one it was given.
	Name string
	// Groups are the groups the viewer belongs to and Roles what they are in them, as the issuer says them
	// (bare: the issuer is added where they are compared).
	Groups []string
	Roles  []string
	// Trusted says that the issuer is one of those that look after the catalogue (a flag of the issuer, set
	// when it was registered): its people with a group may use the whole of the clients' API, and its admins
	// and board members moderate the catalogue.
	Trusted bool
	// ExpiresAt is when the assertion stops being true; the zero value means it does not expire (a
	// session that is checked on every request).
	ExpiresAt time.Time
}

// Anonymous is the viewer of somebody who has not signed in.
func Anonymous() Viewer { return Viewer{} }

// Kind is how much the catalogue knows of a viewer: nothing, an account, or a group.
type Kind string

const (
	KindAnonymous  Kind = "anonymous"
	KindRegistered Kind = "registered"
	KindMember     Kind = "member"
)

// active says whether the assertion is still true at `now`: it has a subject and has not expired. One
// that is not says nothing, whatever groups it lists.
func (v Viewer) active(now time.Time) bool {
	return v.Subject != "" && (v.ExpiresAt.IsZero() || now.Before(v.ExpiresAt))
}

// KindAt is what kind of viewer this is at `now`; one whose assertion has expired is anonymous.
func (v Viewer) KindAt(now time.Time) Kind {
	switch {
	case !v.active(now):
		return KindAnonymous
	case len(v.Groups) > 0:
		return KindMember
	default:
		return KindRegistered
	}
}

// issuerName is what an issuer may be called: it goes in the principals, which use ":" and "/" as separators.
var issuerName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,62}$`)

// ValidIssuerName says whether a name can be that of an issuer.
func ValidIssuerName(name string) bool { return issuerName.MatchString(name) }

// PersonPrincipal, OrgPrincipal, GroupPrincipal and RolePrincipal name a principal: a person (by the issuer and
// the subject it knows them by), an organization (an issuer: everybody it vouches for), a group of an
// organization and a role in it.
func PersonPrincipal(issuer, subject string) string { return "person:" + issuer + ":" + subject }
func OrgPrincipal(issuer string) string             { return "org:" + issuer }
func GroupPrincipal(issuer, group string) string    { return "group:" + issuer + "/" + group }
func RolePrincipal(issuer, role string) string      { return "role:" + issuer + "/" + role }

// MaxPrincipalLength is the longest a principal may be.
const MaxPrincipalLength = 300

// ValidPrincipal says whether a text is a principal: person:<issuer>:<subject>, org:<issuer>,
// group:<issuer>/<group> or role:<issuer>/<role>.
func ValidPrincipal(p string) bool {
	if len(p) > MaxPrincipalLength || strings.TrimSpace(p) != p {
		return false
	}
	for _, r := range p {
		if unicode.IsControl(r) {
			return false
		}
	}
	kind, rest, ok := strings.Cut(p, ":")
	if !ok {
		return false
	}
	switch kind {
	case "person":
		issuer, subject, ok := strings.Cut(rest, ":")
		return ok && ValidIssuerName(issuer) && subject != ""
	case "org":
		return ValidIssuerName(rest)
	case "group", "role":
		issuer, name, ok := strings.Cut(rest, "/")
		return ok && ValidIssuerName(issuer) && name != ""
	}
	return false
}

// Principals are the principals of the viewer at `now`: none for somebody who is not signed in or whose
// assertion has expired.
func (v Viewer) Principals(now time.Time) []string {
	if !v.active(now) || v.Issuer == "" {
		return nil
	}
	out := []string{PersonPrincipal(v.Issuer, v.Subject), OrgPrincipal(v.Issuer)}
	for _, g := range v.Groups {
		out = append(out, GroupPrincipal(v.Issuer, g))
	}
	for _, r := range v.Roles {
		out = append(out, RolePrincipal(v.Issuer, r))
	}
	return out
}

// hasAny says whether the viewer has any of the principals.
func (v Viewer) hasAny(principals []string, now time.Time) bool {
	if len(principals) == 0 {
		return false
	}
	for _, mine := range v.Principals(now) {
		for _, p := range principals {
			if mine == p {
				return true
			}
		}
	}
	return false
}

// Moderator says whether the viewer looks after the catalogue: they are vouched for by a trusted issuer and
// hold its role of admin or board. Their issuer vouches for that, as for anything else it says of them.
func (v Viewer) Moderator(now time.Time) bool {
	if !v.Trusted || !v.active(now) {
		return false
	}
	for _, r := range v.Roles {
		if r == RoleAdmin || r == RoleBoard {
			return true
		}
	}
	return false
}

// HasRole says whether the viewer holds the role (the issuer's own word), at `now`.
func (v Viewer) HasRole(role string, now time.Time) bool {
	if !v.active(now) {
		return false
	}
	for _, r := range v.Roles {
		if r == role {
			return true
		}
	}
	return false
}

// AudienceKind is the kind of an audience: anybody, anybody with an account, whoever has some principals, or
// the moderators.
type AudienceKind string

const (
	AudiencePublic     AudienceKind = "public"
	AudienceRegistered AudienceKind = "registered"
	AudiencePrincipals AudienceKind = "principals"
	AudienceModerators AudienceKind = "moderators"
)

// Audience is who a rule is for.
type Audience struct {
	Kind AudienceKind
	// Principals are those of an audience of kind principals: whoever has any of them.
	Principals []string
}

// Public is anybody, signed in or not.
func Public() Audience { return Audience{Kind: AudiencePublic} }

// Registered is anybody with an account, whatever they belong to (a member of a group has one).
func Registered() Audience { return Audience{Kind: AudienceRegistered} }

// Principals is whoever has any of the principals: a person, an organization, a group or a role.
func Principals(principals ...string) Audience {
	return Audience{Kind: AudiencePrincipals, Principals: principals}
}

// Moderators are the people who look after the catalogue.
func Moderators() Audience { return Audience{Kind: AudienceModerators} }

// Admits says whether the viewer is in the audience at `now`. An audience of a kind that is not one of
// the four admits nobody.
func (a Audience) Admits(v Viewer, now time.Time) bool {
	switch a.Kind {
	case AudiencePublic:
		return true
	case AudienceRegistered:
		return v.KindAt(now) != KindAnonymous
	case AudiencePrincipals:
		return v.hasAny(a.Principals, now)
	case AudienceModerators:
		return v.Moderator(now)
	default:
		return false
	}
}

// Part is a part of a place that can be more or less open than the rest (the classification the roadmap
// proposes). A route that is about the place as a whole asks for PartPlace.
type Part string

const (
	// PartPlace is the place as a whole: that it exists, with its name, type, state and zone.
	PartPlace Part = "place"
	// PartMeasures are its depth, horizontal length and geology.
	PartMeasures Part = "measures"
	// PartCoordinates is the main coordinate, the one that must not leak.
	PartCoordinates Part = "coordinates"
	// PartPoints are the other points (parking, approach, access).
	PartPoints Part = "points"
	// PartAccess is how to get there.
	PartAccess Part = "access"
	// PartSheet is the description and the technical sheet.
	PartSheet Part = "sheet"
	// PartFiles are the photos and documents.
	PartFiles Part = "files"
	// PartAuthors is who created and changed it, and when.
	PartAuthors Part = "authors"
)

// Parts are all the parts, in the order of the classification.
var Parts = []Part{
	PartPlace, PartMeasures, PartCoordinates, PartPoints, PartAccess, PartSheet, PartFiles, PartAuthors,
}

// Action is what is done to a part.
type Action string

const (
	// ActionSee is reading it.
	ActionSee Action = "see"
	// ActionWrite is changing it. It does not include seeing it: a rule says it.
	ActionWrite Action = "write"
	// ActionManage is what is done to the place as a whole and to who may do what to it: changing how open it
	// is, who is granted access to it, and deleting it.
	ActionManage Action = "manage"
)

// Rule says that an audience may do an action on a part.
type Rule struct {
	Part     Part
	Action   Action
	Audience Audience
}

// Rules are the rules that apply to a resource. What no rule allows is denied.
type Rules []Rule

// Allows says whether the viewer may do the action on the part, at `now`: some rule must say so.
func (rs Rules) Allows(v Viewer, now time.Time, action Action, part Part) bool {
	for _, r := range rs {
		if r.Part == part && r.Action == action && r.Audience.Admits(v, now) {
			return true
		}
	}
	return false
}
