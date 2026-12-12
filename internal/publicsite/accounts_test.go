package publicsite_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cespedes/cuevasysimas/internal/httpapi"
	"github.com/cespedes/cuevasysimas/internal/people"
	"github.com/cespedes/cuevasysimas/internal/publicsite"
)

type mailbox struct {
	mu   sync.Mutex
	sent []struct{ To, Body string }
}

func (m *mailbox) Send(_ context.Context, to, _, body string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sent = append(m.sent, struct{ To, Body string }{to, body})
	return nil
}

func (m *mailbox) last() (string, string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.sent) == 0 {
		return "", ""
	}
	l := m.sent[len(m.sent)-1]
	return l.To, l.Body
}

func (m *mailbox) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.sent)
}

type site struct {
	t       *testing.T
	h       http.Handler
	people  *people.Service
	mail    *mailbox
	session string // the cookie of the person who is signed in, if any
}

func (e *env) siteWithAccounts(open bool) *site {
	e.t.Helper()
	mail := &mailbox{}
	svc := people.NewService(e.tx, people.Config{SiteURL: siteURL, DefaultCountry: "34"}, mail, nil)
	h, err := publicsite.NewHandler(e.service, siteURL, completeLegal, 0, time.Minute)
	if err != nil {
		e.t.Fatal(err)
	}
	if _, err := h.WithAccounts(svc, publicsite.AccountsOptions{BotUsername: "cuevasysimas_bot", RegistrationOpen: open}); err != nil {
		e.t.Fatal(err)
	}
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)
	return &site{t: e.t, h: mux, people: svc, mail: mail}
}

// do makes a request as the site's person (the cookie, if signed in).
func (s *site) do(method, path string, form url.Values, origin string) *httptest.ResponseRecorder {
	s.t.Helper()
	var body *strings.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	} else {
		body = strings.NewReader("")
	}
	req := httptest.NewRequest(method, "https://"+host+path, body)
	req.RemoteAddr = "192.0.2.1:1234"
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	if s.session != "" {
		req.AddCookie(&http.Cookie{Name: "cuevasysimas_session", Value: s.session})
	}
	rec := httptest.NewRecorder()
	s.h.ServeHTTP(rec, req)
	httpapi.WaitBackground() // what was sent after the page went; the database is one transaction
	return rec
}

func (s *site) post(path string, form url.Values) *httptest.ResponseRecorder {
	return s.do(http.MethodPost, path, form, siteURL)
}

func (s *site) get(path string) *httptest.ResponseRecorder {
	return s.do(http.MethodGet, path, nil, "")
}

// cookie is the session cookie that a response sets, if it does.
func cookie(rec *httptest.ResponseRecorder) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == "cuevasysimas_session" {
			return c
		}
	}
	return nil
}

func tokenAfter(body, marker string) string {
	i := strings.Index(body, marker)
	if i < 0 {
		return ""
	}
	rest := body[i+len(marker):]
	if j := strings.IndexAny(rest, "\n \r\"&"); j >= 0 {
		rest = rest[:j]
	}
	return rest
}

func TestTheSiteHasNoAccountsUnlessItIsGivenThem(t *testing.T) {
	e := newEnv(t)
	h := e.site(completeLegal, 0)
	for _, path := range []string{"/entrar", "/registro", "/cuenta"} {
		if rec := get(h, host, path); rec.Code != http.StatusNotFound {
			t.Errorf("%s with no accounts: %d", path, rec.Code)
		}
	}
	if body := get(h, host, "/").Body.String(); strings.Contains(body, "Entrar") || strings.Contains(body, "/registro") {
		t.Error("the header offers no sign in")
	}
}

func TestRegistrationIsClosedUntilItIsOpened(t *testing.T) {
	e := newEnv(t)
	s := e.siteWithAccounts(false)
	if rec := s.get("/registro"); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "todavía no está abierto") {
		t.Errorf("the form: %d %s", rec.Code, rec.Body.String())
	}
	rec := s.post("/registro", url.Values{"name": {"Ana"}, "email": {"ana@example.com"}, "phone": {"600000000"}})
	if rec.Code != http.StatusForbidden {
		t.Errorf("a post while closed: %d", rec.Code)
	}
	home := s.get("/").Body.String()
	if !strings.Contains(home, `href="/entrar"`) || strings.Contains(home, `href="/registro"`) {
		t.Error("people who have an account can enter, but nobody is offered to register")
	}
}

