package testutil

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/cespedes/cuevasysimas/internal/access"
	"github.com/cespedes/cuevasysimas/internal/accounts"
	"github.com/cespedes/cuevasysimas/internal/auth"
)

// The club of the tests: an organization whose intranet is the first client of the catalogue, one of those that
// look after it (trusted), with a group of its members. Nothing outside the tests names it.
const (
	IntranetIssuer = "katiuskas-intranet"
	ClubGroup      = "katiuskas"
)

// FakeResolver is an in-memory auth.SessionResolver, so that the tests of the handlers can make a session for
// anybody without signing an assertion (internal/assertion has its own tests of the real one).
type FakeResolver map[string]auth.AuthenticatedUser

func (f FakeResolver) Authenticate(_ context.Context, rawToken, _, _ string) (auth.AuthenticatedUser, error) {
	user, ok := f[rawToken]
	if !ok {
		return auth.AuthenticatedUser{}, auth.ErrInvalidToken
	}
	return user, nil
}

// NewTestAuthenticator returns an authenticator backed by a FakeResolver.
func NewTestAuthenticator() (*auth.Authenticator, FakeResolver) {
	resolver := FakeResolver{}
	return auth.NewAuthenticator(resolver), resolver
}

// TokenFor registers and returns a fake bearer token for the person with that id (see NewPerson) with the given
// roles. The person is in the club's group and vouched for by the intranet, as the clients that the tests
// stand for are.
func TokenFor(resolver FakeResolver, id int64, roleNames ...string) string {
	token := fmt.Sprintf("test-token-%d-%s", id, strings.Join(roleNames, ","))
	subject, name := identityOf(id)
	resolver[token] = auth.AuthenticatedUser{
		Issuer: IntranetIssuer, Subject: subject, Name: name, Groups: []string{ClubGroup}, Roles: roleNames, Trusted: true,
	}
	return token
}

// TokenWithoutGroup is TokenFor for an assertion about somebody who belongs to no group: the catalogue's API
// has nothing to say to them, whatever roles the issuer gives them.
func TokenWithoutGroup(resolver FakeResolver, id int64, roleNames ...string) string {
	token := fmt.Sprintf("test-token-nogroup-%d-%s", id, strings.Join(roleNames, ","))
	subject, name := identityOf(id)
	resolver[token] = auth.AuthenticatedUser{Issuer: IntranetIssuer, Subject: subject, Name: name, Roles: roleNames, Trusted: true}
	return token
}

// TokenForOrganization is a session for a person of another organization, which is not trusted: the issuer, the
// groups and the roles it vouches for them with.
func TokenForOrganization(resolver FakeResolver, id int64, issuer string, groups []string, roleNames ...string) string {
	token := fmt.Sprintf("test-token-%s-%d-%s-%s", issuer, id, strings.Join(groups, "+"), strings.Join(roleNames, ","))
	subject, name := identityOf(id)
	resolver[token] = auth.AuthenticatedUser{Issuer: issuer, Subject: subject, Name: name, Groups: groups, Roles: roleNames}
	return token
}

// Identified is somebody who has a subject and a name.
type Identified interface {
	Identity() (subject, name string)
}

// Person is somebody who acts on the catalogue: a subject and a name, with no row in any table.
// TokenFor(resolver, person.ID, roles...) makes a session for them.
type Person struct {
	ID      int64
	Subject string
	Login   string
}

// Identity says who they are, for the catalogue.
func (p Person) Identity() (subject, name string) { return p.Subject, p.Login }

var (
	personCounter atomic.Int64
	people        sync.Map
)

type personIdentity struct{ subject, name string }

// NewPerson is a person nobody has heard of. Its ID is made up, and only TokenFor reads it.
func NewPerson(t *testing.T) Person {
	t.Helper()
	n := personCounter.Add(1)
	p := Person{ID: n, Subject: fmt.Sprintf("00000000-0000-4000-8000-%012d", n), Login: fmt.Sprintf("test-person-%d", n)}
	people.Store(p.ID, personIdentity{subject: p.Subject, name: p.Login})
	return p
}

func identityOf(id int64) (subject, name string) {
	if p, ok := people.Load(id); ok {
		return p.(personIdentity).subject, p.(personIdentity).name
	}
	return fmt.Sprintf("00000000-0000-0000-0000-%012d", id), fmt.Sprintf("test-person-%d", id)
}

// CatalogueAccount is the account of the catalogue of a person, made if they have none: what the catalogue
// keeps of who made something, for a test that puts rows in the catalogue by hand.
func CatalogueAccount(t *testing.T, tx pgx.Tx, who Identified) int64 {
	t.Helper()
	subject, name := who.Identity()
	account, err := accounts.NewService(accounts.NewRepository(tx)).Ensure(context.Background(), access.Viewer{
		Issuer: IntranetIssuer, Subject: subject, Name: name,
	})
	if err != nil {
		t.Fatalf("the catalogue account of %s: %v", name, err)
	}
	return account.ID
}

// What the sessions of the people of the site look like in the tests: the name of the cookie and the origin of
// the site.
const (
	SiteCookie = "cuevasysimas_session"
	SiteOrigin = "https://cuevasysimas.es"
)

// FakeSite is an in-memory auth.SiteResolver: the sessions of the people who registered in the site, so that
// the tests of the handlers can act as one without the site's accounts (internal/people has its own tests).
type FakeSite map[string]auth.AuthenticatedUser

func (f FakeSite) AuthenticateSession(_ context.Context, token string) (auth.AuthenticatedUser, error) {
	user, ok := f[token]
	if !ok {
		return auth.AuthenticatedUser{}, auth.ErrInvalidToken
	}
	return user, nil
}

// NewTestSite lets the authenticator know the people of the site, by a FakeSite.
func NewTestSite(authenticator *auth.Authenticator) FakeSite {
	site := FakeSite{}
	authenticator.WithSite(site, auth.SiteOptions{Cookie: SiteCookie, Origin: SiteOrigin})
	return site
}

// Session makes a person of the site, with their account and their identity in the catalogue, and a session for
// them: the value of the cookie. A moderator is one of the catalogue's own admins, as in the site.
func (f FakeSite) Session(t *testing.T, tx pgx.Tx, name string, moderator bool) string {
	t.Helper()
	ctx := context.Background()
	subject := "site-" + name
	var id int64
	if err := tx.QueryRow(ctx, `INSERT INTO catalogue.accounts (kind, display_name) VALUES ('person', $1) RETURNING id`, name).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO catalogue.account_identities (issuer, subject, account_id) VALUES ($1, $2, $3)`, access.SiteIssuer, subject, id); err != nil {
		t.Fatal(err)
	}
	viewer := access.Viewer{Issuer: access.SiteIssuer, Subject: subject, Name: name}
	if moderator {
		viewer.Trusted, viewer.Roles = true, []string{access.RoleAdmin}
	}
	token := "site-session-" + name
	f[token] = auth.SiteUser(viewer)
	return token
}
