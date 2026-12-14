// Package auth is who is asking, for the API that the clients of the catalogue use. A client (the
// intranet of the club is the first) proves who is acting with an assertion that it signs
// (internal/assertion): the issuer, the person, their name, the groups they belong to and the roles they
// have there. The catalogue never calls a client to check a person, and keeps no session of theirs.
//
// The people who registered in the site are the one exception: their browser holds a session cookie, and
// the same API, called from the site itself, knows them by it (WithSite).
package auth

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/cespedes/cuevasysimas/internal/access"
	"github.com/cespedes/cuevasysimas/internal/httpapi"
)

type contextKey string

const userContextKey contextKey = "auth.user"

// ErrInvalidToken is a token that does not hold: it is not an assertion, its signature is wrong, or it has
// expired.
var ErrInvalidToken = errors.New("invalid or expired token")

// AuthenticatedUser is a person that an issuer vouches for, as the catalogue knows them for one request.
type AuthenticatedUser struct {
	// Issuer is who vouches for them and Subject who they are for that issuer, which the catalogue never
	// reads anything from. Name is how the issuer calls them: what is shown as the author of a change.
	Issuer  string
	Subject string
	Name    string
	// Groups are the groups they belong to and Roles what they are in them (admin, board…), as the issuer
	// says them.
	Groups []string
	Roles  []string
	// Trusted says that the issuer is one of those that look after the catalogue.
	Trusted bool
	// Site says that the person registered in the site itself and is known by their session cookie, not by an
	// assertion. They belong to no group: they are a registered person (access.KindRegistered), whom the
	// places that are open to the registered let in.
	Site bool
	// ExpiresAt is when the assertion stops being true.
	ExpiresAt time.Time
}

// IsAdmin reports whether the user is an admin of the catalogue: they hold the role of admin of an issuer that
// is trusted. The admin of another issuer is admin of that organization only.
func (u AuthenticatedUser) IsAdmin() bool { return u.Trusted && u.HasAnyRole("admin") }

// HasAnyRole reports whether the user holds at least one of the given roles.
func (u AuthenticatedUser) HasAnyRole(names ...string) bool {
	for _, want := range names {
		for _, have := range u.Roles {
			if have == want {
				return true
			}
		}
	}
	return false
}

// SessionResolver turns a bearer token into the user it vouches for: internal/assertion is the real one,
// which checks a signature; the tests of the handlers use a fake that keeps tokens in memory.
type SessionResolver interface {
	Authenticate(ctx context.Context, rawToken, ip, userAgent string) (AuthenticatedUser, error)
}

// SiteResolver turns the session cookie of the site into the person it belongs to (a registered person of the
// site, with Site set), or says it is not a session that holds.
type SiteResolver interface {
	AuthenticateSession(ctx context.Context, token string) (AuthenticatedUser, error)
}

// SiteOptions say how the site's sessions are told: the name of the cookie, and the origin of the site
// (https://cuevasysimas.es), which is the only one that may send a request that changes something with it.
type SiteOptions struct {
	Cookie string
	Origin string
}

type Authenticator struct {
	resolver SessionResolver
	site     SiteResolver
	siteOpts SiteOptions
}

func NewAuthenticator(resolver SessionResolver) *Authenticator {
	return &Authenticator{resolver: resolver}
}

// WithSite lets the people of the site use the API from their browser, as the site itself does: with no
// assertion, a request that carries the session cookie is about the person who owns the session. A request
// that changes something has to say, by its Origin (or its Referer), that it comes from the site: a page of
// another site that makes the browser send the cookie is not the person asking.
func (a *Authenticator) WithSite(resolver SiteResolver, opts SiteOptions) *Authenticator {
	a.site, a.siteOpts = resolver, opts
	return a
}

// sameOrigin says whether a request that changes something comes from the site.
func (a *Authenticator) sameOrigin(r *http.Request) bool {
	if origin := r.Header.Get("Origin"); origin != "" {
		return origin == a.siteOpts.Origin
	}
	if referer := r.Header.Get("Referer"); referer != "" {
		u, err := url.Parse(referer)
		return err == nil && u.Scheme+"://"+u.Host == a.siteOpts.Origin
	}
	return false
}

// sessionUser is the person of the session cookie of the request, if it has one and the site is set up: ok is
// whether there is a cookie to look at, and the error says that it does not hold (or that a request that changes
// something does not come from the site).
func (a *Authenticator) sessionUser(r *http.Request) (user AuthenticatedUser, ok bool, err error) {
	if a.site == nil {
		return AuthenticatedUser{}, false, nil
	}
	c, cookieErr := r.Cookie(a.siteOpts.Cookie)
	if cookieErr != nil || c.Value == "" {
		return AuthenticatedUser{}, false, nil
	}
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
	default:
		if !a.sameOrigin(r) {
			return AuthenticatedUser{}, true, ErrCrossOrigin
		}
	}
	user, err = a.site.AuthenticateSession(r.Context(), c.Value)
	if err != nil {
		return AuthenticatedUser{}, true, ErrInvalidToken
	}
	httpapi.SetRequestSubject(r.Context(), user.Issuer+":"+user.Subject)
	return user, true, nil
}

