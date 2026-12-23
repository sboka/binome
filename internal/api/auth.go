package api

import (
	"context"
	"crypto/subtle"
	"net"
	"net/http"
	"net/url"
	"strings"

	"binome/internal/db"
	"binome/internal/model"
)

type contextKey string

const (
	tokenContextKey contextKey = "binome_api_token"
)

// AuthOptions configures AuthMiddleware.
type AuthOptions struct {
	Username     string    // Optional static Basic Auth username (from AUTH_USER / -auth-user)
	Password     string    // Optional static Basic Auth password (from AUTH_PASSWORD / -auth-pass)
	Store        *db.Store // Token and DB-managed admin credential store
	UseStoreAuth bool      // Verify Basic Auth against the store's bcrypt admin hash when Password == ""
}

// TokenFromContext extracts an authenticated APIToken from the request context, or nil if none.
func TokenFromContext(ctx context.Context) *model.APIToken {
	if val, ok := ctx.Value(tokenContextKey).(*model.APIToken); ok {
		return val
	}
	if p := model.PrincipalFrom(ctx); p != nil && p.Token != nil {
		return p.Token
	}
	return nil
}

// BasicAuthMiddleware provides backwards-compatible HTTP Basic Authentication.
func BasicAuthMiddleware(username, password string, next http.Handler) http.Handler {
	return AuthMiddleware(username, password, nil, next)
}

// AuthMiddleware unifies API token authentication and HTTP Basic Auth.
// If username & password are provided, Basic Auth checks them in constant time;
// otherwise if AuthMiddlewareWithOptions has UseStoreAuth=true, Basic Auth is verified
// against the store's bcrypt admin hash.
func AuthMiddleware(username, password string, store *db.Store, next http.Handler) http.Handler {
	return AuthMiddlewareWithOptions(AuthOptions{
		Username: username,
		Password: password,
		Store:    store,
	}, next)
}

// AuthMiddlewareWithOptions is the full-featured authentication middleware:
//  1. /api/health is always unauthenticated (container liveness probes).
//  2. If a Bearer token or ?token= query parameter is present, it is validated against the store.
//  3. Otherwise, if static Basic Auth (Username+Password) or DB-backed admin auth (UseStoreAuth)
//     is enabled, valid HTTP Basic credentials are required.
//  4. Every authenticated request receives a *model.Principal on its context for scope checks
//     and audit attribution.
func AuthMiddlewareWithOptions(opts AuthOptions, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/health" {
			next.ServeHTTP(w, r)
			return
		}

		clientIP := ClientIPFromRequest(r)

		// 1. Check for API Bearer token in header or ?token= query parameter
		rawToken := ""
		authHeader := r.Header.Get("Authorization")
		if strings.HasPrefix(authHeader, "Bearer ") {
			rawToken = strings.TrimPrefix(authHeader, "Bearer ")
		} else if strings.HasPrefix(authHeader, "bearer ") {
			rawToken = strings.TrimPrefix(authHeader, "bearer ")
		}
		if rawToken == "" {
			rawToken = r.URL.Query().Get("token")
		}

		if rawToken != "" && opts.Store != nil {
			tok, err := opts.Store.ValidateToken(rawToken)
			if err != nil {
				http.Error(w, "Unauthorized: Invalid, expired, or revoked API token", http.StatusUnauthorized)
				return
			}
			p := &model.Principal{
				Kind:     model.PrincipalToken,
				Name:     tok.Name,
				Token:    tok,
				ClientIP: clientIP,
			}
			ctx := context.WithValue(r.Context(), tokenContextKey, tok)
			ctx = model.WithPrincipal(ctx, p)
			next.ServeHTTP(w, r.WithContext(ctx))
			return
		}

		// 2. Fall back to HTTP Basic Authentication (env credentials or DB bootstrap hash)
		if opts.Username != "" && opts.Password != "" {
			u, p, ok := r.BasicAuth()
			if !ok || subtle.ConstantTimeCompare([]byte(u), []byte(opts.Username)) != 1 ||
				subtle.ConstantTimeCompare([]byte(p), []byte(opts.Password)) != 1 {
				challengeBasicAuth(w)
				return
			}
			ctx := model.WithPrincipal(r.Context(), &model.Principal{
				Kind:     model.PrincipalAdmin,
				Name:     u,
				ClientIP: clientIP,
			})
			next.ServeHTTP(w, r.WithContext(ctx))
			return
		}

		if opts.UseStoreAuth && opts.Store != nil {
			u, p, ok := r.BasicAuth()
			if !ok || !opts.Store.VerifyAdminCredentials(u, p) {
				challengeBasicAuth(w)
				return
			}
			ctx := model.WithPrincipal(r.Context(), &model.Principal{
				Kind:     model.PrincipalAdmin,
				Name:     u,
				ClientIP: clientIP,
			})
			next.ServeHTTP(w, r.WithContext(ctx))
			return
		}

		// 3. Open access (AUTH_DISABLED=true or test server without auth middleware)
		name := "open"
		if remoteUser := strings.TrimSpace(r.Header.Get("X-Forwarded-User")); remoteUser != "" {
			name = remoteUser
		} else if remoteUser := strings.TrimSpace(r.Header.Get("Remote-User")); remoteUser != "" {
			name = remoteUser
		}
		ctx := model.WithPrincipal(r.Context(), &model.Principal{
			Kind:     model.PrincipalAnonymous,
			Name:     name,
			ClientIP: clientIP,
		})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func challengeBasicAuth(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", `Basic realm="Binôme Restricted Access"`)
	http.Error(w, "Unauthorized: Valid credentials required", http.StatusUnauthorized)
}

