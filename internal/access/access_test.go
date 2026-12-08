package access_test

import (
	"slices"
	"testing"
	"time"

	"github.com/cespedes/cuevasysimas/internal/access"
)

var now = time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)

const (
	club   = "intranet"
	member = "members"
)

type viewerCase struct {
	name   string
	viewer access.Viewer
	kind   access.Kind
}

// Every kind of viewer there is: nobody, an account, people of a trusted issuer (a plain member, an admin, a
// board member), people of an issuer that is not trusted (one who holds the same roles), and assertions that
// have expired or have no subject.
func viewers() []viewerCase {
	return []viewerCase{
		{"anonymous", access.Anonymous(), access.KindAnonymous},
		{"registered", access.Viewer{Issuer: access.SiteIssuer, Subject: "r1"}, access.KindRegistered},
		{"member", access.Viewer{Issuer: club, Subject: "m1", Groups: []string{member}, Trusted: true}, access.KindMember},
		{"admin", access.Viewer{Issuer: club, Subject: "a1", Groups: []string{member}, Roles: []string{"admin"}, Trusted: true}, access.KindMember},
		{"board", access.Viewer{Issuer: club, Subject: "b1", Groups: []string{member}, Roles: []string{"board", "x"}, Trusted: true}, access.KindMember},
		{"other org member", access.Viewer{Issuer: "other", Subject: "o1", Groups: []string{member}}, access.KindMember},
		{"other org admin", access.Viewer{Issuer: "other", Subject: "o2", Groups: []string{"g"}, Roles: []string{"admin"}}, access.KindMember},
		{"expired member", access.Viewer{Issuer: club, Subject: "e1", Groups: []string{member}, Trusted: true, ExpiresAt: now.Add(-time.Second)}, access.KindAnonymous},
		{"not yet expired", access.Viewer{Issuer: club, Subject: "n1", Groups: []string{member}, Trusted: true, ExpiresAt: now.Add(time.Second)}, access.KindMember},
		{"groups with no subject", access.Viewer{Issuer: club, Groups: []string{member}, Trusted: true}, access.KindAnonymous},
	}
}

func TestKindAt(t *testing.T) {
	for _, c := range viewers() {
		if got := c.viewer.KindAt(now); got != c.kind {
			t.Errorf("%s: kind %q, want %q", c.name, got, c.kind)
		}
	}
}

// Groups and roles are named with their issuer, so that two organizations that call a group the same do not
// mix; somebody who is not signed in, or whose assertion has expired, has no principal at all.
func TestPrincipals(t *testing.T) {
	member := access.Viewer{Issuer: club, Subject: "m1", Groups: []string{"members"}, Roles: []string{"board"}}
	want := []string{"person:intranet:m1", "org:intranet", "group:intranet/members", "role:intranet/board"}
	if got := member.Principals(now); !slices.Equal(got, want) {
		t.Errorf("principals %v, want %v", got, want)
	}
	other := access.Viewer{Issuer: "other", Subject: "o1", Groups: []string{"members"}}
	if slices.Contains(other.Principals(now), access.GroupPrincipal(club, "members")) {
		t.Error("a group of another organization with the same name is not the same group")
	}
	for _, name := range []string{"anonymous", "expired member", "groups with no subject"} {
		for _, c := range viewers() {
			if c.name == name && len(c.viewer.Principals(now)) != 0 {
				t.Errorf("%s has principals: %v", name, c.viewer.Principals(now))
			}
		}
	}
	if (access.Viewer{Subject: "x"}).Principals(now) != nil {
		t.Error("an assertion with no issuer says nothing")
	}
}

func TestValidPrincipal(t *testing.T) {
	for _, ok := range []string{
		"person:intranet:0b9d-4222", "person:site:a:b:c", "org:intranet", "group:intranet/members", "group:intranet/a/b",
		"role:intranet/admin", access.PersonPrincipal("x", "y z"),
	} {
		if !access.ValidPrincipal(ok) {
			t.Errorf("%q must be valid", ok)
		}
	}
	for _, bad := range []string{
		"", "intranet", "person:intranet", "person::x", "person:intranet:", "org:", "org:a/b", "org:a:b", "group:intranet",
		"group:intranet/", "group:/members", "role:intranet", "team:intranet/x", " org:intranet", "org:intranet ",
		"group:intranet/a\nb", "org:" + string(make([]byte, 400)), "org:in tranet",
	} {
		if access.ValidPrincipal(bad) {
			t.Errorf("%q must not be valid", bad)
		}
	}
	for _, ok := range []string{"katiuskas-intranet", "a", "A1", "site.example_2"} {
		if !access.ValidIssuerName(ok) {
			t.Errorf("issuer %q must be valid", ok)
		}
	}
	for _, bad := range []string{"", "-a", "a/b", "a:b", "a b", ".a"} {
		if access.ValidIssuerName(bad) {
			t.Errorf("issuer %q must not be valid", bad)
		}
	}
}

