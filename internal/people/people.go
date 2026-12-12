// Package people is the people who come in through the site itself: nobody vouches for them, so they
// register and sign in. Registering needs a name, an email and a phone, and proves two things: that the phone
// is theirs (they share their own contact with the project's Telegram bot) and that the email is (a link that
// was sent to it), and only then is the account made. Signing in is a link, sent to the email (and to
// Telegram), that is used once: there are no passwords. A session is an opaque token in a cookie, of which only
// the hash is kept.
//
// The catalogue is the issuer of these people (access.SiteIssuer) and makes an account for each, as it does
// for the people that a client vouches for, so that what a person does is kept in the same way.
package people

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"math/big"
	"net/mail"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/cespedes/cuevasysimas/internal/access"
	"github.com/cespedes/cuevasysimas/internal/platform/db"
)

var (
	ErrInvalidName  = errors.New("a name has between 2 and 40 characters, with no control characters")
	ErrInvalidEmail = errors.New("that is not an email address")
	ErrInvalidPhone = errors.New("that is not a phone number")
	// ErrNotFound is a registration, a link or a session that does not exist, has expired or was used.
	ErrNotFound = errors.New("not found, expired or already used")
	// ErrAlreadyRegistered means the email, the phone or the Telegram account already belongs to a person.
	ErrAlreadyRegistered = errors.New("there is already an account with that email, phone or Telegram account")
	// ErrNotYourContact means the contact that was shared is not the sender's own.
	ErrNotYourContact = errors.New("the contact is not the one of whoever sent it")
)

// DeletedName is what an account that was deleted is called from then on: what it made stays, with no name.
const DeletedName = "Persona eliminada"

// Mailer sends an email.
type Mailer interface {
	Send(ctx context.Context, to, subject, body string) error
}

// Messenger sends a text to a Telegram chat.
type Messenger interface {
	SendText(ctx context.Context, chatID int64, text string) error
}

// Config is what the service needs to know.
type Config struct {
	// SiteURL is the address that the links of the emails and messages start with (https://cuevasysimas.es).
	SiteURL string
	// DefaultCountry is the calling code (digits) of a number that is typed with no prefix: "34" for Spain.
	DefaultCountry string
	// Durations; zero takes the default.
	RegistrationTTL time.Duration // 24 hours
	LoginLinkTTL    time.Duration // 15 minutes
	LoginCooldown   time.Duration // 60 seconds between two links for the same person
	SessionTTL      time.Duration // 30 days after its last use
}

func (c Config) withDefaults() Config {
	if c.RegistrationTTL <= 0 {
		c.RegistrationTTL = 24 * time.Hour
	}
	if c.LoginLinkTTL <= 0 {
		c.LoginLinkTTL = 15 * time.Minute
	}
	if c.LoginCooldown <= 0 {
		c.LoginCooldown = time.Minute
	}
	if c.SessionTTL <= 0 {
		c.SessionTTL = 30 * 24 * time.Hour
	}
	c.SiteURL = strings.TrimRight(c.SiteURL, "/")
	return c
}

// Person is somebody who registered.
type Person struct {
	AccountID   int64
	Subject     string
	DisplayName string
	Email       string
	Phone       string
	CreatedAt   time.Time
	// Moderator is somebody who looks after the site (migration 00006, the command moderator).
	Moderator bool
}

// Viewer is the person for the rules of the catalogue: somebody with an account that belongs to no group, which
// is what a registered person is (access.KindRegistered). A moderator is, besides, one of the catalogue's own
// admins: the site is its own trusted issuer, and they hold its role of admin, which is what moderating is
// (access.Viewer.Moderator).
func (p Person) Viewer() access.Viewer {
	v := access.Viewer{Issuer: access.SiteIssuer, Subject: p.Subject, Name: p.DisplayName}
	if p.Moderator {
		v.Trusted, v.Roles = true, []string{access.RoleAdmin}
	}
	return v
}