// varyOnCookie says that what is answered depends on the cookie, where the cookie of the site may be used, so that
// nothing that is kept by the way gives one person what is of another.
func (a *Authenticator) varyOnCookie(w http.ResponseWriter) {
	if a.site != nil {
		w.Header().Add("Vary", "Cookie")
	}
}

// ErrCrossOrigin is a request that changes something with the session cookie of the site and does not come from
// the site.
var ErrCrossOrigin = errors.New("a request that changes something must come from the site")

func bearerToken(r *http.Request) string {
	token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return strings.TrimSpace(token)
}

func (a *Authenticator) authenticate(r *http.Request, token string) (AuthenticatedUser, error) {
	user, err := a.resolver.Authenticate(r.Context(), token, httpapi.ClientIP(r), r.UserAgent())
	if err != nil {
		return AuthenticatedUser{}, ErrInvalidToken
	}
	httpapi.SetRequestSubject(r.Context(), user.Issuer+":"+user.Subject)
	return user, nil
}

// RequireAuth rejects the request unless it carries an assertion that holds, or the session of a person of the
// site.
func (a *Authenticator) RequireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a.varyOnCookie(w)
		token := bearerToken(r)
		if token == "" {
			user, has, err := a.sessionUser(r)
			switch {
			case errors.Is(err, ErrCrossOrigin):
				httpapi.WriteError(w, http.StatusForbidden, "forbidden", err.Error())
			case err != nil:
				httpapi.WriteError(w, http.StatusUnauthorized, "unauthorized", "invalid or expired session")
			case !has:
				httpapi.WriteError(w, http.StatusUnauthorized, "unauthorized", "missing bearer token")
			default:
				next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userContextKey, user)))
			}
			return
		}
		user, err := a.authenticate(r, token)
		if err != nil {
			httpapi.WriteError(w, http.StatusUnauthorized, "unauthorized", "invalid or expired token")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userContextKey, user)))
	})
}

// WithViewer is the authentication of a route that answers anybody, and answers more to some: with a bearer
// token the person is resolved as RequireAuth does and the handler finds them (UserFromContext,
// ViewerFromContext); with none the request goes on as anonymous. A token that does not hold is 401, not an
// anonymous request, so that a client never gets the public answer by mistake when its assertion has
// expired. It asks for no group: what each viewer may see is for the handler to ask of the rules
// (access.Rules.Allows), and it must, since nothing here refuses anybody.
func (a *Authenticator) WithViewer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a.varyOnCookie(w)
		token := bearerToken(r)
		if token == "" {
			// A session that does not hold (it has ended) is an anonymous request: the person is told by the
			// page, not by a refusal of what anybody may read.
			if user, has, err := a.sessionUser(r); has && err == nil {
				r = r.WithContext(context.WithValue(r.Context(), userContextKey, user))
			}
			next.ServeHTTP(w, r)
			return
		}
		user, err := a.authenticate(r, token)
		if err != nil {
			httpapi.WriteError(w, http.StatusUnauthorized, "unauthorized", "invalid or expired token")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userContextKey, user)))
	})
}

