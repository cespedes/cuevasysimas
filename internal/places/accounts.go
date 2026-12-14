package places

import (
	"context"

	"github.com/cespedes/cuevasysimas/internal/access"
	"github.com/cespedes/cuevasysimas/internal/accounts"
)

// Who did something is an account of the catalogue (internal/accounts), made the first time a person
// acts: the places keep its id and show its name, and never read how the intranet stores people.

// AccountOf is the account of the viewer, made if it is the first time they act. It is what a route that
// changes something asks for before it does.
func (s *Service) AccountOf(ctx context.Context, viewer access.Viewer) (accounts.Account, error) {
	return s.accounts.Ensure(ctx, viewer)
}

// FindAccount is the account of the viewer if they have one, and 0 if they never acted: it makes none, for the routes
// that only read.
func (s *Service) FindAccount(ctx context.Context, viewer access.Viewer) (int64, error) {
	account, found, err := s.accounts.Of(ctx, viewer.Issuer, viewer.Subject)
	if err != nil || !found {
		return 0, err
	}
	return account.ID, nil
}

// HasAuthored says whether the person that the issuer knows by that subject made anything in the
// catalogue of places (users.AuthorGuard). One who never acted has no account, and made nothing.
func (s *Service) HasAuthored(ctx context.Context, issuer, subject string) (bool, error) {
	account, found, err := s.accounts.Of(ctx, issuer, subject)
	if err != nil || !found {
		return false, err
	}
	return s.repo.HasAuthored(ctx, account.ID)
}