type Service struct {
	pool      db.PGX
	cfg       Config
	mail      Mailer
	messenger Messenger
	now       func() time.Time
}

// NewService makes the service. The messenger may be nil: then nothing is sent to Telegram but the replies of
// the bot itself.
func NewService(pool db.PGX, cfg Config, mail Mailer, messenger Messenger) *Service {
	return &Service{pool: pool, cfg: cfg.withDefaults(), mail: mail, messenger: messenger, now: time.Now}
}

// token is 256 random bits as text, and hash is what is kept of it: whoever reads the database cannot use it.
func newToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func hash(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// codeDigits is the length of the code that completes a registration, and codeAttempts how many wrong ones a
// registration takes before it only completes with the link in the email.
const (
	codeDigits   = 6
	codeAttempts = 5
)

// newCode is a code of six digits, as text.
func newCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

// hashCode is what is kept of the code of a registration; the id is in it so that two registrations with the
// same code do not show it.
func hashCode(registrationID int64, code string) []byte {
	return hash(fmt.Sprintf("%d:%s", registrationID, code))
}

// CleanCode is the code that a person typed, with the spaces taken out, and whether it is six digits.
func CleanCode(input string) (string, bool) {
	code := strings.Join(strings.Fields(input), "")
	if len(code) != codeDigits {
		return "", false
	}
	for _, r := range code {
		if r < '0' || r > '9' {
			return "", false
		}
	}
	return code, true
}

// CleanName is a name as it is kept: with the spaces trimmed, 2 to 40 characters and no control character.
func CleanName(s string) (string, error) {
	s = strings.Join(strings.Fields(s), " ")
	if n := utf8.RuneCountInString(s); n < 2 || n > 40 {
		return "", ErrInvalidName
	}
	for _, r := range s {
		if unicode.IsControl(r) || r == '<' || r == '>' {
			return "", ErrInvalidName
		}
	}
	return s, nil
}

// CleanEmail is an address as it is kept: lower case, one address with nothing else in it.
func CleanEmail(s string) (string, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" || len(s) > 254 || strings.ContainsAny(s, "\r\n") {
		return "", ErrInvalidEmail
	}
	a, err := mail.ParseAddress(s)
	if err != nil || a.Address != s || !strings.Contains(s[strings.LastIndex(s, "@"):], ".") {
		return "", ErrInvalidEmail
	}
	return s, nil
}

// Registration is what a person is given when they start to register: a token that is the address of the
// page that follows and is also what the link that opens the bot carries.
type Registration struct {
	Token string
}

// Register starts a registration. It checks the three data and keeps them, and says nothing of whether the
// email or the phone already belong to somebody: that is told only to whoever proves they are the owner.
func (s *Service) Register(ctx context.Context, name, email, phone string) (Registration, error) {
	name, err := CleanName(name)
	if err != nil {
		return Registration{}, err
	}
	if email, err = CleanEmail(email); err != nil {
		return Registration{}, err
	}
	digits, ok := NormalizePhone(phone, s.cfg.DefaultCountry)
	if !ok {
		return Registration{}, ErrInvalidPhone
	}
	token, err := newToken()
	if err != nil {
		return Registration{}, err
	}
	now := s.now()
	s.cleanup(ctx, now)
	if _, err := s.pool.Exec(ctx, `
		INSERT INTO catalogue.registrations (token_hash, display_name, email, phone, created_at, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6)`,
		hash(token), name, email, digits, now, now.Add(s.cfg.RegistrationTTL)); err != nil {
		return Registration{}, err
	}
	return Registration{Token: token}, nil
}

// cleanup deletes what expired a day ago. It does not matter if it fails.
func (s *Service) cleanup(ctx context.Context, now time.Time) {
	cutoff := now.Add(-24 * time.Hour)
	for _, q := range []string{
		`DELETE FROM catalogue.registrations WHERE expires_at < $1`,
		`DELETE FROM catalogue.login_links WHERE expires_at < $1`,
		`DELETE FROM catalogue.sessions WHERE expires_at < $1`,
	} {
		_, _ = s.pool.Exec(ctx, q, cutoff)
	}
}

