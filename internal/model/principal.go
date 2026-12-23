package model

import (
	"context"
	"fmt"
)

// Principal kinds.
const (
	PrincipalAdmin     = "admin"     // Authenticated with the admin username/password (HTTP Basic)
	PrincipalToken     = "token"     // Authenticated with an API token
	PrincipalAnonymous = "anonymous" // Authentication explicitly disabled (AUTH_DISABLED / auth proxy)
	PrincipalLocal     = "local"     // In-process caller (stdio MCP, internal jobs)
)

// Principal identifies who is performing a request, for authorization and audit trails.
type Principal struct {
	Kind     string    `json:"kind"`
	Name     string    `json:"name"`
	Token    *APIToken `json:"-"`
	ClientIP string    `json:"client_ip,omitempty"`
}

// Can reports whether the principal is allowed to use the given scope.
// Only API tokens are scope-restricted; admin, anonymous (auth disabled) and local callers
// have full access, matching a single-user homelab deployment.
func (p *Principal) Can(scope string) bool {
	if p == nil || p.Kind != PrincipalToken {
		return true
	}
	return p.Token != nil && p.Token.HasPermission(scope)
}

// CanAny reports whether the principal holds at least one of the scopes.
func (p *Principal) CanAny(scopes ...string) bool {
	if len(scopes) == 0 {
		return true
	}
	for _, s := range scopes {
		if p.Can(s) {
			return true
		}
	}
	return false
}

// IsBrowserAmbient reports whether the credentials could have been attached automatically
// by a browser (Basic Auth or no auth), which makes the request subject to CSRF checks.
func (p *Principal) IsBrowserAmbient() bool {
	return p == nil || p.Kind == PrincipalAdmin || p.Kind == PrincipalAnonymous
}

// Actor returns a stable, human-readable identifier for audit logs.
func (p *Principal) Actor() string {
	if p == nil {
		return PrincipalLocal
	}
	switch p.Kind {
	case PrincipalToken:
		if p.Token != nil {
			return fmt.Sprintf("token:%s (%s)", p.Token.Name, p.Token.TokenPrefix)
		}
		return "token:" + p.Name
	case PrincipalAdmin:
		return "user:" + p.Name
	case "":
		return PrincipalLocal
	default:
		if p.Name != "" {
			return p.Kind + ":" + p.Name
		}
		return p.Kind
	}
}

type principalKey struct{}

// WithPrincipal attaches a principal to the context.
func WithPrincipal(ctx context.Context, p *Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

// PrincipalFrom extracts the principal from the context (nil if none).
func PrincipalFrom(ctx context.Context) *Principal {
	if ctx == nil {
		return nil
	}
	p, _ := ctx.Value(principalKey{}).(*Principal)
	return p
}
