// Package accounts is who acts on the catalogue of places: its own accounts, which have nothing to do
// with the intranet's table of people. An account is a person (what is shown as the author of a change)
// or a service, a client of the catalogue, of which the intranet of the club is the first. A service is
// registered as an issuer: it vouches for the people it sends (the intranet says "this is the person
// whose subject is X, called Y"), and the account of a person is made the first time they act, linked
// to the identity the issuer knows them by. What the catalogue keeps of who did something is the id of
// an account, a foreign key with a meaning inside the catalogue.
package accounts

import (
	"context"
	"crypto/ed25519"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/cespedes/cuevasysimas/internal/access"
	"github.com/cespedes/cuevasysimas/internal/platform/db"
)

var (
	// ErrUnknownIssuer means the viewer was vouched for by a service the catalogue does not know.
	ErrUnknownIssuer = errors.New("the issuer of the viewer is not a client of the catalogue")
	// ErrBadKey means a public key that is not the 32 bytes of an Ed25519 one.
	ErrBadKey = errors.New("a public key is 32 bytes, an Ed25519 one")
	// ErrNotSignedIn means a viewer with no subject or no name, who cannot have an account.
	ErrNotSignedIn = errors.New("only a viewer with a subject and a name has an account")
)

// Account is whoever acts on the catalogue.
type Account struct {
	ID int64
	// Kind is `person` or `service`.
	Kind string
	// DisplayName is how the account is shown, as the author of a change: for a person, the name the issuer
	// gave the last time they acted.
	DisplayName string
}

type Repository struct {
	pool db.PGX
}

func NewRepository(pool db.PGX) *Repository { return &Repository{pool: pool} }

// Service finds or makes the account of a viewer.
type Service struct {
	repo *Repository
}

func NewService(repo *Repository) *Service { return &Service{repo: repo} }

// Ensure is the account of the viewer, made if it is the first time they act, with the name the issuer
// gives them now (a name that changed is updated). The issuer has to be a client of the catalogue.
func (s *Service) Ensure(ctx context.Context, viewer access.Viewer) (Account, error) {
	name := strings.TrimSpace(viewer.Name)
	if viewer.Subject == "" || name == "" {
		return Account{}, ErrNotSignedIn
	}
	return s.repo.ensure(ctx, viewer.Issuer, viewer.Subject, name)
}

// Of is the account that the issuer knows by that subject, and whether there is one: a person who has
// never acted has none.
func (s *Service) Of(ctx context.Context, issuer, subject string) (Account, bool, error) {
	var a Account
	err := s.repo.pool.QueryRow(ctx, `
		SELECT a.id, a.kind, a.display_name FROM catalogue.account_identities i
		JOIN catalogue.accounts a ON a.id = i.account_id WHERE i.issuer = $1 AND i.subject = $2`,
		issuer, subject).Scan(&a.ID, &a.Kind, &a.DisplayName)
	if errors.Is(err, pgx.ErrNoRows) {
		return Account{}, false, nil
	}
	return a, err == nil, err
}

func (r *Repository) ensure(ctx context.Context, issuer, subject, name string) (Account, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return Account{}, err
	}
	defer tx.Rollback(ctx)
	var known bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM catalogue.issuers WHERE issuer = $1)`, issuer).Scan(&known); err != nil {
		return Account{}, err
	}
	if !known {
		return Account{}, ErrUnknownIssuer
	}
	// Two requests of a person who acts for the first time at once make one account: the second waits for
	// the lock of the identity (two identities may share a lock, which only makes them wait).
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, issuer+"|"+subject); err != nil {
		return Account{}, err
	}
	var a Account
	err = tx.QueryRow(ctx, `
		SELECT a.id, a.kind, a.display_name FROM catalogue.account_identities i
		JOIN catalogue.accounts a ON a.id = i.account_id WHERE i.issuer = $1 AND i.subject = $2`,
		issuer, subject).Scan(&a.ID, &a.Kind, &a.DisplayName)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		if err := tx.QueryRow(ctx, `INSERT INTO catalogue.accounts (kind, display_name) VALUES ('person', $1) RETURNING id, kind, display_name`,
			name).Scan(&a.ID, &a.Kind, &a.DisplayName); err != nil {
			return Account{}, err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO catalogue.account_identities (issuer, subject, account_id) VALUES ($1, $2, $3)`,
			issuer, subject, a.ID); err != nil {
			return Account{}, err
		}
	case err != nil:
		return Account{}, err
	case a.DisplayName != name:
		if _, err := tx.Exec(ctx, `UPDATE catalogue.accounts SET display_name = $2 WHERE id = $1`, a.ID, name); err != nil {
			return Account{}, err
		}
		a.DisplayName = name
	}
	return a, tx.Commit(ctx)
}