// Status is what the page that follows a registration says.
type Status struct {
	DisplayName string
	// EmailHint is the address with most of it hidden, so that the page can say where the link went.
	EmailHint string
	// PhoneVerified is true once the bot has the phone, and then the link has been sent to the email.
	PhoneVerified bool
}

func hintOf(email string) string {
	at := strings.LastIndex(email, "@")
	if at < 1 {
		return ""
	}
	return email[:1] + "…" + email[at:]
}

// RegistrationStatus is the state of a registration that was started, by the token of its page.
func (s *Service) RegistrationStatus(ctx context.Context, pageToken string) (Status, error) {
	var st Status
	var email string
	var verified *time.Time
	err := s.pool.QueryRow(ctx, `
		SELECT display_name, email, phone_verified_at FROM catalogue.registrations
		WHERE token_hash = $1 AND expires_at > $2`, hash(pageToken), s.now()).Scan(&st.DisplayName, &email, &verified)
	if errors.Is(err, pgx.ErrNoRows) {
		return Status{}, ErrNotFound
	}
	if err != nil {
		return Status{}, err
	}
	st.EmailHint = hintOf(email)
	st.PhoneVerified = verified != nil
	return st, nil
}

// PhoneResult is what came of a contact being shared with the bot.
type PhoneResult int

const (
	// PhoneNoRegistration: no registration is waiting for that phone.
	PhoneNoRegistration PhoneResult = iota
	// PhoneNotYours: the contact is not the sender's own, which is refused.
	PhoneNotYours
	// PhoneTaken: a person already has an account with that phone or that Telegram account.
	PhoneTaken
	// PhoneVerified: the phone is proved and the link has been sent to the email.
	PhoneVerified
)