// The way in, as a browser would walk it, with Telegram done by the service directly.
func TestRegisteringAndSigningIn(t *testing.T) {
	e := newEnv(t)
	s := e.siteWithAccounts(true)
	ctx := context.Background()

	home := s.get("/")
	if body := home.Body.String(); !strings.Contains(body, `href="/entrar"`) || !strings.Contains(body, `href="/registro"`) {
		t.Errorf("the header offers to sign in and to register")
	}
	if home.Header().Get("Cache-Control") != "public, max-age=60, stale-while-revalidate=300" || !strings.Contains(home.Header().Get("Vary"), "Cookie") {
		t.Errorf("an anonymous page can be kept by a cache that varies on the cookie: %q %q", home.Header().Get("Cache-Control"), home.Header().Get("Vary"))
	}
	form := s.get("/registro")
	if form.Code != http.StatusOK || !strings.Contains(form.Body.String(), `name="phone"`) || !strings.Contains(form.Header().Get("Cache-Control"), "no-store") {
		t.Fatalf("the form: %d %q", form.Code, form.Header().Get("Cache-Control"))
	}
	if !strings.Contains(form.Body.String(), `noindex`) {
		t.Error("accounts pages are not indexed")
	}

	// A form from another site, or with no origin, is refused.
	values := url.Values{"name": {"Ana"}, "email": {"Ana@Example.com"}, "phone": {"600 000 000"}}
	for _, origin := range []string{"", "https://evil.example", "null", "http://cuevasysimas.es"} {
		if rec := s.do(http.MethodPost, "/registro", values, origin); rec.Code != http.StatusForbidden {
			t.Errorf("origin %q: %d", origin, rec.Code)
		}
	}
	// What is wrong is said and what was typed is kept.
	bad := s.post("/registro", url.Values{"name": {"Ana"}, "email": {"nope"}, "phone": {"600000000"}})
	if bad.Code != http.StatusUnprocessableEntity || !strings.Contains(bad.Body.String(), "correo válida") || !strings.Contains(bad.Body.String(), `value="Ana"`) {
		t.Errorf("a bad email: %d %s", bad.Code, bad.Body.String())
	}

	rec := s.post("/registro", values)
	if rec.Code != http.StatusSeeOther || !strings.HasPrefix(rec.Header().Get("Location"), "/registro/") {
		t.Fatalf("registering: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	pagePath := rec.Header().Get("Location")

	wait := s.get(pagePath)
	body := wait.Body.String()
	if wait.Code != http.StatusOK || !strings.Contains(body, `href="https://t.me/cuevasysimas_bot"`) || !strings.Contains(body, `http-equiv="refresh"`) {
		t.Fatalf("the page that waits for the phone: %d %s", wait.Code, body)
	}
	if !strings.Contains(wait.Header().Get("Cache-Control"), "no-store") {
		t.Error("the page of a registration is not kept")
	}
	if rec := s.get("/registro/not-a-registration"); rec.Code != http.StatusNotFound {
		t.Errorf("an unknown registration: %d", rec.Code)
	}

	// The bot proves the phone and the email goes out.
	if res, err := s.people.VerifyPhone(ctx, 41, 41, "+34600000000"); err != nil || res != people.PhoneVerified {
		t.Fatalf("phone: %v %v", res, err)
	}
	done := s.get(pagePath).Body.String()
	if !strings.Contains(done, "Mira tu correo") || strings.Contains(done, `http-equiv="refresh"`) || !strings.Contains(done, "a…@example.com") {
		t.Errorf("the page once the phone is proved: %s", done)
	}
	to, mailBody := s.mail.last()
	link := tokenAfter(mailBody, "/registro/confirmar?token=")
	if to != "ana@example.com" || link == "" {
		t.Fatalf("the email: %q %q", to, mailBody)
	}

	// Opening the link only shows a button: a mail program that opens it does not use it up.
	for i := 0; i < 2; i++ {
		page := s.get("/registro/confirmar?token=" + link)
		if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), `name="token" value="`+link+`"`) || cookie(page) != nil {
			t.Fatalf("the confirmation page: %d %s", page.Code, page.Body.String())
		}
	}
	if rec := s.get("/registro/confirmar?token=bad"); rec.Code != http.StatusNotFound {
		t.Errorf("a bad link: %d", rec.Code)
	}
	if rec := s.do(http.MethodPost, "/registro/confirmar", url.Values{"token": {link}}, "https://evil.example"); rec.Code != http.StatusForbidden {
		t.Errorf("confirming from another site: %d", rec.Code)
	}
	confirmed := s.post("/registro/confirmar", url.Values{"token": {link}})
	c := cookie(confirmed)
	if confirmed.Code != http.StatusSeeOther || confirmed.Header().Get("Location") != "/cuenta" || c == nil {
		t.Fatalf("confirming: %d %q", confirmed.Code, confirmed.Header().Get("Location"))
	}
	if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.MaxAge < 29*24*3600 || len(c.Value) < 40 {
		t.Errorf("the cookie: %+v", c)
	}
	if rec := s.post("/registro/confirmar", url.Values{"token": {link}}); rec.Code != http.StatusNotFound {
		t.Errorf("a link is used once: %d", rec.Code)
	}

	// Signed in: the account, and pages that no shared cache keeps.
	s.session = c.Value
	account := s.get("/cuenta")
	if account.Code != http.StatusOK || !strings.Contains(account.Body.String(), "ana@example.com") || !strings.Contains(account.Body.String(), "+34600000000") {
		t.Fatalf("the account: %d %s", account.Code, account.Body.String())
	}
	home = s.get("/")
	if !strings.Contains(home.Body.String(), "Ana") || !strings.Contains(home.Header().Get("Cache-Control"), "no-store") || !strings.Contains(home.Header().Get("Cache-Control"), "private") {
		t.Errorf("the home page of a person: %q", home.Header().Get("Cache-Control"))
	}
	if strings.Contains(home.Body.String(), `href="/entrar"`) {
		t.Error("a person who is in is not offered to sign in")
	}
	if rec := s.get("/registro"); rec.Code != http.StatusSeeOther {
		t.Errorf("registering while in: %d", rec.Code)
	}
	export := s.get("/cuenta/datos.json")
	if export.Code != http.StatusOK || !strings.Contains(export.Header().Get("Content-Disposition"), "attachment") || !strings.Contains(export.Body.String(), `"email": "ana@example.com"`) {
		t.Errorf("the export: %d %s", export.Code, export.Body.String())
	}

	// Signing out needs the origin, ends the session and clears the cookie.
	if rec := s.do(http.MethodPost, "/salir", nil, "https://evil.example"); rec.Code != http.StatusForbidden {
		t.Errorf("signing out from another site: %d", rec.Code)
	}
	out := s.post("/salir", nil)
	if cleared := cookie(out); out.Code != http.StatusSeeOther || cleared == nil || cleared.MaxAge >= 0 {
		t.Errorf("signing out: %d %+v", out.Code, cookie(out))
	}
	if rec := s.get("/cuenta"); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/entrar" {
		t.Errorf("the session is gone: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	s.session = ""
	if rec := s.get("/cuenta"); rec.Code != http.StatusSeeOther {
		t.Errorf("no session: %d", rec.Code)
	}

	// Signing in again: the same answer whether the address has an account or not.
	before := s.mail.count()
	unknown := s.post("/entrar", url.Values{"email": {"nobody@example.com"}})
	known := s.post("/entrar", url.Values{"email": {"ana@example.com"}})
	// The page gives back the address that was typed, for the form of the code, and nothing else differs.
	same := func(rec *httptest.ResponseRecorder, email string) string {
		return strings.ReplaceAll(rec.Body.String(), email, "EMAIL")
	}
	if unknown.Code != known.Code || same(unknown, "nobody@example.com") != same(known, "ana@example.com") || !strings.Contains(known.Body.String(), "Si hay una cuenta") {
		t.Errorf("the answers differ: %d %d", unknown.Code, known.Code)
	}
	if s.mail.count() != before+1 {
		t.Fatalf("one link was sent, to the known address: %d", s.mail.count()-before)
	}
	if bad := s.post("/entrar", url.Values{"email": {"nope"}}); bad.Code != http.StatusUnprocessableEntity {
		t.Errorf("an email that is not one: %d", bad.Code)
	}
	_, linkMail := s.mail.last()
	login := tokenAfter(linkMail, "/entrar/enlace?token=")
	page := s.get("/entrar/enlace?token=" + login)
	if page.Code != http.StatusOK || cookie(page) != nil || !strings.Contains(page.Body.String(), "Entrar en mi cuenta") {
		t.Fatalf("the link page: %d", page.Code)
	}
	in := s.post("/entrar/enlace", url.Values{"token": {login}})
	if cookie(in) == nil || in.Header().Get("Location") != "/cuenta" {
		t.Fatalf("signing in: %d", in.Code)
	}
	if rec := s.post("/entrar/enlace", url.Values{"token": {login}}); rec.Code != http.StatusNotFound {
		t.Errorf("a link is used once: %d", rec.Code)
	}
	s.session = cookie(in).Value

	// Deleting the account: the page asks, the post does it, and nobody can sign in with it any more.
	if page := s.get("/cuenta/borrar"); page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "Sí, borrar") {
		t.Errorf("the page that asks: %d", page.Code)
	}
	del := s.post("/cuenta/borrar", nil)
	if del.Code != http.StatusOK || !strings.Contains(del.Body.String(), "Cuenta borrada") || cookie(del) == nil || cookie(del).MaxAge >= 0 {
		t.Fatalf("deleting: %d %s", del.Code, del.Body.String())
	}
	if strings.Contains(del.Body.String(), "Ana") && strings.Contains(del.Body.String(), `href="/cuenta"`) {
		t.Error("the page that says the account is gone still shows the person in the header")
	}
	before = s.mail.count()
	s.post("/entrar", url.Values{"email": {"ana@example.com"}})
	if s.mail.count() != before {
		t.Error("a link was sent to an account that was deleted")
	}
}