// RequireScope verifies that if the request was authenticated with an API Token,
// the token possesses the specified scope (or ScopeAdmin). Returns true if authorized.
func RequireScope(w http.ResponseWriter, r *http.Request, scope string) bool {
	return RequireAnyScope(w, r, scope)
}

// RequireAnyScope verifies that if the request was authenticated with an API Token,
// the token possesses at least one of the specified scopes (or ScopeAdmin).
func RequireAnyScope(w http.ResponseWriter, r *http.Request, scopes ...string) bool {
	if tok := TokenFromContext(r.Context()); tok != nil {
		for _, sc := range scopes {
			if tok.HasPermission(sc) {
				return true
			}
		}
		http.Error(w, "Forbidden: Token lacks required permission scope '"+strings.Join(scopes, "' or '")+"'", http.StatusForbidden)
		return false
	}
	return true
}

// ClientIPFromRequest extracts the caller IP address for audit records.
func ClientIPFromRequest(r *http.Request) string {
	if r == nil {
		return ""
	}
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		if first, _, ok := strings.Cut(xff, ","); ok {
			return strings.TrimSpace(first)
		}
		return xff
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		return xri
	}
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return r.RemoteAddr
}

// RedactQuery masks secret query parameters (token, password, passphrase, key, secret)
// while keeping all other parameters visible so request logs remain fully auditable.
func RedactQuery(rawQuery string) string {
	if rawQuery == "" {
		return ""
	}
	parts := strings.Split(rawQuery, "&")
	for i, part := range parts {
		k, _, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		switch strings.ToLower(k) {
		case "token", "password", "passphrase", "key", "key_content", "secret", "access_token":
			parts[i] = k + "=***"
		}
	}
	return strings.Join(parts, "&")
}

// IsSameOrAllowedOrigin checks whether an Origin header matches the target Host or is a
// loopback development origin. Requests without an Origin header (CLI, curl, Go clients,
// same-origin GETs) return true.
func IsSameOrAllowedOrigin(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" || origin == "null" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	if strings.EqualFold(u.Host, r.Host) {
		return true
	}
	origHost := u.Hostname()
	reqHost, _, err := net.SplitHostPort(r.Host)
	if err != nil {
		reqHost = r.Host
	}
	if strings.EqualFold(origHost, reqHost) {
		return true
	}
	if isLoopbackHost(origHost) && isLoopbackHost(reqHost) {
		return true
	}
	return false
}

func isLoopbackHost(h string) bool {
	return strings.EqualFold(h, "localhost") || h == "127.0.0.1" || h == "::1"
}
