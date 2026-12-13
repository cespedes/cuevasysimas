package publicsite

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"time"

	"github.com/cespedes/cuevasysimas/internal/httpapi"
	"github.com/cespedes/cuevasysimas/internal/people"
)

// People is what the pages of the accounts ask of the people of the site (people.Service).
type People interface {
	Register(ctx context.Context, name, email, phone string) (people.Registration, error)
	RegistrationStatus(ctx context.Context, token string) (people.Status, error)
	PeekRegistration(ctx context.Context, emailToken string) (string, error)
	CompleteRegistration(ctx context.Context, emailToken, userAgent string) (string, people.Person, error)
	CompleteRegistrationWithCode(ctx context.Context, pageToken, code, userAgent string) (string, people.Person, error)
	CompleteLoginWithCode(ctx context.Context, email, code, userAgent string) (string, people.Person, error)
	RequestLogin(ctx context.Context, email string) error
	PeekLogin(ctx context.Context, token string) (string, error)
	ConsumeLogin(ctx context.Context, token, userAgent string) (string, people.Person, error)
	Authenticate(ctx context.Context, sessionToken string) (people.Person, error)
	Logout(ctx context.Context, sessionToken string) error
	Export(ctx context.Context, p people.Person) (people.Export, error)
	Delete(ctx context.Context, p people.Person) error
	SessionTTL() time.Duration
}

// AccountsOptions say how the accounts of the site work.
type AccountsOptions struct {
	// BotUsername is the Telegram bot that proves phones (without the @), which the registration links to.
	BotUsername string
	// RegistrationOpen says whether new people may register. Signing in is for whoever has an account,
	// whatever this says.
	RegistrationOpen bool
}

var botUsernamePattern = regexp.MustCompile(`^[A-Za-z0-9_]{5,32}$`)

// WithAccounts gives the site the accounts of its people: registering, signing in and the page of the
// account. Without them the site is read only and has no sign in.
func (h *Handler) WithAccounts(p People, opts AccountsOptions) (*Handler, error) {
	if !botUsernamePattern.MatchString(opts.BotUsername) {
		return nil, errors.New("the username of the registration bot must be 5 to 32 letters, digits or underscores, without the @")
	}
	h.people = p
	h.registrationOpen = opts.RegistrationOpen
	h.botUsername = opts.BotUsername
	// Registering and asking for a link to sign in cost an email, so each address has few.
	h.signup = httpapi.NewIPRateLimiter(10, time.Hour)
	h.signin = httpapi.NewIPRateLimiter(20, 15*time.Minute)
	return h, nil
}

const sessionCookie = "cuevasysimas_session"

// SessionCookie is the name of the cookie that holds the session of a person of the site: the API knows them by
// it too (auth.Authenticator.WithSite).
const SessionCookie = sessionCookie

type personKey struct{}

// withPerson finds who is signed in by the cookie of the session and keeps it for the request.
func (h *Handler) withPerson(r *http.Request) *http.Request {
	c, err := r.Cookie(sessionCookie)
	if err != nil || c.Value == "" {
		return r
	}
	p, err := h.people.Authenticate(r.Context(), c.Value)
	if err != nil {
		if !errors.Is(err, people.ErrNotFound) {
			slog.Error("could not look up a session", "error", err)
		}
		return r
	}
	return r.WithContext(context.WithValue(r.Context(), personKey{}, p))
}

func personOf(r *http.Request) (people.Person, bool) {
	p, ok := r.Context().Value(personKey{}).(people.Person)
	return p, ok
}

func (h *Handler) setSession(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: token, Path: "/", MaxAge: int(h.people.SessionTTL() / time.Second),
		HttpOnly: true, Secure: h.base.Scheme == "https", SameSite: http.SameSiteLaxMode,
	})
}

func (h *Handler) clearSession(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: h.base.Scheme == "https", SameSite: http.SameSiteLaxMode,
	})
}

