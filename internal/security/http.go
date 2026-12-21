package security

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"strings"
)

type OIDCVerifier interface {
	// Verify must validate the provider signature, issuer, audience, and expiry.
	Verify(context.Context, *http.Request) (map[string]any, error)
}

type WorkloadIdentityVerifier interface {
	// VerifyService must authenticate the peer workload, for example through mTLS identity.
	VerifyService(context.Context, *http.Request) (ServiceIdentity, error)
}

type OIDCClaimsMapper struct {
	TrustedIssuers map[string]struct{}
}

func (m OIDCClaimsMapper) Map(raw map[string]any) (Claims, error) {
	issuer := firstString(raw, "iss")
	if _, trusted := m.TrustedIssuers[issuer]; issuer == "" || !trusted {
		return Claims{}, ErrClaimsMapping
	}
	subject := firstString(raw, "sub")
	if subject == "" {
		return Claims{}, ErrClaimsMapping
	}
	rawClaims := make(map[string]any, len(raw)+1)
	for key, value := range raw {
		rawClaims[key] = value
	}
	rawClaims["external_subject"] = subject
	claims, err := (HeaderClaimsMapper{}).Map(rawClaims)
	if err != nil {
		return Claims{}, err
	}
	if claims.PrincipalID == "" {
		return Claims{}, ErrClaimsMapping
	}
	return claims, nil
}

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
	return RequireOIDCIdentity(nil, OIDCClaimsMapper{}, next)
}

func RequireOIDCIdentity(verifier OIDCVerifier, mapper ClaimsMapper, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if verifier == nil || mapper == nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		rawClaims, err := verifier.Verify(r.Context(), r)
		if err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		claims, err := mapper.Map(rawClaims)
		if err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if claims.TraceID == "" {
			claims.TraceID, err = newTraceID()
			if err != nil {
				http.Error(w, "identity context unavailable", http.StatusInternalServerError)
				return
			}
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

func RequireWorkloadIdentity(verifier WorkloadIdentityVerifier, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if verifier == nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		identity, err := verifier.VerifyService(r.Context(), r)
		if err != nil || identity.Validate() != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		ctx, err := WithServiceIdentity(r.Context(), identity)
		if err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func newTraceID() (string, error) {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(id[:]), nil
}

// RequireAuthorizationWithMapper is for deployments that authenticate at a trusted
// gateway and overwrite all identity headers before forwarding requests.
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
