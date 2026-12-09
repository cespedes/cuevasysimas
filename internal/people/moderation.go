package people

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var (
	// ErrInvalidReason is a reason for a suspension that is too short or too long.
	ErrInvalidReason = errors.New("a suspension needs a reason of 3 to 500 characters")
	// ErrIsModerator means a moderator cannot be suspended: take the role away first.
	ErrIsModerator = errors.New("a moderator cannot be suspended")
	// ErrSuspended means a suspended person cannot be made a moderator.
	ErrSuspended = errors.New("a suspended person cannot be a moderator")
)

// MaxSuspensionReason is the longest reason a suspension may give.
const MaxSuspensionReason = 500

// Profile is what the moderators see of an account: its name and, if it is a person of the site, whether it is
// suspended and why. The contact data (email, phone) is not here: a moderator needs none of it to look after
// the places, and the person's own account page is where it is.
type Profile struct {
	AccountID int64
	Name      string
	// Site is true for a person who registered in the site and still has an account; the others are the
	// people that a client vouches for (they are not suspended here: their organization is the one to ask) and
	// accounts that were deleted.
	Site      bool
	CreatedAt time.Time
	Moderator bool
	// Suspended says the person cannot sign in; since when, by whom and why are for the page to say.
	Suspended   bool
	SuspendedAt time.Time
	SuspendedBy string
	Reason      string
}

// Profile is the account with that id, ErrNotFound if there is none.
func (s *Service) Profile(ctx context.Context, account int64) (Profile, error) {
	p := Profile{AccountID: account}
	var at *time.Time
	var by, reason *string
	var created *time.Time
	var moderator, site *bool
	err := s.pool.QueryRow(ctx, `
		SELECT a.display_name, p.account_id IS NOT NULL, p.created_at, p.moderator, p.suspended_at, b.display_name, p.suspension_reason
		FROM catalogue.accounts a LEFT JOIN catalogue.people p ON p.account_id = a.id
		LEFT JOIN catalogue.accounts b ON b.id = p.suspended_by
		WHERE a.id = $1 AND a.kind = 'person'`, account).Scan(&p.Name, &site, &created, &moderator, &at, &by, &reason)
	if errors.Is(err, pgx.ErrNoRows) {
		return Profile{}, ErrNotFound
	}
	if err != nil {
		return Profile{}, err
	}
	p.Site = site != nil && *site
	if created != nil {
		p.CreatedAt = *created
	}
	p.Moderator = moderator != nil && *moderator
	if at != nil {
		p.Suspended, p.SuspendedAt = true, *at
		if by != nil {
			p.SuspendedBy = *by
		}
		if reason != nil {
			p.Reason = *reason
		}
	}
	return p, nil
}

// Suspend stops a person of the site from signing in: their sessions and their links are closed. What they made
// stays. The reason is kept for the moderators. It is ErrNotFound for an account that is not a person of the
// site, and ErrIsModerator for a moderator.
func (s *Service) Suspend(ctx context.Context, account, by int64, reason string) error {
	reason = strings.TrimSpace(reason)
	if n := utf8.RuneCountInString(reason); n < 3 || n > MaxSuspensionReason {
		return ErrInvalidReason
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var moderator bool
	if err := tx.QueryRow(ctx, `SELECT moderator FROM catalogue.people WHERE account_id = $1 FOR UPDATE`, account).Scan(&moderator); errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if moderator {
		return ErrIsModerator
	}
	if _, err := tx.Exec(ctx, `UPDATE catalogue.people SET suspended_at = $2, suspended_by = $3, suspension_reason = $4 WHERE account_id = $1`,
		account, s.now(), by, reason); err != nil {
		return err
	}
	for _, q := range []string{
		`DELETE FROM catalogue.sessions WHERE account_id = $1`,
		`DELETE FROM catalogue.login_links WHERE account_id = $1`,
	} {
		if _, err := tx.Exec(ctx, q, account); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// Reinstate lets a suspended person sign in again. A person who is not suspended is left as they are.
func (s *Service) Reinstate(ctx context.Context, account int64) error {
	tag, err := s.pool.Exec(ctx, `UPDATE catalogue.people SET suspended_at = NULL, suspended_by = NULL, suspension_reason = NULL WHERE account_id = $1`, account)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// SetModerator gives or takes away the role of moderator to the person with that email. It is the command
// moderator that calls it: nothing in the site does.
func (s *Service) SetModerator(ctx context.Context, email string, moderator bool) (Profile, error) {
	email, err := CleanEmail(email)
	if err != nil {
		return Profile{}, err
	}
	var account int64
	err = s.pool.QueryRow(ctx, `UPDATE catalogue.people SET moderator = $2 WHERE email = $1 RETURNING account_id`, email, moderator).Scan(&account)
	var pgErr *pgconn.PgError
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return Profile{}, ErrNotFound
	case errors.As(err, &pgErr) && pgErr.Code == checkViolation:
		return Profile{}, ErrSuspended
	case err != nil:
		return Profile{}, err
	}
	return s.Profile(ctx, account)
}

// Moderators are the people who look after the site, by name.
func (s *Service) Moderators(ctx context.Context) ([]Profile, error) {
	rows, err := s.pool.Query(ctx, `SELECT a.id FROM catalogue.people p JOIN catalogue.accounts a ON a.id = p.account_id WHERE p.moderator ORDER BY a.display_name, a.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]Profile, 0, len(ids))
	for _, id := range ids {
		p, err := s.Profile(ctx, id)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}
