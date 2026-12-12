package people_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cespedes/cuevasysimas/internal/access"
	"github.com/cespedes/cuevasysimas/internal/accounts"
	"github.com/cespedes/cuevasysimas/internal/people"
	"github.com/cespedes/cuevasysimas/internal/testutil"
)

type sentMail struct{ To, Subject, Body string }

type fakeMail struct {
	mu   sync.Mutex
	sent []sentMail
	fail bool
}

func (m *fakeMail) Send(_ context.Context, to, subject, body string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail {
		return errors.New("smtp down")
	}
	m.sent = append(m.sent, sentMail{to, subject, body})
	return nil
}

func (m *fakeMail) last() sentMail {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.sent) == 0 {
		return sentMail{}
	}
	return m.sent[len(m.sent)-1]
}

func (m *fakeMail) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.sent)
}

type fakeTelegram struct{ texts map[int64][]string }

func (f *fakeTelegram) SendText(_ context.Context, chat int64, text string) error {
	f.texts[chat] = append(f.texts[chat], text)
	return nil
}

type env struct {
	t    *testing.T
	svc  *people.Service
	mail *fakeMail
	tg   *fakeTelegram
	now  *time.Time
	ctx  context.Context
}

// newEnv makes a service on a transaction whose clock the test moves.
func newEnv(t *testing.T) *env {
	t.Helper()
	tx := testutil.NewTx(t)
	e := &env{t: t, mail: &fakeMail{}, tg: &fakeTelegram{texts: map[int64][]string{}}, ctx: context.Background()}
	now := time.Now()
	e.now = &now
	e.svc = people.NewService(tx, people.Config{SiteURL: "https://example.test", DefaultCountry: "34"}, e.mail, e.tg)
	people.SetClock(e.svc, func() time.Time { return *e.now })
	return e
}

// codeIn is the code of six digits that the email of a registration carries, alone on a line.
func codeIn(body string) string {
	for _, line := range strings.Split(body, "\n") {
		if code, ok := people.CleanCode(line); ok && code == strings.TrimSpace(line) {
			return code
		}
	}
	return ""
}

func tokenIn(body, marker string) string {
	i := strings.Index(body, marker)
	if i < 0 {
		return ""
	}
	rest := body[i+len(marker):]
	if j := strings.IndexAny(rest, "\n \r"); j >= 0 {
		rest = rest[:j]
	}
	return rest
}

// register walks a person up to the phone being proved and returns the token of the email link.
func (e *env) verified(name, email, phone string, chat int64) (people.Registration, string) {
	e.t.Helper()
	reg, err := e.svc.Register(e.ctx, name, email, phone)
	if err != nil {
		e.t.Fatalf("register: %v", err)
	}
	digits, _ := people.NormalizePhone(phone, "34")
	res, err := e.svc.VerifyPhone(e.ctx, chat, chat, "+"+digits)
	if err != nil || res != people.PhoneVerified {
		e.t.Fatalf("verify phone: %v %v", res, err)
	}
	return reg, tokenIn(e.mail.last().Body, "/registro/confirmar?token=")
}