// RequireRole rejects the request unless the authenticated user holds at least one of the given roles. It
// must run after RequireAuth.
func RequireRole(roles ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			user, ok := UserFromContext(r.Context())
			if !ok || !user.HasAnyRole(roles...) {
				httpapi.WriteError(w, http.StatusForbidden, "forbidden", "insufficient permissions")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// requireGroup rejects the request unless the user belongs to a group: an assertion about somebody who is in
// none is nobody the catalogue's API has anything to say to.
func requireGroup(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, ok := UserFromContext(r.Context())
		if !ok || len(user.Groups) == 0 {
			httpapi.WriteError(w, http.StatusForbidden, "forbidden", "insufficient permissions")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// requireTrusted rejects the request unless the issuer of the user is one of those that look after the
// catalogue.
func requireTrusted(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, ok := UserFromContext(r.Context())
		if !ok || !user.Trusted {
			httpapi.WriteError(w, http.StatusForbidden, "forbidden", "insufficient permissions")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func UserFromContext(ctx context.Context) (AuthenticatedUser, bool) {
	user, ok := ctx.Value(userContextKey).(AuthenticatedUser)
	return user, ok
}

// Protect wraps a handler with authentication and authorization: the assertion has to hold and be about
// somebody who belongs to a group, and, when roles are given too, who holds at least one of them.
func (a *Authenticator) Protect(next http.HandlerFunc, roles ...string) http.Handler {
	var handler http.Handler = next
	if len(roles) > 0 {
		handler = RequireRole(roles...)(handler)
	}
	return a.RequireAuth(requireGroup(handler))
}

// ProtectPeople is Protect for what is open to the people who registered in the site as well as to the
// members of the clients: whoever is known by their session, and whoever an issuer vouches for with a group.
// What each of them may do with a place is for the place to say (guard), as it is for everybody; the routes that
// are not about a place and have no rules of their own (the reference data, the zones that exist) stay for the
// clients.
func (a *Authenticator) ProtectPeople(next http.HandlerFunc, roles ...string) http.Handler {
	var handler http.Handler = next
	if len(roles) > 0 {
		handler = RequireRole(roles...)(handler)
	}
	return a.RequireAuth(requirePerson(handler))
}

// ProtectMembersOrModerators is Protect for what is for the members of the clients and for the moderators of the site, who look
// after the catalogue: whoever belongs to a group, and the person of the site that the catalogue trusts with the role of admin.
// It is for the parts that are not a person's own (the systems of cavities, which join the places of many people), with the
// rules of the places they touch still asked by the route.
func (a *Authenticator) ProtectMembersOrModerators(next http.HandlerFunc, roles ...string) http.Handler {
	var handler http.Handler = next
	if len(roles) > 0 {
		handler = RequireRole(roles...)(handler)
	}
	return a.RequireAuth(requireMemberOrModerator(handler))
}

// requireMemberOrModerator rejects the request unless the user belongs to a group or is a moderator of the site.
func requireMemberOrModerator(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, ok := UserFromContext(r.Context())
		if !ok || (len(user.Groups) == 0 && !(user.Site && user.IsAdmin())) {
			httpapi.WriteError(w, http.StatusForbidden, "forbidden", "insufficient permissions")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// requirePerson rejects the request unless the user is a person of the site or belongs to a group.
func requirePerson(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, ok := UserFromContext(r.Context())
		if !ok || (!user.Site && len(user.Groups) == 0) {
			httpapi.WriteError(w, http.StatusForbidden, "forbidden", "insufficient permissions")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// ProtectTrustedOrModerators is ProtectTrusted that the moderators of the site also pass: the people of a trusted
// issuer who belong to a group (the admins of the clients, with `roles`) and the people of the site who are
// moderators, who are admins of the issuer `cuevasysimas` and in no group. It is for the reference data and the
// zones, which the people who look after the whole catalogue change.
func (a *Authenticator) ProtectTrustedOrModerators(next http.HandlerFunc, roles ...string) http.Handler {
	var handler http.Handler = next
	if len(roles) > 0 {
		handler = RequireRole(roles...)(handler)
	}
	return a.RequireAuth(requireTrustedMemberOrModerator(handler))
}

// requireTrustedMemberOrModerator rejects the request unless the user is of a trusted issuer and belongs to a
// group or is a person of the site (whose roles then say they are a moderator).
func requireTrustedMemberOrModerator(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, ok := UserFromContext(r.Context())
		if !ok || !user.Trusted || (len(user.Groups) == 0 && !user.Site) {
			httpapi.WriteError(w, http.StatusForbidden, "forbidden", "insufficient permissions")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// ProtectTrusted is Protect for what only the people of the trusted issuers may do: the parts of the clients'
// API that have no rules of their own per place (the reference data), which are therefore not for just any
// organization. The roles, if given, are also asked.
func (a *Authenticator) ProtectTrusted(next http.HandlerFunc, roles ...string) http.Handler {
	var handler http.Handler = next
	if len(roles) > 0 {
		handler = RequireRole(roles...)(handler)
	}
	return a.RequireAuth(requireGroup(requireTrusted(handler)))
}

// ViewerOf is the viewer an authenticated user is for the rules of the catalogue.
func ViewerOf(user AuthenticatedUser) access.Viewer {
	return access.Viewer{
		Issuer: user.Issuer, Subject: user.Subject, Name: user.Name, Groups: user.Groups, Roles: user.Roles,
		Trusted: user.Trusted, ExpiresAt: user.ExpiresAt,
	}
}

// SiteUser is the authenticated user that a person of the site is, known by their session: for whoever resolves
// the cookie. Nothing else sets Site, and an assertion never makes a user a person of the site, whatever issuer
// it names.
func SiteUser(viewer access.Viewer) AuthenticatedUser {
	return AuthenticatedUser{
		Issuer: viewer.Issuer, Subject: viewer.Subject, Name: viewer.Name, Groups: viewer.Groups, Roles: viewer.Roles,
		Trusted: viewer.Trusted, Site: true, ExpiresAt: viewer.ExpiresAt,
	}
}

// ViewerFromContext is who is asking, for the question of what they may see: the person the assertion
// vouches for if the request has one, and anonymous otherwise.
func ViewerFromContext(ctx context.Context) access.Viewer {
	if user, ok := UserFromContext(ctx); ok {
		return ViewerOf(user)
	}
	return access.Anonymous()
}