// VerifyPhone is a contact that came to the bot: the sender (Telegram user) shared a phone, and contactUserID
// is the user that the contact says it belongs to. It is accepted only if that is the sender, and it proves the
// phone of the registration that is waiting for it (the latest, if several are): the bot needs no more than
// the contact, so whoever writes to it, however they got there, can share it. Then the link to confirm the
// email is sent, to the email of that registration.
func (s *Service) VerifyPhone(ctx context.Context, senderID, contactUserID int64, contactPhone string) (PhoneResult, error) {
	if contactUserID != senderID {
		return PhoneNotYours, nil
	}
	phone, ok := NormalizePhone(contactPhone, "")
	if !ok {
		return PhoneNoRegistration, nil
	}
	now := s.now()
	var id int64
	var email string
	err := s.pool.QueryRow(ctx, `
		SELECT id, email FROM catalogue.registrations
		WHERE phone = $1 AND expires_at > $2 AND phone_verified_at IS NULL
		ORDER BY created_at DESC LIMIT 1`, phone, now).Scan(&id, &email)
	if errors.Is(err, pgx.ErrNoRows) {
		return PhoneNoRegistration, nil
	}
	if err != nil {
		return 0, err
	}
	var taken bool
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM catalogue.people WHERE phone = $1 OR telegram_user_id = $2)`,
		phone, senderID).Scan(&taken); err != nil {
		return 0, err
	}
	if taken {
		return PhoneTaken, nil
	}
	token, err := newToken()
	if err != nil {
		return 0, err
	}
	// The link is sent first: if it cannot be, the phone is not marked and the person can share it again.
	code, err := newCode()
	if err != nil {
		return 0, err
	}
	link := s.cfg.SiteURL + "/registro/confirmar?token=" + token
	if err := s.mail.Send(ctx, email, "Confirma tu correo en Cuevas y simas",
		"Hola.\n\nPara terminar de registrarte en Cuevas y simas, confirma tu correo en este enlace:\n\n"+link+
			"\n\nEn lugar de usar el enlace, puedes escribir este código en la página del registro:\n\n"+code+
			"\n\nCaduca en "+humanDuration(s.cfg.RegistrationTTL)+". Si no has sido tú, ignora este mensaje.\n"); err != nil {
		return 0, fmt.Errorf("send the confirmation: %w", err)
	}
	if _, err := s.pool.Exec(ctx, `
		UPDATE catalogue.registrations SET phone_verified_at = $2, telegram_user_id = $3, email_token_hash = $4,
			code_hash = $5, code_attempts = 0
		WHERE id = $1`, id, now, senderID, hash(token), hashCode(id, code)); err != nil {
		return 0, err
	}
	return PhoneVerified, nil
}

func humanDuration(d time.Duration) string {
	switch {
	case d >= 48*time.Hour:
		return fmt.Sprintf("%d días", int(d.Hours()/24))
	case d >= 2*time.Hour:
		return fmt.Sprintf("%d horas", int(d.Hours()))
	case d >= 2*time.Minute:
		return fmt.Sprintf("%d minutos", int(d.Minutes()))
	}
	return "unos instantes"
}

// PeekRegistration says whether a link to confirm an email can still be used, so that the page that asks for
// the confirmation does not offer one that cannot. It consumes nothing.
func (s *Service) PeekRegistration(ctx context.Context, emailToken string) (string, error) {
	var name string
	err := s.pool.QueryRow(ctx, `
		SELECT display_name FROM catalogue.registrations
		WHERE email_token_hash = $1 AND expires_at > $2 AND phone_verified_at IS NOT NULL`,
		hash(emailToken), s.now()).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	return name, err
}

const (
	uniqueViolation = "23505"
	checkViolation  = "23514"
)

// CompleteRegistration is the person confirming their email: the account is made and the person is signed in,
// with a session whose token is answered. The registration is used up.
func (s *Service) CompleteRegistration(ctx context.Context, emailToken, userAgent string) (string, Person, error) {
	return s.complete(ctx, `email_token_hash = $1`, hash(emailToken), userAgent)
}

// ErrWrongCode is a code that does not complete the registration it was given for.
var ErrWrongCode = errors.New("wrong code")

// CompleteRegistrationWithCode is the same, with the code of six digits that the email carries and the token of
// the page of the registration, for a person who read the email elsewhere. A wrong code is ErrWrongCode and
// counts as a try: a registration takes a few (ErrNotFound after them, as for one that is not there), and then
// only the link completes it.
func (s *Service) CompleteRegistrationWithCode(ctx context.Context, pageToken, code, userAgent string) (string, Person, error) {
	code, ok := CleanCode(code)
	if !ok {
		return "", Person{}, ErrWrongCode
	}
	// The try is counted before the code is compared, in one statement, so that guesses made at the same time
	// are counted too.
	var id int64
	var kept []byte
	err := s.pool.QueryRow(ctx, `
		UPDATE catalogue.registrations SET code_attempts = code_attempts + 1
		WHERE token_hash = $1 AND expires_at > $2 AND phone_verified_at IS NOT NULL AND code_hash IS NOT NULL
			AND code_attempts < $3
		RETURNING id, code_hash`, hash(pageToken), s.now(), codeAttempts).Scan(&id, &kept)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", Person{}, ErrNotFound
	}
	if err != nil {
		return "", Person{}, err
	}
	if subtle.ConstantTimeCompare(kept, hashCode(id, code)) != 1 {
		return "", Person{}, ErrWrongCode
	}
	return s.complete(ctx, `id = $1`, id, userAgent)
}

// complete makes the account of the registration that `where` picks out of those whose phone is proved and
// have not expired (where has the one parameter $1, which is arg).
func (s *Service) complete(ctx context.Context, where string, arg any, userAgent string) (string, Person, error) {
	now := s.now()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", Person{}, err
	}
	defer tx.Rollback(ctx)
	var id int64
	var name, email, phone string
	var telegramUser int64
	err = tx.QueryRow(ctx, `
		SELECT id, display_name, email, phone, telegram_user_id FROM catalogue.registrations
		WHERE `+where+` AND expires_at > $2 AND phone_verified_at IS NOT NULL FOR UPDATE`,
		arg, now).Scan(&id, &name, &email, &phone, &telegramUser)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", Person{}, ErrNotFound
	}
	if err != nil {
		return "", Person{}, err
	}
	p := Person{DisplayName: name, Email: email, Phone: phone, CreatedAt: now}
	if err := tx.QueryRow(ctx, `INSERT INTO catalogue.accounts (kind, display_name) VALUES ('person', $1) RETURNING id`, name).Scan(&p.AccountID); err != nil {
		return "", Person{}, err
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO catalogue.people (account_id, email, phone, telegram_user_id, created_at) VALUES ($1, $2, $3, $4, $5)
		RETURNING subject::text`, p.AccountID, email, phone, telegramUser, now).Scan(&p.Subject)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation {
		return "", Person{}, ErrAlreadyRegistered
	}
	if err != nil {
		return "", Person{}, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO catalogue.account_identities (issuer, subject, account_id) VALUES ($1, $2, $3)`,
		access.SiteIssuer, p.Subject, p.AccountID); err != nil {
		return "", Person{}, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM catalogue.registrations WHERE id = $1`, id); err != nil {
		return "", Person{}, err
	}
	session, err := s.newSession(ctx, tx, p.AccountID, userAgent, now)
	if err != nil {
		return "", Person{}, err
	}
	return session, p, tx.Commit(ctx)
}