func (h *Handler) registerAccountRoutes(mux *http.ServeMux, host string) {
	if h.people == nil {
		return
	}
	get := func(path string, fn http.HandlerFunc) { mux.Handle("GET "+host+path, h.route(fn, false)) }
	post := func(path string, limiter *httpapi.IPRateLimiter, fn http.HandlerFunc) {
		guarded := h.sameOrigin(fn)
		if limiter != nil {
			guarded = limiter.Limit(guarded).ServeHTTP
		}
		mux.Handle("POST "+host+path, h.route(guarded, false))
	}
	get("/registro", h.registerForm)
	post("/registro", h.signup, h.registerSubmit)
	get("/registro/confirmar", h.confirmPage)
	post("/registro/confirmar", h.signin, h.confirmSubmit)
	post("/registro/codigo", h.signin, h.codeSubmit)
	get("/registro/{token}", h.registrationPage)
	get("/entrar", h.signinForm)
	post("/entrar", h.signin, h.signinSubmit)
	get("/entrar/enlace", h.linkPage)
	post("/entrar/enlace", h.signin, h.linkSubmit)
	post("/entrar/codigo", h.signin, h.signinCodeSubmit)
	get("/cuenta", h.accountPage)
	get("/cuenta/datos.json", h.accountExport)
	get("/cuenta/borrar", h.deletePage)
	post("/cuenta/borrar", nil, h.deleteSubmit)
	post("/salir", nil, h.signOut)
	h.registerEditingRoutes(mux, host)
	h.registerModerationRoutes(mux, host)
}

// sameOrigin refuses a form that was sent from another site: the browser says where it comes from, and
// that has to be this site. The cookie is SameSite=Lax too, so this is a second wall.
func (h *Handler) sameOrigin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ok := false
		if origin := r.Header.Get("Origin"); origin != "" {
			ok = origin == h.base.String()
		} else if ref, err := url.Parse(r.Header.Get("Referer")); err == nil && r.Header.Get("Referer") != "" {
			ok = ref.Scheme == h.base.Scheme && ref.Host == h.base.Host
		}
		if !ok {
			h.message(w, r, http.StatusForbidden, "No se ha podido enviar",
				"El formulario no viene de esta página. Vuelve a abrirla e inténtalo de nuevo.")
			return
		}
		next(w, r)
	}
}

// message is a page that only says something.
func (h *Handler) message(w http.ResponseWriter, r *http.Request, status int, title, text string, details ...string) {
	data := h.newPage(r, title, "", "")
	data.Canonical, data.NoIndex, data.Private = "", true, true
	data.Message, data.Details = text, details
	h.render(w, status, "message", data)
}

func (h *Handler) accountPageData(r *http.Request, title string) page {
	data := h.newPage(r, title, "", "")
	data.Canonical, data.NoIndex, data.Private = "", true, true
	return data
}

// ---- registering

func (h *Handler) registerForm(w http.ResponseWriter, r *http.Request) {
	if !h.registrationOpen {
		h.message(w, r, http.StatusOK, "Registro", "El registro todavía no está abierto.")
		return
	}
	if _, ok := personOf(r); ok {
		http.Redirect(w, r, "/cuenta", http.StatusSeeOther)
		return
	}
	data := h.accountPageData(r, "Registrarse")
	data.Form = map[string]string{}
	h.render(w, http.StatusOK, "register", data)
}

func (h *Handler) registerSubmit(w http.ResponseWriter, r *http.Request) {
	if !h.registrationOpen {
		h.message(w, r, http.StatusForbidden, "Registro", "El registro todavía no está abierto.")
		return
	}
	if err := r.ParseForm(); err != nil {
		h.message(w, r, http.StatusBadRequest, "Registrarse", "No se ha entendido el formulario.")
		return
	}
	form := map[string]string{
		"name": r.PostForm.Get("name"), "email": r.PostForm.Get("email"), "phone": r.PostForm.Get("phone"),
	}
	reg, err := h.people.Register(r.Context(), form["name"], form["email"], form["phone"])
	if err != nil {
		text := ""
		switch {
		case errors.Is(err, people.ErrInvalidName):
			text = "El nombre debe tener entre 2 y 40 caracteres, sin símbolos raros."
		case errors.Is(err, people.ErrInvalidEmail):
			text = "Escribe una dirección de correo válida."
		case errors.Is(err, people.ErrInvalidPhone):
			text = "Escribe un teléfono válido. Si no es de España, con el prefijo: +33 6 12 34 56 78."
		}
		if text == "" {
			slog.Error("could not start a registration", "error", err)
			h.message(w, r, http.StatusInternalServerError, "Registrarse", "Ha habido un problema. Inténtalo de nuevo en unos minutos.")
			return
		}
		data := h.accountPageData(r, "Registrarse")
		data.Form, data.Error = form, text
		h.render(w, http.StatusUnprocessableEntity, "register", data)
		return
	}
	http.Redirect(w, r, "/registro/"+reg.Token, http.StatusSeeOther)
}

