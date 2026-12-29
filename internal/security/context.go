// Package security implements Phase 2 identity and authorization boundaries.
package security

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/code-with-amitk/knowverse/internal/domain"
)

var (
	ErrMissingAuthorization = errors.New("tenant, workspace, principal, and trace context are required")
	ErrClaimsMapping        = errors.New("identity claims could not be mapped")
)

type AuthorizationContext struct {
	Scope           domain.Scope
	PrincipalID     string
	ExternalSubject string
	Roles           []string
	GroupIDs        []string
	TraceID         string
}

type ServiceIdentity struct {
	ServiceID  string
	WorkloadID string
	Scope      domain.Scope
	TraceID    string
}

func (s ServiceIdentity) Validate() error {
	if strings.TrimSpace(s.ServiceID) == "" || strings.TrimSpace(s.WorkloadID) == "" ||
		strings.TrimSpace(s.TraceID) == "" {
		return ErrMissingAuthorization
	}
	return s.Scope.Validate(true)
}

func (a AuthorizationContext) Validate() error {
	// AuthorizationContext.Scope.TenantID != 0
	// AuthorizationContext.Scope.WorkspaceID != 0
	if err := a.Scope.Validate(true); err != nil {
		return err
	}
	if strings.TrimSpace(a.PrincipalID) == "" ||
		strings.TrimSpace(a.ExternalSubject) == "" ||
		strings.TrimSpace(a.TraceID) == "" {
		return ErrMissingAuthorization
	}
	return nil
}

type Claims struct {
	TenantID        string
	WorkspaceID     string
	PrincipalID     string
	ExternalSubject string
	Roles           []string
	GroupIDs        []string
	TraceID         string
}

type ClaimsMapper interface {
	Map(map[string]any) (Claims, error)
}

type HeaderClaimsMapper struct{}

func (HeaderClaimsMapper) Map(claims map[string]any) (Claims, error) {
	stringSlice := func(key string) []string {
		value, ok := claims[key].([]string)
		if ok {
			return value
		}
		if raw, ok := claims[key].(string); ok {
			out := make([]string, 0)
			for _, item := range strings.Split(raw, ",") {
				item = strings.TrimSpace(item)
				if item != "" {
					out = append(out, item)
				}
			}
			return out
		}
		if raw, ok := claims[key].([]any); ok {
			out := make([]string, 0, len(raw))
			for _, item := range raw {
				if value, ok := item.(string); ok && strings.TrimSpace(value) != "" {
					out = append(out, strings.TrimSpace(value))
				}
			}
			return out
		}
		return nil
	}
	c := Claims{
		TenantID:        firstString(claims, "tenant_id", "tid"),
		WorkspaceID:     firstString(claims, "workspace_id"),
		PrincipalID:     firstString(claims, "principal_id", "sub"),
		ExternalSubject: firstString(claims, "external_subject", "sub"),
		Roles:           stringSlice("roles"),
		GroupIDs:        stringSlice("groups"),
		TraceID:         firstString(claims, "trace_id"),
	}
	if c.TenantID == "" || c.WorkspaceID == "" || c.PrincipalID == "" || c.ExternalSubject == "" {
		return Claims{}, ErrClaimsMapping
	}
	return c, nil
}

func firstString(claims map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, ok := claims[key].(string); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func (c Claims) AuthorizationContext() (AuthorizationContext, error) {
	ctx := AuthorizationContext{
		Scope:           domain.Scope{TenantID: c.TenantID, WorkspaceID: c.WorkspaceID},
		PrincipalID:     c.PrincipalID,
		ExternalSubject: c.ExternalSubject,
		Roles:           c.Roles,
		GroupIDs:        c.GroupIDs,
		TraceID:         c.TraceID,
	}
	if err := ctx.Validate(); err != nil {
		return AuthorizationContext{}, err
	}
	return ctx, nil
}

type contextKey struct{}
type serviceContextKey struct{}

func WithAuthorizationContext(parent context.Context, auth AuthorizationContext) (context.Context, error) {
	if err := auth.Validate(); err != nil {
		return nil, err
	}
	return context.WithValue(parent, contextKey{}, auth), nil
}

func FromContext(ctx context.Context) (AuthorizationContext, error) {
	if ctx == nil {
		return AuthorizationContext{}, ErrMissingAuthorization
	}
	// Retrieve existing value from Go Context
	authContext, ok := ctx.Value(contextKey{}).(AuthorizationContext)
	if !ok {
		return AuthorizationContext{}, ErrMissingAuthorization
	}
	if err := authContext.Validate(); err != nil {
		return AuthorizationContext{}, fmt.Errorf("%w: %v", ErrMissingAuthorization, err)
	}
	return authContext, nil
}

func WithServiceIdentity(parent context.Context, identity ServiceIdentity) (context.Context, error) {
	if err := identity.Validate(); err != nil {
		return nil, err
	}
	return context.WithValue(parent, serviceContextKey{}, identity), nil
}

func ServiceIdentityFromContext(ctx context.Context) (ServiceIdentity, error) {
	if ctx == nil {
		return ServiceIdentity{}, ErrMissingAuthorization
	}
	identity, ok := ctx.Value(serviceContextKey{}).(ServiceIdentity)
	if !ok {
		return ServiceIdentity{}, ErrMissingAuthorization
	}
	if err := identity.Validate(); err != nil {
		return ServiceIdentity{}, fmt.Errorf("%w: %v", ErrMissingAuthorization, err)
	}
	return identity, nil
}

type EventEnvelope struct {
	Authorization AuthorizationContext
	Type          string
	Payload       any
}

func (e EventEnvelope) Validate() error {
	if err := e.Authorization.Validate(); err != nil {
		return err
	}
	if strings.TrimSpace(e.Type) == "" {
		return errors.New("event type is required")
	}
	return nil
}