func TestNothingOfAnAccountIsInTheSitemapOrTheRobots(t *testing.T) {
	e := newEnv(t)
	s := e.siteWithAccounts(true)
	if body := s.get("/sitemap.xml").Body.String(); strings.Contains(body, "registro") || strings.Contains(body, "entrar") || strings.Contains(body, "cuenta") {
		t.Errorf("the sitemap: %s", body)
	}
	robots := s.get("/robots.txt").Body.String()
	for _, want := range []string{"Disallow: /registro", "Disallow: /entrar", "Disallow: /cuenta"} {
		if !strings.Contains(robots, want) {
			t.Errorf("robots.txt lacks %q: %s", want, robots)
		}
	}
}

func TestTheRegistrationBotNameIsChecked(t *testing.T) {
	e := newEnv(t)
	h, _ := publicsite.NewHandler(e.service, siteURL, completeLegal, 0, time.Minute)
	for _, bad := range []string{"", "x", "with space", "@cuevas_bot", "a-b-c-d-e"} {
		if _, err := h.WithAccounts(nil, publicsite.AccountsOptions{BotUsername: bad}); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestThePrivacyPolicySaysWhatAnAccountKeeps(t *testing.T) {
	e := newEnv(t)
	with := e.siteWithAccounts(true).get("/privacidad").Body.String()
	for _, want := range []string{"correo electrónico", "teléfono", "Telegram", "cuevasysimas_session", "borrar tu cuenta"} {
		if !strings.Contains(with, want) {
			t.Errorf("the policy of a site with accounts lacks %q", want)
		}
	}
	if strings.Contains(with, "no usa cookies ni guarda datos") {
		t.Error("a site with a session cookie cannot say it has no cookies")
	}
	without := get(e.site(completeLegal, 0), host, "/privacidad").Body.String()
	if strings.Contains(without, "teléfono") || strings.Contains(without, "cuevasysimas_session") {
		t.Error("a site with no accounts says nothing of them")
	}
}

// For whoever reads the email on another device, the page of the registration takes the code of six digits that
// the email carries, and tells how to reach the bot from Telegram itself.
func TestRegisteringWithTheCode(t *testing.T) {
	e := newEnv(t)
	s := e.siteWithAccounts(true)
	rec := s.post("/registro", url.Values{"name": {"Ana"}, "email": {"ana@example.com"}, "phone": {"600000000"}})
	pagePath := rec.Header().Get("Location")
	token := strings.TrimPrefix(pagePath, "/registro/")

	wait := s.get(pagePath).Body.String()
	if !strings.Contains(wait, "@cuevasysimas_bot") || !strings.Contains(wait, "cualquier mensaje") {
		t.Errorf("it says to look for the bot in Telegram and write to it: %s", wait)
	}
	if strings.Contains(wait, `name="code"`) {
		t.Error("no code is asked for before the phone is proved")
	}
	if res, err := s.people.VerifyPhone(context.Background(), 41, 41, "+34600000000"); err != nil || res != people.PhoneVerified {
		t.Fatalf("phone: %v %v", res, err)
	}
	_, body := s.mail.last()
	var code string
	for _, line := range strings.Split(body, "\n") {
		if c, ok := people.CleanCode(line); ok && c == strings.TrimSpace(line) {
			code = c
		}
	}
	if code == "" {
		t.Fatalf("the email has no code: %q", body)
	}
	if page := s.get(pagePath).Body.String(); !strings.Contains(page, `action="/registro/codigo"`) || !strings.Contains(page, `name="code"`) {
		t.Errorf("the page asks for the code: %s", page)
	}

	wrong := "000000"
	if code == wrong {
		wrong = "111111"
	}
	if rec := s.do(http.MethodPost, "/registro/codigo", url.Values{"token": {token}, "code": {code}}, "https://evil.example"); rec.Code != http.StatusForbidden {
		t.Errorf("a code from another site: %d", rec.Code)
	}
	bad := s.post("/registro/codigo", url.Values{"token": {token}, "code": {wrong}})
	if bad.Code != http.StatusUnprocessableEntity || !strings.Contains(bad.Body.String(), "no es correcto") || cookie(bad) != nil {
		t.Errorf("a wrong code: %d %s", bad.Code, bad.Body.String())
	}
	if rec := s.post("/registro/codigo", url.Values{"token": {"nonsense"}, "code": {code}}); rec.Code != http.StatusNotFound {
		t.Errorf("another registration: %d", rec.Code)
	}
	done := s.post("/registro/codigo", url.Values{"token": {token}, "code": {code}})
	c := cookie(done)
	if done.Code != http.StatusSeeOther || done.Header().Get("Location") != "/cuenta" || c == nil || len(c.Value) < 40 {
		t.Fatalf("the right code: %d %q", done.Code, done.Header().Get("Location"))
	}
	if rec := s.post("/registro/codigo", url.Values{"token": {token}, "code": {code}}); rec.Code != http.StatusNotFound {
		t.Errorf("a registration is completed once: %d", rec.Code)
	}
}

// Signing in has the code of six digits too, in the page that follows asking for the link; the answers do not
// tell whether the address has an account.
func TestSigningInWithTheCode(t *testing.T) {
	e := newEnv(t)
	s := e.siteWithAccounts(true)
	ctx := context.Background()
	if _, err := s.people.Register(ctx, "Ana", "ana@example.com", "600000000"); err != nil {
		t.Fatal(err)
	}
	if res, err := s.people.VerifyPhone(ctx, 41, 41, "+34600000000"); err != nil || res != people.PhoneVerified {
		t.Fatalf("phone: %v %v", res, err)
	}
	_, regMail := s.mail.last()
	if _, _, err := s.people.CompleteRegistration(ctx, tokenAfter(regMail, "/registro/confirmar?token="), "test"); err != nil {
		t.Fatal(err)
	}
	sent := s.post("/entrar", url.Values{"email": {"ana@example.com"}})
	if !strings.Contains(sent.Body.String(), `action="/entrar/codigo"`) || !strings.Contains(sent.Body.String(), `name="code"`) ||
		!strings.Contains(sent.Body.String(), `name="email" value="ana@example.com"`) {
		t.Fatalf("the page asks for the code: %s", sent.Body.String())
	}
	_, body := s.mail.last()
	var code string
	for _, line := range strings.Split(body, "\n") {
		if c, ok := people.CleanCode(line); ok && c == strings.TrimSpace(line) {
			code = c
		}
	}
	if code == "" {
		t.Fatalf("the email has no code: %q", body)
	}
	wrong := "000000"
	if code == wrong {
		wrong = "111111"
	}
	if rec := s.do(http.MethodPost, "/entrar/codigo", url.Values{"email": {"ana@example.com"}, "code": {code}}, "https://evil.example"); rec.Code != http.StatusForbidden {
		t.Errorf("a code from another site: %d", rec.Code)
	}
	bad := s.post("/entrar/codigo", url.Values{"email": {"ana@example.com"}, "code": {wrong}})
	none := s.post("/entrar/codigo", url.Values{"email": {"nobody@example.com"}, "code": {wrong}})
	if bad.Code != http.StatusUnprocessableEntity || cookie(bad) != nil || !strings.Contains(bad.Body.String(), "no sirve") {
		t.Errorf("a wrong code: %d %s", bad.Code, bad.Body.String())
	}
	if none.Code != bad.Code || !strings.Contains(none.Body.String(), "no sirve") {
		t.Errorf("an address with no account is answered the same: %d", none.Code)
	}
	done := s.post("/entrar/codigo", url.Values{"email": {"ana@example.com"}, "code": {code}})
	c := cookie(done)
	if done.Code != http.StatusSeeOther || done.Header().Get("Location") != "/cuenta" || c == nil || len(c.Value) < 40 {
		t.Fatalf("the right code: %d %q", done.Code, done.Header().Get("Location"))
	}
	if rec := s.post("/entrar/codigo", url.Values{"email": {"ana@example.com"}, "code": {code}}); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("a code is used once: %d", rec.Code)
	}
}
