package people_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/cespedes/cuevasysimas/internal/access"
	"github.com/cespedes/cuevasysimas/internal/people"
)

// register makes a person, signed in.
func (e *env) register(name, email, phone string, chat int64) (people.Person, string) {
	e.t.Helper()
	_, token := e.verified(name, email, phone, chat)
	session, p, err := e.svc.CompleteRegistration(e.ctx, token, "")
	if err != nil {
		e.t.Fatal(err)
	}
	return p, session
}

// A suspended person cannot sign in or use a session they had, and getting them back is possible.
func TestSuspendingAPerson(t *testing.T) {
	e := newEnv(t)
	ana, session := e.register("Ana", "ana@example.com", "600000001", 11)
	mod, _ := e.register("Mod", "mod@example.com", "600000002", 12)
	if _, err := e.svc.SetModerator(e.ctx, "mod@example.com", true); err != nil {
		t.Fatal(err)
	}
	// A link that was asked for before the suspension.
	if err := e.svc.RequestLogin(e.ctx, "ana@example.com"); err != nil {
		t.Fatal(err)
	}
	link := tokenIn(e.mail.last().Body, "/entrar/enlace?token=")

	for _, bad := range []string{"", "no", strings.Repeat("x", people.MaxSuspensionReason+1)} {
		if err := e.svc.Suspend(e.ctx, ana.AccountID, mod.AccountID, bad); !errors.Is(err, people.ErrInvalidReason) {
			t.Errorf("reason %q: %v", bad, err)
		}
	}
	if err := e.svc.Suspend(e.ctx, mod.AccountID, mod.AccountID, "un motivo"); !errors.Is(err, people.ErrIsModerator) {
		t.Errorf("a moderator is not suspended: %v", err)
	}
	if err := e.svc.Suspend(e.ctx, 987654, mod.AccountID, "un motivo"); !errors.Is(err, people.ErrNotFound) {
		t.Errorf("nobody: %v", err)
	}
	if err := e.svc.Suspend(e.ctx, ana.AccountID, mod.AccountID, "  Publicidad en los textos  "); err != nil {
		t.Fatal(err)
	}

	if _, err := e.svc.Authenticate(e.ctx, session); !errors.Is(err, people.ErrNotFound) {
		t.Errorf("the session is closed: %v", err)
	}
	if _, _, err := e.svc.ConsumeLogin(e.ctx, link, ""); !errors.Is(err, people.ErrNotFound) {
		t.Errorf("the link is dead: %v", err)
	}
	before := e.mail.count()
	*e.now = e.now.Add(2 * time.Minute)
	if err := e.svc.RequestLogin(e.ctx, "ana@example.com"); err != nil || e.mail.count() != before {
		t.Errorf("no new link, and nothing says why: %v %d", err, e.mail.count()-before)
	}
	p, err := e.svc.Profile(e.ctx, ana.AccountID)
	if err != nil || !p.Suspended || p.SuspendedBy != "Mod" || p.Reason != "Publicidad en los textos" || p.SuspendedAt.IsZero() || !p.Site || p.Moderator {
		t.Errorf("the profile: %+v %v", p, err)
	}

	if err := e.svc.Reinstate(e.ctx, ana.AccountID); err != nil {
		t.Fatal(err)
	}
	if p, _ := e.svc.Profile(e.ctx, ana.AccountID); p.Suspended || p.Reason != "" {
		t.Errorf("reinstated: %+v", p)
	}
	if err := e.svc.RequestLogin(e.ctx, "ana@example.com"); err != nil || e.mail.count() != before+1 {
		t.Fatalf("a link again: %v %d", err, e.mail.count()-before)
	}
	link = tokenIn(e.mail.last().Body, "/entrar/enlace?token=")
	if _, _, err := e.svc.ConsumeLogin(e.ctx, link, ""); err != nil {
		t.Errorf("signing in again: %v", err)
	}
	if err := e.svc.Reinstate(e.ctx, 987654); !errors.Is(err, people.ErrNotFound) {
		t.Errorf("reinstating nobody: %v", err)
	}
}

// The role of moderator is given by email, shows in the viewer of the person and is refused to a suspended one.
func TestModerators(t *testing.T) {
	e := newEnv(t)
	ana, session := e.register("Ana", "ana@example.com", "600000001", 11)
	if ana.Moderator || ana.Viewer().Moderator(time.Now()) {
		t.Fatal("nobody starts as a moderator")
	}
	if _, err := e.svc.SetModerator(e.ctx, "nobody@example.com", true); !errors.Is(err, people.ErrNotFound) {
		t.Errorf("nobody: %v", err)
	}
	if _, err := e.svc.SetModerator(e.ctx, "no es un email", true); !errors.Is(err, people.ErrInvalidEmail) {
		t.Errorf("not an email: %v", err)
	}
	p, err := e.svc.SetModerator(e.ctx, " ANA@example.com ", true)
	if err != nil || !p.Moderator || p.Name != "Ana" {
		t.Fatalf("granting: %+v %v", p, err)
	}
	got, err := e.svc.Authenticate(e.ctx, session)
	if err != nil || !got.Moderator {
		t.Fatalf("the session sees the role at once: %+v %v", got, err)
	}
	v := got.Viewer()
	if !v.Moderator(time.Now()) || v.Issuer != access.SiteIssuer || v.Subject != ana.Subject {
		t.Errorf("a moderator's viewer: %+v", v)
	}
	if list, err := e.svc.Moderators(e.ctx); err != nil || len(list) != 1 || list[0].Name != "Ana" {
		t.Errorf("the list: %+v %v", list, err)
	}
	if _, err := e.svc.SetModerator(e.ctx, "ana@example.com", false); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.svc.Authenticate(e.ctx, session); got.Moderator || got.Viewer().Moderator(time.Now()) {
		t.Errorf("revoked: %+v", got)
	}
	if list, _ := e.svc.Moderators(e.ctx); len(list) != 0 {
		t.Errorf("nobody now: %+v", list)
	}

	// A suspended person is not made one.
	bea, _ := e.register("Bea", "bea@example.com", "600000002", 12)
	if err := e.svc.Suspend(e.ctx, bea.AccountID, ana.AccountID, "un motivo"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.SetModerator(e.ctx, "bea@example.com", true); !errors.Is(err, people.ErrSuspended) {
		t.Errorf("a suspended person: %v", err)
	}
}

// The profile of an account says what a moderator may need: whether it is a person of the site.
func TestProfileOfAnAccount(t *testing.T) {
	e := newEnv(t)
	ana, _ := e.register("Ana", "ana@example.com", "600000001", 11)
	p, err := e.svc.Profile(e.ctx, ana.AccountID)
	if err != nil || !p.Site || p.Name != "Ana" || p.CreatedAt.IsZero() || p.Suspended {
		t.Errorf("a person of the site: %+v %v", p, err)
	}
	if err := e.svc.Delete(e.ctx, ana); err != nil {
		t.Fatal(err)
	}
	if p, err := e.svc.Profile(e.ctx, ana.AccountID); err != nil || p.Site || p.Name != people.DeletedName {
		t.Errorf("a deleted account stays, with no name: %+v %v", p, err)
	}
	if _, err := e.svc.Profile(e.ctx, 987654); !errors.Is(err, people.ErrNotFound) {
		t.Errorf("no account: %v", err)
	}
}