// RegisterIssuer registers a client of the catalogue, or changes its key: its service account (made if the
// issuer is new, with the name given) and the public key that it signs its assertions with. It is what
// cmd/issuer does.
func (s *Service) RegisterIssuer(ctx context.Context, issuer, name string, key ed25519.PublicKey) error {
	issuer, name = strings.TrimSpace(issuer), strings.TrimSpace(name)
	if name == "" {
		return errors.New("an issuer needs a name and a display name")
	}
	if !access.ValidIssuerName(issuer) {
		return errors.New("the name of an issuer is letters, digits, dots, dashes and underscores, and starts with a letter or a digit")
	}
	if len(key) != ed25519.PublicKeySize {
		return ErrBadKey
	}
	tx, err := s.repo.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `UPDATE catalogue.issuers SET public_key = $2 WHERE issuer = $1`, issuer, []byte(key))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		var account int64
		if err := tx.QueryRow(ctx, `INSERT INTO catalogue.accounts (kind, display_name) VALUES ('service', $1) RETURNING id`, name).Scan(&account); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO catalogue.issuers (issuer, account_id, public_key) VALUES ($1, $2, $3)`, issuer, account, []byte(key)); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// IssuerInfo is what the catalogue knows of an issuer that can vouch for people: the key it signs with and
// whether it is one of those that look after the catalogue (trusted).
type IssuerInfo struct {
	Key     ed25519.PublicKey
	Trusted bool
}

// Issuer is what the catalogue knows of an issuer, which assertion.Resolver asks for. An issuer that is not
// registered, or has no key yet, is ErrUnknownIssuer.
func (s *Service) Issuer(ctx context.Context, issuer string) (IssuerInfo, error) {
	var key []byte
	var trusted bool
	err := s.repo.pool.QueryRow(ctx, `SELECT public_key, trusted FROM catalogue.issuers WHERE issuer = $1`, issuer).Scan(&key, &trusted)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && len(key) != ed25519.PublicKeySize) {
		return IssuerInfo{}, ErrUnknownIssuer
	}
	if err != nil {
		return IssuerInfo{}, err
	}
	return IssuerInfo{Key: ed25519.PublicKey(key), Trusted: trusted}, nil
}

// IssuerKey is the public key that an issuer signs with. An issuer that is not registered, or has no key yet,
// is ErrUnknownIssuer.
func (s *Service) IssuerKey(ctx context.Context, issuer string) (ed25519.PublicKey, error) {
	info, err := s.Issuer(ctx, issuer)
	return info.Key, err
}

// SetTrusted says whether an issuer is one of those that look after the catalogue (cmd/issuer does it). Its
// people with a group may then use the whole of the clients' API, and its admins and board members moderate.
// An issuer that is not registered is ErrUnknownIssuer.
func (s *Service) SetTrusted(ctx context.Context, issuer string, trusted bool) error {
	tag, err := s.repo.pool.Exec(ctx, `UPDATE catalogue.issuers SET trusted = $2 WHERE issuer = $1`, issuer, trusted)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrUnknownIssuer
	}
	return nil
}