// registrationPage is the page that follows: first the way to the bot, and, when the phone is proved, that the
// link has been sent to the email.
func (h *Handler) registrationPage(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	st, err := h.people.RegistrationStatus(r.Context(), token)
	if errors.Is(err, people.ErrNotFound) {
		h.message(w, r, http.StatusNotFound, "Registro", "Este registro no existe o ha caducado.", "Puedes empezar de nuevo.")
		return
	}
	if err != nil {
		slog.Error("could not read a registration", "error", err)
		h.message(w, r, http.StatusInternalServerError, "Registro", "Ha habido un problema. Inténtalo de nuevo en unos minutos.")
		return
	}
	h.renderRegistration(w, r, http.StatusOK, token, st, "")
}

// renderRegistration is the page of a registration: the way to the bot while the phone is not proved, and then
// where the link was sent and the form of the code that the email carries too.
func (h *Handler) renderRegistration(w http.ResponseWriter, r *http.Request, status int, token string, st people.Status, problem string) {
	data := h.accountPageData(r, "Termina tu registro")
	data.Status, data.Token, data.Error = st, token, problem
	data.BotLink, data.BotUsername = "https://t.me/"+h.botUsername, h.botUsername
	data.Refresh = !st.PhoneVerified
	h.render(w, status, "registration", data)
}

// codeSubmit completes a registration with the code of six digits of the email, for whoever reads it on a
// device other than the browser where they began: the page of the registration is where they type it.
func (h *Handler) codeSubmit(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		h.message(w, r, http.StatusBadRequest, "Registro", "No se ha entendido el formulario.")
		return
	}
	token := r.PostForm.Get("token")
	session, _, err := h.people.CompleteRegistrationWithCode(r.Context(), token, r.PostForm.Get("code"), r.UserAgent())
	switch {
	case errors.Is(err, people.ErrWrongCode):
		st, serr := h.people.RegistrationStatus(r.Context(), token)
		if serr != nil {
			h.message(w, r, http.StatusNotFound, "Registro", "Este registro no existe o ha caducado.", "Puedes empezar de nuevo.")
			return
		}
		h.renderRegistration(w, r, http.StatusUnprocessableEntity, token, st, "Ese código no es correcto: son seis dígitos, los del correo.")
	case errors.Is(err, people.ErrNotFound):
		h.message(w, r, http.StatusNotFound, "Registro", "Este registro no existe, ha caducado o se han agotado los intentos con el código.",
			"Si el correo ha llegado, abre su enlace; si no, puedes empezar de nuevo.")
	case errors.Is(err, people.ErrAlreadyRegistered):
		h.message(w, r, http.StatusConflict, "Registro", "Ya hay una cuenta con este correo, este teléfono o esta cuenta de Telegram.", "Entra con ella desde «Entrar».")
	case err != nil:
		slog.Error("could not complete a registration", "error", err)
		h.message(w, r, http.StatusInternalServerError, "Registro", "Ha habido un problema. Inténtalo de nuevo en unos minutos.")
	default:
		h.setSession(w, session)
		http.Redirect(w, r, "/cuenta", http.StatusSeeOther)
	}
}

func (h *Handler) confirmPage(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	name, err := h.people.PeekRegistration(r.Context(), token)
	if errors.Is(err, people.ErrNotFound) {
		h.message(w, r, http.StatusNotFound, "Confirmar el correo", "Este enlace no sirve: ha caducado o ya se usó.", "Si todavía no tienes cuenta, puedes empezar de nuevo.")
		return
	}
	if err != nil {
		slog.Error("could not read a registration", "error", err)
		h.message(w, r, http.StatusInternalServerError, "Confirmar el correo", "Ha habido un problema. Inténtalo de nuevo en unos minutos.")
		return
	}
	data := h.accountPageData(r, "Confirmar el correo")
	data.Token, data.Message = token, name
	data.Action, data.Button = "/registro/confirmar", "Confirmar mi correo y entrar"
	h.render(w, http.StatusOK, "confirm", data)
}