func (s *Service) newSession(ctx context.Context, q db.PGX, accountID int64, userAgent string, now time.Time) (string, error) {
	token, err := newToken()
	if err != nil {
		return "", err
	}
	if len(userAgent) > 300 {
		userAgent = userAgent[:300]
	}
	if _, err := q.Exec(ctx, `
		INSERT INTO catalogue.sessions (token_hash, account_id, user_agent, created_at, last_used_at, expires_at)
		VALUES ($1, $2, $3, $4, $4, $5)`, hash(token), accountID, strings.ToValidUTF8(userAgent, ""), now, now.Add(s.cfg.SessionTTL)); err != nil {
		return "", err
	}
	return token, nil
}

const personColumns = `a.id, p.subject::text, a.display_name, p.email, p.phone, p.created_at, p.moderator`

func scanPerson(row pgx.Row, p *Person) error {
	return row.Scan(&p.AccountID, &p.Subject, &p.DisplayName, &p.Email, &p.Phone, &p.CreatedAt, &p.Moderator)
}

// RequestLogin sends a link to sign in to the person who has that email, by email and by Telegram. It does
// nothing for an address that has no account, and for a person who was sent one a minute ago, and says
// which it was to nobody: the caller answers the same in every case.
func (s *Service) RequestLogin(ctx context.Context, email string) error {
	email, err := CleanEmail(email)
	if err != nil {
		return nil
	}
	now := s.now()
	var p Person
	var chat int64
	err = scanPerson(s.pool.QueryRow(ctx, `SELECT `+personColumns+` FROM catalogue.people p JOIN catalogue.accounts a ON a.id = p.account_id
		WHERE p.email = $1 AND p.suspended_at IS NULL`, email), &p)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var recent bool
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM catalogue.login_links WHERE account_id = $1 AND created_at > $2)`,
		p.AccountID, now.Add(-s.cfg.LoginCooldown)).Scan(&recent); err != nil {
		return err
	}
	if recent {
		return nil
	}
	if err := s.pool.QueryRow(ctx, `SELECT telegram_user_id FROM catalogue.people WHERE account_id = $1`, p.AccountID).Scan(&chat); err != nil {
		return err
	}
	token, err := newToken()
	if err != nil {
		return err
	}
	code, err := newCode()
	if err != nil {
		return err
	}
	if _, err := s.pool.Exec(ctx, `
		INSERT INTO catalogue.login_links (token_hash, account_id, created_at, expires_at, code_hash) VALUES ($1, $2, $3, $4, $5)`,
		hash(token), p.AccountID, now, now.Add(s.cfg.LoginLinkTTL), hashCode(p.AccountID, code)); err != nil {
		return err
	}
	link := s.cfg.SiteURL + "/entrar/enlace?token=" + token
	body := "Hola, " + p.DisplayName + ".\n\nPara entrar en Cuevas y simas usa este enlace:\n\n" + link +
		"\n\nEn lugar de usar el enlace, puedes escribir este código en la página donde pediste entrar:\n\n" + code +
		"\n\nSirven una sola vez y caducan en " + humanDuration(s.cfg.LoginLinkTTL) + ". Si no lo has pedido tú, ignora este mensaje.\n"
	mailErr := s.mail.Send(ctx, p.Email, "Tu enlace para entrar en Cuevas y simas", body)
	if s.messenger != nil {
		if err := s.messenger.SendText(ctx, chat, body); err != nil && mailErr != nil {
			return fmt.Errorf("send the link: %w", errors.Join(mailErr, err))
		}
	}
	return mailErr
}

// PeekLogin says whether a link to sign in can still be used. It consumes nothing: mail programs open the
// links they find, and that must not use one up.
func (s *Service) PeekLogin(ctx context.Context, token string) (string, error) {
	var name string
	err := s.pool.QueryRow(ctx, `
		SELECT a.display_name FROM catalogue.login_links l JOIN catalogue.accounts a ON a.id = l.account_id
		WHERE l.token_hash = $1 AND l.used_at IS NULL AND l.expires_at > $2`, hash(token), s.now()).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	return name, err
}

// ConsumeLogin uses a link to sign in, once, and answers the token of a new session.
func (s *Service) ConsumeLogin(ctx context.Context, token, userAgent string) (string, Person, error) {
	return s.consumeLogin(ctx, `token_hash = $1`, hash(token), userAgent)
}

// CompleteLoginWithCode is the same, with the code of six digits that the email carries and the address it was
// sent to, for a person who read it elsewhere. The code is that of the latest link of the person. A wrong one is
// ErrWrongCode and counts as a try: a link takes a few (and then it is ErrNotFound, as when there is no account
// or no link, so that nobody learns from the answer which addresses have one), and only the link itself signs
// in after that.
func (s *Service) CompleteLoginWithCode(ctx context.Context, email, code, userAgent string) (string, Person, error) {
	email, err := CleanEmail(email)
	if err != nil {
		return "", Person{}, ErrNotFound
	}
	code, ok := CleanCode(code)
	if !ok {
		return "", Person{}, ErrWrongCode
	}
	// The try is counted before the code is compared, in one statement, so that guesses made at the same time
	// are counted too.
	var id, account int64
	var kept []byte
	err = s.pool.QueryRow(ctx, `
		UPDATE catalogue.login_links SET code_attempts = code_attempts + 1
		WHERE id = (SELECT l.id FROM catalogue.login_links l JOIN catalogue.people p ON p.account_id = l.account_id
			WHERE p.email = $1 AND p.suspended_at IS NULL AND l.used_at IS NULL AND l.expires_at > $2
				AND l.code_hash IS NOT NULL
			ORDER BY l.created_at DESC LIMIT 1)
			AND code_attempts < $3
		RETURNING id, account_id, code_hash`, email, s.now(), codeAttempts).Scan(&id, &account, &kept)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", Person{}, ErrNotFound
	}
	if err != nil {
		return "", Person{}, err
	}
	if subtle.ConstantTimeCompare(kept, hashCode(account, code)) != 1 {
		return "", Person{}, ErrWrongCode
	}
	return s.consumeLogin(ctx, `id = $1`, id, userAgent)
}

// consumeLogin uses the link that `where` picks (with the one parameter $1, which is arg), once.
func (s *Service) consumeLogin(ctx context.Context, where string, arg any, userAgent string) (string, Person, error) {
	now := s.now()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", Person{}, err
	}
	defer tx.Rollback(ctx)
	var account int64
	err = tx.QueryRow(ctx, `
		UPDATE catalogue.login_links SET used_at = $2
		WHERE `+where+` AND used_at IS NULL AND expires_at > $2 RETURNING account_id`, arg, now).Scan(&account)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", Person{}, ErrNotFound
	}
	if err != nil {
		return "", Person{}, err
	}
	var p Person
	if err := scanPerson(tx.QueryRow(ctx, `SELECT `+personColumns+` FROM catalogue.people p JOIN catalogue.accounts a ON a.id = p.account_id
		WHERE p.account_id = $1 AND p.suspended_at IS NULL`, account), &p); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", Person{}, ErrNotFound // Suspended since the link was sent.
		}
		return "", Person{}, err
	}
	session, err := s.newSession(ctx, tx, account, userAgent, now)
	if err != nil {
		return "", Person{}, err
	}
	return session, p, tx.Commit(ctx)
}

// Authenticate is the person a session token belongs to. Using it renews it, at most once a minute.
func (s *Service) Authenticate(ctx context.Context, token string) (Person, error) {
	now := s.now()
	var p Person
	var lastUsed time.Time
	err := s.pool.QueryRow(ctx, `
		SELECT `+personColumns+`, s.last_used_at FROM catalogue.sessions s
		JOIN catalogue.people p ON p.account_id = s.account_id JOIN catalogue.accounts a ON a.id = p.account_id
		WHERE s.token_hash = $1 AND s.expires_at > $2 AND p.suspended_at IS NULL`, hash(token), now).
		Scan(&p.AccountID, &p.Subject, &p.DisplayName, &p.Email, &p.Phone, &p.CreatedAt, &p.Moderator, &lastUsed)
	if errors.Is(err, pgx.ErrNoRows) {
		return Person{}, ErrNotFound
	}
	if err != nil {
		return Person{}, err
	}
	if now.Sub(lastUsed) > time.Minute {
		_, _ = s.pool.Exec(ctx, `UPDATE catalogue.sessions SET last_used_at = $2, expires_at = $3 WHERE token_hash = $1`,
			hash(token), now, now.Add(s.cfg.SessionTTL))
	}
	return p, nil
}

// SessionTTL is how long a session lasts after its last use.
func (s *Service) SessionTTL() time.Duration { return s.cfg.SessionTTL }

// Logout ends a session. One that does not exist is no error.
func (s *Service) Logout(ctx context.Context, token string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM catalogue.sessions WHERE token_hash = $1`, hash(token))
	return err
}