// Only a trusted issuer's admin or board member moderates: the same roles of another organization are theirs only.
func TestModerator(t *testing.T) {
	want := map[string]bool{"admin": true, "board": true}
	for _, c := range viewers() {
		if got := c.viewer.Moderator(now); got != want[c.name] {
			t.Errorf("%s: moderator %v, want %v", c.name, got, want[c.name])
		}
	}
	if !viewers()[3].viewer.HasRole("admin", now) || viewers()[2].viewer.HasRole("admin", now) {
		t.Error("HasRole")
	}
}

// Who each audience admits, for every viewer.
func TestAudienceAdmits(t *testing.T) {
	audiences := []struct {
		name string
		a    access.Audience
		// admitted lists the viewers (by name) it admits.
		admitted map[string]bool
	}{
		{"public", access.Public(), map[string]bool{
			"anonymous": true, "registered": true, "member": true, "admin": true, "board": true, "other org member": true,
			"other org admin": true, "expired member": true, "not yet expired": true, "groups with no subject": true,
		}},
		{"registered", access.Registered(), map[string]bool{
			"registered": true, "member": true, "admin": true, "board": true, "other org member": true,
			"other org admin": true, "not yet expired": true,
		}},
		{"a group of the club", access.Principals(access.GroupPrincipal(club, member)), map[string]bool{
			"member": true, "admin": true, "board": true, "not yet expired": true,
		}},
		{"the same group name of another organization", access.Principals(access.GroupPrincipal("other", member)), map[string]bool{"other org member": true}},
		{"an organization", access.Principals(access.OrgPrincipal("other")), map[string]bool{"other org member": true, "other org admin": true}},
		{"a role", access.Principals(access.RolePrincipal(club, "board")), map[string]bool{"board": true}},
		{"a person", access.Principals(access.PersonPrincipal(club, "m1")), map[string]bool{"member": true}},
		{"a person or a role", access.Principals(access.PersonPrincipal(club, "m1"), access.RolePrincipal(club, "admin")), map[string]bool{"member": true, "admin": true}},
		{"no principal", access.Principals(), map[string]bool{}},
		{"a group nobody is in", access.Principals(access.GroupPrincipal(club, "nobody")), map[string]bool{}},
		{"moderators", access.Moderators(), map[string]bool{"admin": true, "board": true}},
		{"a kind that does not exist", access.Audience{Kind: "everyone"}, map[string]bool{}},
	}
	for _, a := range audiences {
		for _, v := range viewers() {
			want := a.admitted[v.name]
			if got := a.a.Admits(v.viewer, now); got != want {
				t.Errorf("audience %s, viewer %s: admits %v, want %v", a.name, v.name, got, want)
			}
		}
	}
}

// With no rules nothing is allowed, and a rule opens only its own part and action: writing does not include
// seeing, one part does not open another, and managing is its own action.
func TestRulesDenyByDefaultAndOpenOnlyWhatTheySay(t *testing.T) {
	if (access.Rules{}).Allows(viewers()[2].viewer, now, access.ActionSee, access.PartPlace) {
		t.Error("no rules must allow nothing")
	}
	rules := access.Rules{
		{Part: access.PartPlace, Action: access.ActionSee, Audience: access.Public()},
		{Part: access.PartCoordinates, Action: access.ActionSee, Audience: access.Registered()},
		{Part: access.PartPlace, Action: access.ActionWrite, Audience: access.Principals(access.GroupPrincipal(club, member))},
		{Part: access.PartPlace, Action: access.ActionManage, Audience: access.Moderators()},
	}
	for _, v := range viewers() {
		kind := v.viewer.KindAt(now)
		inGroup := slices.Contains(v.viewer.Principals(now), access.GroupPrincipal(club, member))
		for _, part := range access.Parts {
			for _, action := range []access.Action{access.ActionSee, access.ActionWrite, access.ActionManage} {
				want := false
				switch {
				case part == access.PartPlace && action == access.ActionSee:
					want = true
				case part == access.PartCoordinates && action == access.ActionSee:
					want = kind != access.KindAnonymous
				case part == access.PartPlace && action == access.ActionWrite:
					want = inGroup
				case part == access.PartPlace && action == access.ActionManage:
					want = v.viewer.Moderator(now)
				}
				if got := rules.Allows(v.viewer, now, action, part); got != want {
					t.Errorf("viewer %s, %s %s: %v, want %v", v.name, action, part, got, want)
				}
			}
		}
	}
}

// An assertion stops being true at its expiry, exactly then.
func TestExpiryIsExact(t *testing.T) {
	v := access.Viewer{Issuer: club, Subject: "m", Groups: []string{member}, Trusted: true, Roles: []string{"admin"}, ExpiresAt: now}
	group := access.Principals(access.GroupPrincipal(club, member))
	if !group.Admits(v, now.Add(-time.Nanosecond)) || group.Admits(v, now) {
		t.Error("the assertion must hold until its expiry and not at it")
	}
	if !v.Moderator(now.Add(-time.Nanosecond)) || v.Moderator(now) {
		t.Error("a moderator is one until the assertion expires")
	}
}
