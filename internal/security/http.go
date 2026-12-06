package security

import (
	"net/http"
	"strings"
)

// HeaderIdentityMapper is intended only behind a trusted authentication gateway that
// validates the upstream identity and removes/overwrites client-supplied headers.
type HeaderIdentityMapper struct{}

func (HeaderIdentityMapper) Headers(r *http.Request) map[string]any {
	header := r.Header
	return map[string]any{
		"tenant_id":        strings.TrimSpace(header.Get("X-Knowverse-Tenant-ID")),
		"workspace_id":     strings.TrimSpace(header.Get("X-Knowverse-Workspace-ID")),
		"principal_id":     strings.TrimSpace(header.Get("X-Knowverse-Principal-ID")),
		"external_subject": strings.TrimSpace(header.Get("X-Knowverse-External-Subject")),
		"roles":            strings.TrimSpace(header.Get("X-Knowverse-Roles")),
		"groups":           strings.TrimSpace(header.Get("X-Knowverse-Groups")),
		"trace_id":         strings.TrimSpace(header.Get("X-Knowverse-Trace-ID")),
	}
}

func RequireAuthorization(next http.Handler) http.Handler {
	return RequireAuthorizationWithMapper(HeaderIdentityMapper{}, next)
}

func RequireAuthorizationWithMapper(mapper interface {
	Headers(*http.Request) map[string]any
}, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		claims, err := (HeaderClaimsMapper{}).Map(mapper.Headers(r))
		if err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		auth, err := claims.AuthorizationContext()
		if err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		ctx, err := WithAuthorizationContext(r.Context(), auth)
		if err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