// Export is everything that is kept of a person, for them to take with them.
type Export struct {
	Name         string    `json:"name"`
	Email        string    `json:"email"`
	Phone        string    `json:"phone"`
	RegisteredAt time.Time `json:"registered_at"`
	Sessions     int       `json:"open_sessions"`
}

// Export gives what is kept of the person.
func (s *Service) Export(ctx context.Context, p Person) (Export, error) {
	e := Export{Name: p.DisplayName, Email: p.Email, Phone: "+" + p.Phone, RegisteredAt: p.CreatedAt}
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM catalogue.sessions WHERE account_id = $1 AND expires_at > $2`, p.AccountID, s.now()).Scan(&e.Sessions)
	return e, err
}

// Delete removes what identifies a person: their email, phone and Telegram account, their sessions and
// their identity. The account stays, with no name, because what they made is kept and says who made it by
// that id; nothing in it leads back to them.
func (s *Service) Delete(ctx context.Context, p Person) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	for _, q := range []string{
		`DELETE FROM catalogue.sessions WHERE account_id = $1`,
		`DELETE FROM catalogue.login_links WHERE account_id = $1`,
		`DELETE FROM catalogue.account_identities WHERE account_id = $1`,
		`DELETE FROM catalogue.people WHERE account_id = $1`,
	} {
		if _, err := tx.Exec(ctx, q, p.AccountID); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE catalogue.accounts SET display_name = $2 WHERE id = $1`, p.AccountID, DeletedName); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