func (h *Handler) confirmSubmit(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		h.message(w, r, http.StatusBadRequest, "Confirmar el correo", "No se ha entendido el formulario.")
		return
	}
	session, _, err := h.people.CompleteRegistration(r.Context(), r.PostForm.Get("token"), r.UserAgent())
	switch {
	case errors.Is(err, people.ErrNotFound):
		h.message(w, r, http.StatusNotFound, "Confirmar el correo", "Este enlace no sirve: ha caducado o ya se usó.")
	case errors.Is(err, people.ErrAlreadyRegistered):
		h.message(w, r, http.StatusConflict, "Confirmar el correo", "Ya hay una cuenta con este correo, este teléfono o esta cuenta de Telegram.", "Entra con ella desde «Entrar».")
	case err != nil:
		slog.Error("could not complete a registration", "error", err)
		h.message(w, r, http.StatusInternalServerError, "Confirmar el correo", "Ha habido un problema. Inténtalo de nuevo en unos minutos.")
	default:
		h.setSession(w, session)
		http.Redirect(w, r, "/cuenta", http.StatusSeeOther)
	}
}

// ---- signing in

func (h *Handler) signinForm(w http.ResponseWriter, r *http.Request) {
	if _, ok := personOf(r); ok {
		http.Redirect(w, r, "/cuenta", http.StatusSeeOther)
		return
	}
	data := h.accountPageData(r, "Entrar")
	data.Form = map[string]string{}
	h.render(w, http.StatusOK, "signin", data)
}

func (h *Handler) signinSubmit(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		h.message(w, r, http.StatusBadRequest, "Entrar", "No se ha entendido el formulario.")
		return
	}
	email := r.PostForm.Get("email")
	if _, err := people.CleanEmail(email); err != nil {
		data := h.accountPageData(r, "Entrar")
		data.Form, data.Error = map[string]string{"email": email}, "Escribe una dirección de correo válida."
		h.render(w, http.StatusUnprocessableEntity, "signin", data)
		return
	}
	// The same answer, and about the same time, whether the address has an account or not: the email is sent
	// (or not) after the page has gone.
	httpapi.Go(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), time.Minute)
		defer cancel()
		if err := h.people.RequestLogin(ctx, email); err != nil {
			slog.Error("could not send a link to sign in", "error", err)
		}
	})
	h.renderLinkSent(w, r, http.StatusOK, email, "")
}

// renderLinkSent is the page that follows asking for a link to sign in. It is the same for an address that has
// an account and one that has not, and has the form of the code that the email carries too.
func (h *Handler) renderLinkSent(w http.ResponseWriter, r *http.Request, status int, email, problem string) {
	data := h.accountPageData(r, "Entrar")
	data.Form, data.Error = map[string]string{"email": email}, problem
	h.render(w, status, "signin_sent", data)
}

// signinCodeSubmit signs a person in with the code of six digits of the email, for whoever reads it on a device
// other than the browser where they asked for it. A code that is wrong, one that has run out of tries and an
// address that has no account all get the same answer.
func (h *Handler) signinCodeSubmit(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		h.message(w, r, http.StatusBadRequest, "Entrar", "No se ha entendido el formulario.")
		return
	}
	email := r.PostForm.Get("email")
	session, _, err := h.people.CompleteLoginWithCode(r.Context(), email, r.PostForm.Get("code"), r.UserAgent())
	switch {
	case errors.Is(err, people.ErrWrongCode), errors.Is(err, people.ErrNotFound):
		h.renderLinkSent(w, r, http.StatusUnprocessableEntity, email,
			"Ese código no sirve: no es correcto, ha caducado o ya se ha usado. Si te has equivocado varias veces, pide un enlace nuevo desde «Entrar».")
	case err != nil:
		slog.Error("could not sign a person in", "error", err)
		h.message(w, r, http.StatusInternalServerError, "Entrar", "Ha habido un problema. Inténtalo de nuevo en unos minutos.")
	default:
		h.setSession(w, session)
		http.Redirect(w, r, "/cuenta", http.StatusSeeOther)
	}
}