func TestNormalizePhone(t *testing.T) {
	for in, want := range map[string]string{
		"600 000 000":       "34600000000",
		"600-000-000":       "34600000000",
		"+34 600 000 000":   "34600000000",
		"0034600000000":     "34600000000",
		"+44 7911 123456":   "447911123456",
		"(91) 123 45 67":    "34911234567",
		"34600000000":       "34600000000", // already with its prefix: too long to be national
		"+1 (202) 555 0173": "12025550173",
	} {
		if got, ok := people.NormalizePhone(in, "34"); !ok || got != want {
			t.Errorf("NormalizePhone(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	for _, bad := range []string{"", "abc", "600 000 00a", "12345", "+1234567890123456", "600;000", "6"} {
		if got, ok := people.NormalizePhone(bad, "34"); ok {
			t.Errorf("NormalizePhone(%q) = %q, accepted", bad, got)
		}
	}
	if got, ok := people.NormalizePhone("600000000", ""); !ok || got != "600000000" {
		t.Errorf("with no default country the digits are kept: %q %v", got, ok)
	}
}

func TestCleanNameAndEmail(t *testing.T) {
	if n, err := people.CleanName("  Ana \n  María "); err != nil || n != "Ana María" {
		t.Errorf("name: %q %v", n, err)
	}
	for _, bad := range []string{"", "A", strings.Repeat("a", 41), "Ana\x00", "<b>Ana</b>"} {
		if _, err := people.CleanName(bad); err == nil {
			t.Errorf("name %q accepted", bad)
		}
	}
	if e, err := people.CleanEmail(" Ana@Example.COM "); err != nil || e != "ana@example.com" {
		t.Errorf("email: %q %v", e, err)
	}
	for _, bad := range []string{"", "ana", "ana@", "@example.com", "ana@example", "Ana <ana@example.com>", "a@b.c\r\nBcc: x@y.z", "ana@example.com, bob@example.com"} {
		if _, err := people.CleanEmail(bad); err == nil {
			t.Errorf("email %q accepted", bad)
		}
	}
}

// The whole way in: the registration, the phone through the bot, the email by a link, and then a session.
func TestRegistrationEndToEnd(t *testing.T) {
	e := newEnv(t)
	reg, err := e.svc.Register(e.ctx, "Ana", "Ana@Example.com", "600 000 000")
	if err != nil {
		t.Fatal(err)
	}
	st, err := e.svc.RegistrationStatus(e.ctx, reg.Token)
	if err != nil || st.PhoneVerified || st.DisplayName != "Ana" || st.EmailHint != "a…@example.com" {
		t.Fatalf("status: %+v %v", st, err)
	}
	if _, err := e.svc.RegistrationStatus(e.ctx, "nonsense"); !errors.Is(err, people.ErrNotFound) {
		t.Errorf("an unknown page: %v", err)
	}

	// The bot needs nothing but the contact. One that is not the sender's is refused whatever it says, and a
	// phone that no registration is waiting for proves nothing.
	if res, _ := e.svc.VerifyPhone(e.ctx, 77, 88, "+34600000000"); res != people.PhoneNotYours {
		t.Errorf("somebody else's contact: %v", res)
	}
	if res, _ := e.svc.VerifyPhone(e.ctx, 77, 77, "+34 611111111"); res != people.PhoneNoRegistration {
		t.Errorf("another phone: %v", res)
	}
	if res, _ := e.svc.VerifyPhone(e.ctx, 77, 77, "not a phone"); res != people.PhoneNoRegistration {
		t.Errorf("not a phone: %v", res)
	}
	if e.mail.count() != 0 {
		t.Fatal("nothing is sent until the phone is proved")
	}
	// Telegram gives the number with or without a plus.
	if res, err := e.svc.VerifyPhone(e.ctx, 77, 77, "34600000000"); err != nil || res != people.PhoneVerified {
		t.Fatalf("verify: %v %v", res, err)
	}
	mail := e.mail.last()
	if mail.To != "ana@example.com" || !strings.Contains(mail.Body, "https://example.test/registro/confirmar?token=") {
		t.Fatalf("the confirmation: %+v", mail)
	}
	if st, _ := e.svc.RegistrationStatus(e.ctx, reg.Token); !st.PhoneVerified {
		t.Error("the page says the phone is proved")
	}
	token := tokenIn(mail.Body, "token=")
	if name, err := e.svc.PeekRegistration(e.ctx, token); err != nil || name != "Ana" {
		t.Fatalf("peek: %q %v", name, err)
	}
	// Looking does not use it up.
	if _, err := e.svc.PeekRegistration(e.ctx, token); err != nil {
		t.Fatalf("peek again: %v", err)
	}

	session, person, err := e.svc.CompleteRegistration(e.ctx, token, "Agent/1.0")
	if err != nil {
		t.Fatal(err)
	}
	if person.DisplayName != "Ana" || person.Email != "ana@example.com" || person.Phone != "34600000000" || person.Subject == "" {
		t.Errorf("the person: %+v", person)
	}
	if v := person.Viewer(); v.Issuer != access.SiteIssuer || v.Subject != person.Subject || len(v.Groups) != 0 || v.KindAt(time.Now()) != access.KindRegistered {
		t.Errorf("the viewer: %+v", v)
	}
	if _, _, err := e.svc.CompleteRegistration(e.ctx, token, ""); !errors.Is(err, people.ErrNotFound) {
		t.Errorf("a registration is used once: %v", err)
	}
	if got, err := e.svc.Authenticate(e.ctx, session); err != nil || got.AccountID != person.AccountID {
		t.Fatalf("authenticate: %+v %v", got, err)
	}
	if _, err := e.svc.Authenticate(e.ctx, "not a session"); !errors.Is(err, people.ErrNotFound) {
		t.Errorf("a bad session: %v", err)
	}
}

func TestTheAccountIsLikeTheOnesOfTheClients(t *testing.T) {
	tx := testutil.NewTx(t)
	mail := &fakeMail{}
	svc := people.NewService(tx, people.Config{SiteURL: "https://example.test", DefaultCountry: "34"}, mail, nil)
	svc.Register(context.Background(), "Ana", "ana@example.com", "600000000")
	if res, err := svc.VerifyPhone(context.Background(), 5, 5, "34600000000"); err != nil || res != people.PhoneVerified {
		t.Fatal(res, err)
	}
	_, person, err := svc.CompleteRegistration(context.Background(), tokenIn(mail.last().Body, "token="), "")
	if err != nil {
		t.Fatal(err)
	}
	acct, ok, err := accounts.NewService(accounts.NewRepository(tx)).Of(context.Background(), access.SiteIssuer, person.Subject)
	if err != nil || !ok || acct.ID != person.AccountID || acct.Kind != "person" || acct.DisplayName != "Ana" {
		t.Fatalf("the account: %+v %v %v", acct, ok, err)
	}
	// And the catalogue is an issuer that no assertion can claim to be: it has no key.
	if _, err := accounts.NewService(accounts.NewRepository(tx)).IssuerKey(context.Background(), access.SiteIssuer); !errors.Is(err, accounts.ErrUnknownIssuer) {
		t.Errorf("an assertion of the catalogue's own issuer must never be accepted: %v", err)
	}
}

func TestRegistrationRefusesWhatIsWrong(t *testing.T) {
	e := newEnv(t)
	if _, err := e.svc.Register(e.ctx, "A", "ana@example.com", "600000000"); !errors.Is(err, people.ErrInvalidName) {
		t.Errorf("name: %v", err)
	}
	if _, err := e.svc.Register(e.ctx, "Ana", "ana", "600000000"); !errors.Is(err, people.ErrInvalidEmail) {
		t.Errorf("email: %v", err)
	}
	if _, err := e.svc.Register(e.ctx, "Ana", "ana@example.com", "abc"); !errors.Is(err, people.ErrInvalidPhone) {
		t.Errorf("phone: %v", err)
	}
}

func TestAnExpiredRegistrationIsGone(t *testing.T) {
	e := newEnv(t)
	reg, _ := e.svc.Register(e.ctx, "Ana", "ana@example.com", "600000000")
	*e.now = e.now.Add(25 * time.Hour)
	if _, err := e.svc.RegistrationStatus(e.ctx, reg.Token); !errors.Is(err, people.ErrNotFound) {
		t.Errorf("status: %v", err)
	}
	if res, err := e.svc.VerifyPhone(e.ctx, 1, 1, "34600000000"); err != nil || res != people.PhoneNoRegistration {
		t.Errorf("an expired registration waits for no phone: %v %v", res, err)
	}
}

// A phone or a Telegram account that already has an account is told so, to its owner, who proved it; and the
// email link cannot make a second account either.
func TestNobodyRegistersTwice(t *testing.T) {
	e := newEnv(t)
	_, token := e.verified("Ana", "ana@example.com", "600000000", 5)
	if _, _, err := e.svc.CompleteRegistration(e.ctx, token, ""); err != nil {
		t.Fatal(err)
	}
	// The same phone again, from the same Telegram account.
	e.svc.Register(e.ctx, "Ana otra vez", "otra@example.com", "600000000")
	if res, _ := e.svc.VerifyPhone(e.ctx, 5, 5, "34600000000"); res != people.PhoneTaken {
		t.Errorf("a phone that has an account: %v", res)
	}
	// Another phone but the same email: it is told when the email is confirmed, to whoever has the mailbox.
	e.svc.Register(e.ctx, "Ana tres", "ana@example.com", "611111111")
	if res, err := e.svc.VerifyPhone(e.ctx, 6, 6, "34611111111"); err != nil || res != people.PhoneVerified {
		t.Fatal(res, err)
	}
	if _, _, err := e.svc.CompleteRegistration(e.ctx, tokenIn(e.mail.last().Body, "token="), ""); !errors.Is(err, people.ErrAlreadyRegistered) {
		t.Errorf("an email that has an account: %v", err)
	}
}

func TestTheConfirmationNeedsTheMailToGoOut(t *testing.T) {
	e := newEnv(t)
	e.svc.Register(e.ctx, "Ana", "ana@example.com", "600000000")
	e.mail.fail = true
	if _, err := e.svc.VerifyPhone(e.ctx, 5, 5, "34600000000"); err == nil {
		t.Fatal("the phone cannot be proved if the link cannot be sent")
	}
	e.mail.fail = false
	if res, err := e.svc.VerifyPhone(e.ctx, 5, 5, "34600000000"); err != nil || res != people.PhoneVerified {
		t.Errorf("shared again: %v %v", res, err)
	}
}

func TestSigningIn(t *testing.T) {
	e := newEnv(t)
	_, token := e.verified("Ana", "ana@example.com", "600000000", 5)
	_, person, err := e.svc.CompleteRegistration(e.ctx, token, "")
	if err != nil {
		t.Fatal(err)
	}
	before := e.mail.count()

	// Nobody is told whether an address is known.
	for _, email := range []string{"nobody@example.com", "not an email", ""} {
		if err := e.svc.RequestLogin(e.ctx, email); err != nil {
			t.Errorf("%q: %v", email, err)
		}
	}
	if e.mail.count() != before {
		t.Fatal("a link was sent to an address with no account")
	}

	if err := e.svc.RequestLogin(e.ctx, " ANA@example.com "); err != nil {
		t.Fatal(err)
	}
	mail := e.mail.last()
	if mail.To != "ana@example.com" || e.mail.count() != before+1 {
		t.Fatalf("the link: %+v", mail)
	}
	if len(e.tg.texts[5]) != 1 || !strings.Contains(e.tg.texts[5][0], "/entrar/enlace?token=") {
		t.Errorf("the link also goes to Telegram: %v", e.tg.texts)
	}
	link := tokenIn(mail.Body, "/entrar/enlace?token=")

	// A second request a few seconds later sends nothing.
	if err := e.svc.RequestLogin(e.ctx, "ana@example.com"); err != nil || e.mail.count() != before+1 {
		t.Errorf("the cooldown: %v %d", err, e.mail.count())
	}

	if name, err := e.svc.PeekLogin(e.ctx, link); err != nil || name != "Ana" {
		t.Fatalf("peek: %q %v", name, err)
	}
	session, got, err := e.svc.ConsumeLogin(e.ctx, link, "Agent/2.0")
	if err != nil || got.AccountID != person.AccountID {
		t.Fatalf("consume: %+v %v", got, err)
	}
	if _, err := e.svc.Authenticate(e.ctx, session); err != nil {
		t.Errorf("the session: %v", err)
	}
	if _, _, err := e.svc.ConsumeLogin(e.ctx, link, ""); !errors.Is(err, people.ErrNotFound) {
		t.Errorf("a link is used once: %v", err)
	}

	// After the cooldown a new one comes, and it expires.
	*e.now = e.now.Add(2 * time.Minute)
	if err := e.svc.RequestLogin(e.ctx, "ana@example.com"); err != nil || e.mail.count() != before+2 {
		t.Fatalf("a new link: %v %d", err, e.mail.count())
	}
	link = tokenIn(e.mail.last().Body, "/entrar/enlace?token=")
	*e.now = e.now.Add(16 * time.Minute)
	if _, err := e.svc.PeekLogin(e.ctx, link); !errors.Is(err, people.ErrNotFound) {
		t.Errorf("an expired link: %v", err)
	}
	if _, _, err := e.svc.ConsumeLogin(e.ctx, link, ""); !errors.Is(err, people.ErrNotFound) {
		t.Errorf("an expired link is not used: %v", err)
	}
}

func TestSessions(t *testing.T) {
	e := newEnv(t)
	_, token := e.verified("Ana", "ana@example.com", "600000000", 5)
	session, _, err := e.svc.CompleteRegistration(e.ctx, token, "")
	if err != nil {
		t.Fatal(err)
	}
	// It slides with use: used after 20 days it lasts 30 more.
	*e.now = e.now.Add(20 * 24 * time.Hour)
	if _, err := e.svc.Authenticate(e.ctx, session); err != nil {
		t.Fatal(err)
	}
	*e.now = e.now.Add(25 * 24 * time.Hour)
	if _, err := e.svc.Authenticate(e.ctx, session); err != nil {
		t.Errorf("renewed by use: %v", err)
	}
	*e.now = e.now.Add(31 * 24 * time.Hour)
	if _, err := e.svc.Authenticate(e.ctx, session); !errors.Is(err, people.ErrNotFound) {
		t.Errorf("expired: %v", err)
	}
	// Logging out ends it, and doing so twice is fine.
	_, token = e.verified("Bea", "bea@example.com", "622222222", 6)
	session, _, _ = e.svc.CompleteRegistration(e.ctx, token, "")
	if err := e.svc.Logout(e.ctx, session); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Authenticate(e.ctx, session); !errors.Is(err, people.ErrNotFound) {
		t.Errorf("logged out: %v", err)
	}
	if err := e.svc.Logout(e.ctx, session); err != nil {
		t.Errorf("twice: %v", err)
	}
}

func TestExportAndDelete(t *testing.T) {
	e := newEnv(t)
	_, token := e.verified("Ana", "ana@example.com", "600000000", 5)
	session, person, _ := e.svc.CompleteRegistration(e.ctx, token, "")
	exp, err := e.svc.Export(e.ctx, person)
	if err != nil || exp.Email != "ana@example.com" || exp.Phone != "+34600000000" || exp.Sessions != 1 || exp.Name != "Ana" {
		t.Fatalf("export: %+v %v", exp, err)
	}
	if err := e.svc.Delete(e.ctx, person); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Authenticate(e.ctx, session); !errors.Is(err, people.ErrNotFound) {
		t.Errorf("the session is gone: %v", err)
	}
	if err := e.svc.RequestLogin(e.ctx, "ana@example.com"); err != nil {
		t.Fatal(err)
	}
	// The same email, phone and Telegram account can register again.
	_, token = e.verified("Ana", "ana@example.com", "600000000", 5)
	if _, _, err := e.svc.CompleteRegistration(e.ctx, token, ""); err != nil {
		t.Errorf("registering again: %v", err)
	}
}

// The email carries a code of six digits too, which completes the registration from the page where it began, for
// whoever reads the mail elsewhere. A wrong one is a try, and a registration takes a few; the link still works.
func TestRegistrationWithTheCode(t *testing.T) {
	e := newEnv(t)
	reg, link := e.verified("Ana", "ana@example.com", "600000000", 5)
	code := codeIn(e.mail.last().Body)
	if code == "" {
		t.Fatalf("the email has no code: %q", e.mail.last().Body)
	}
	wrong := "000000"
	if code == wrong {
		wrong = "111111"
	}
	// Not six digits is refused without counting as a try, and spaces do not matter.
	for _, bad := range []string{"", "12345", "1234567", "12345a", wrong[:3] + "-" + wrong[3:]} {
		if _, _, err := e.svc.CompleteRegistrationWithCode(e.ctx, reg.Token, bad, ""); !errors.Is(err, people.ErrWrongCode) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	// It needs the page of the registration, and a registration that is not there is not found.
	if _, _, err := e.svc.CompleteRegistrationWithCode(e.ctx, "nonsense", code, ""); !errors.Is(err, people.ErrNotFound) {
		t.Errorf("another page: %v", err)
	}
	for i := 0; i < 4; i++ {
		if _, _, err := e.svc.CompleteRegistrationWithCode(e.ctx, reg.Token, wrong, ""); !errors.Is(err, people.ErrWrongCode) {
			t.Fatalf("try %d: %v", i, err)
		}
	}
	session, person, err := e.svc.CompleteRegistrationWithCode(e.ctx, reg.Token, code[:3]+" "+code[3:], "test")
	if err != nil || session == "" || person.Email != "ana@example.com" {
		t.Fatalf("the right code after four wrong ones: %q %+v %v", session, person, err)
	}
	if _, _, err := e.svc.CompleteRegistrationWithCode(e.ctx, reg.Token, code, ""); !errors.Is(err, people.ErrNotFound) {
		t.Errorf("a registration is used up: %v", err)
	}
	if _, _, err := e.svc.CompleteRegistration(e.ctx, link, ""); !errors.Is(err, people.ErrNotFound) {
		t.Errorf("and so is its link: %v", err)
	}

	// After the tries the code is no good, even the right one, and the link of the email completes it.
	reg, link = e.verified("Beto", "beto@example.com", "611111111", 6)
	code = codeIn(e.mail.last().Body)
	wrong = "000000"
	if code == wrong {
		wrong = "111111"
	}
	for i := 0; i < 5; i++ {
		e.svc.CompleteRegistrationWithCode(e.ctx, reg.Token, wrong, "")
	}
	if _, _, err := e.svc.CompleteRegistrationWithCode(e.ctx, reg.Token, code, ""); !errors.Is(err, people.ErrNotFound) {
		t.Errorf("after five wrong codes: %v", err)
	}
	if _, _, err := e.svc.CompleteRegistration(e.ctx, link, ""); err != nil {
		t.Errorf("the link still completes it: %v", err)
	}
}

// Nobody has a code before the phone is proved: there is nothing to guess.
func TestNoCodeBeforeThePhone(t *testing.T) {
	e := newEnv(t)
	reg, _ := e.svc.Register(e.ctx, "Ana", "ana@example.com", "600000000")
	if _, _, err := e.svc.CompleteRegistrationWithCode(e.ctx, reg.Token, "123456", ""); !errors.Is(err, people.ErrNotFound) {
		t.Errorf("a registration with no phone proved: %v", err)
	}
}

// The email of a sign-in carries the code of six digits too, which signs in from the page where it was asked for.
// It is the code of the latest link, a wrong one is a try, and the answer for an address that has no account is
// the one for a link that ran out of tries.
func TestSigningInWithTheCode(t *testing.T) {
	e := newEnv(t)
	_, token := e.verified("Ana", "ana@example.com", "600000000", 5)
	_, person, err := e.svc.CompleteRegistration(e.ctx, token, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.svc.RequestLogin(e.ctx, "ana@example.com"); err != nil {
		t.Fatal(err)
	}
	code := codeIn(e.mail.last().Body)
	if code == "" || len(e.tg.texts[5]) != 1 || !strings.Contains(e.tg.texts[5][0], code) {
		t.Fatalf("the code is in the email and in Telegram: %q %v", code, e.tg.texts)
	}
	wrong := "000000"
	if code == wrong {
		wrong = "111111"
	}
	for _, bad := range []string{"", "12345", "12345a"} {
		if _, _, err := e.svc.CompleteLoginWithCode(e.ctx, "ana@example.com", bad, ""); !errors.Is(err, people.ErrWrongCode) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if _, _, err := e.svc.CompleteLoginWithCode(e.ctx, "nobody@example.com", code, ""); !errors.Is(err, people.ErrNotFound) {
		t.Errorf("an address with no account: %v", err)
	}
	if _, _, err := e.svc.CompleteLoginWithCode(e.ctx, "not an email", code, ""); !errors.Is(err, people.ErrNotFound) {
		t.Errorf("not an address: %v", err)
	}
	for i := 0; i < 4; i++ {
		if _, _, err := e.svc.CompleteLoginWithCode(e.ctx, "ana@example.com", wrong, ""); !errors.Is(err, people.ErrWrongCode) {
			t.Fatalf("try %d: %v", i, err)
		}
	}
	session, got, err := e.svc.CompleteLoginWithCode(e.ctx, " ANA@example.com ", code[:3]+" "+code[3:], "Agent/2.0")
	if err != nil || got.AccountID != person.AccountID {
		t.Fatalf("the right code after four wrong ones: %+v %v", got, err)
	}
	if _, err := e.svc.Authenticate(e.ctx, session); err != nil {
		t.Errorf("the session: %v", err)
	}
	if _, _, err := e.svc.CompleteLoginWithCode(e.ctx, "ana@example.com", code, ""); !errors.Is(err, people.ErrNotFound) {
		t.Errorf("a code is used once: %v", err)
	}

	// After five wrong ones the code is no good, and a new link has a new code.
	*e.now = e.now.Add(2 * time.Minute)
	if err := e.svc.RequestLogin(e.ctx, "ana@example.com"); err != nil {
		t.Fatal(err)
	}
	first := codeIn(e.mail.last().Body)
	wrong = "000000"
	if first == wrong {
		wrong = "111111"
	}
	for i := 0; i < 5; i++ {
		e.svc.CompleteLoginWithCode(e.ctx, "ana@example.com", wrong, "")
	}
	if _, _, err := e.svc.CompleteLoginWithCode(e.ctx, "ana@example.com", first, ""); !errors.Is(err, people.ErrNotFound) {
		t.Errorf("after five wrong codes: %v", err)
	}
	link := tokenIn(e.mail.last().Body, "/entrar/enlace?token=")
	if _, _, err := e.svc.ConsumeLogin(e.ctx, link, ""); err != nil {
		t.Errorf("the link still signs in: %v", err)
	}
	*e.now = e.now.Add(2 * time.Minute)
	if err := e.svc.RequestLogin(e.ctx, "ana@example.com"); err != nil {
		t.Fatal(err)
	}
	second := codeIn(e.mail.last().Body)
	if _, _, err := e.svc.CompleteLoginWithCode(e.ctx, "ana@example.com", second, ""); err != nil {
		t.Errorf("a new link has a new code: %v", err)
	}

	// An expired code is no good either.
	*e.now = e.now.Add(2 * time.Minute)
	if err := e.svc.RequestLogin(e.ctx, "ana@example.com"); err != nil {
		t.Fatal(err)
	}
	late := codeIn(e.mail.last().Body)
	*e.now = e.now.Add(16 * time.Minute)
	if _, _, err := e.svc.CompleteLoginWithCode(e.ctx, "ana@example.com", late, ""); !errors.Is(err, people.ErrNotFound) {
		t.Errorf("an expired code: %v", err)
	}
}