func (h *Handler) linkPage(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	name, err := h.people.PeekLogin(r.Context(), token)
	if errors.Is(err, people.ErrNotFound) {
		h.message(w, r, http.StatusNotFound, "Entrar", "Este enlace no sirve: ha caducado o ya se usó.", "Pide uno nuevo desde «Entrar».")
		return
	}
	if err != nil {
		slog.Error("could not read a link to sign in", "error", err)
		h.message(w, r, http.StatusInternalServerError, "Entrar", "Ha habido un problema. Inténtalo de nuevo en unos minutos.")
		return
	}
	data := h.accountPageData(r, "Entrar")
	data.Token, data.Message = token, name
	data.Action, data.Button = "/entrar/enlace", "Entrar en mi cuenta"
	h.render(w, http.StatusOK, "confirm", data)
}

func (h *Handler) linkSubmit(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		h.message(w, r, http.StatusBadRequest, "Entrar", "No se ha entendido el formulario.")
		return
	}
	session, _, err := h.people.ConsumeLogin(r.Context(), r.PostForm.Get("token"), r.UserAgent())
	switch {
	case errors.Is(err, people.ErrNotFound):
		h.message(w, r, http.StatusNotFound, "Entrar", "Este enlace no sirve: ha caducado o ya se usó.", "Pide uno nuevo desde «Entrar».")
	case err != nil:
		slog.Error("could not sign a person in", "error", err)
		h.message(w, r, http.StatusInternalServerError, "Entrar", "Ha habido un problema. Inténtalo de nuevo en unos minutos.")
	default:
		h.setSession(w, session)
		http.Redirect(w, r, "/cuenta", http.StatusSeeOther)
	}
}

func (h *Handler) signOut(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		if err := h.people.Logout(r.Context(), c.Value); err != nil {
			slog.Error("could not end a session", "error", err)
		}
	}
	h.clearSession(w)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// ---- the account

// signedIn is the person of the request, or a redirect to sign in.
func (h *Handler) signedIn(w http.ResponseWriter, r *http.Request) (people.Person, bool) {
	p, ok := personOf(r)
	if !ok {
		http.Redirect(w, r, "/entrar", http.StatusSeeOther)
	}
	return p, ok
}

func (h *Handler) accountPage(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.signedIn(w, r); !ok {
		return
	}
	h.render(w, http.StatusOK, "account", h.accountPageData(r, "Mi cuenta"))
}

func (h *Handler) accountExport(w http.ResponseWriter, r *http.Request) {
	p, ok := h.signedIn(w, r)
	if !ok {
		return
	}
	export, err := h.people.Export(r.Context(), p)
	if err != nil {
		slog.Error("could not export an account", "error", err)
		h.message(w, r, http.StatusInternalServerError, "Mis datos", "Ha habido un problema. Inténtalo de nuevo en unos minutos.")
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="mis-datos-cuevas-y-simas.json"`)
	w.Header().Set("Cache-Control", "private, no-store")
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(export)
}

func (h *Handler) deletePage(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.signedIn(w, r); !ok {
		return
	}
	h.render(w, http.StatusOK, "delete", h.accountPageData(r, "Borrar mi cuenta"))
}

func (h *Handler) deleteSubmit(w http.ResponseWriter, r *http.Request) {
	p, ok := h.signedIn(w, r)
	if !ok {
		return
	}
	if err := h.people.Delete(r.Context(), p); err != nil {
		slog.Error("could not delete an account", "error", err)
		h.message(w, r, http.StatusInternalServerError, "Borrar mi cuenta", "Ha habido un problema. Inténtalo de nuevo en unos minutos.")
		return
	}
	h.clearSession(w)
	r = r.WithContext(context.WithValue(r.Context(), personKey{}, nil))
	h.message(w, r, http.StatusOK, "Cuenta borrada",
		"Tu cuenta se ha borrado: ya no guardamos tu correo, tu teléfono ni tu cuenta de Telegram.",
		"Lo que aportaste a los lugares se conserva, sin tu nombre.")
}
