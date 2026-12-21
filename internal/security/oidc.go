package security

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
)

const maxBearerTokenLength = 32 << 10

type VerifiedOIDC struct {
	verifier *oidc.IDTokenVerifier
}

func NewVerifiedOIDC(ctx context.Context, issuer, audience string, client *http.Client) (*VerifiedOIDC, error) {
	issuer = strings.TrimSpace(issuer)
	audience = strings.TrimSpace(audience)
	if issuer == "" || audience == "" {
		return nil, errors.New("OIDC issuer and audience are required")
	}
	parsedIssuer, err := url.Parse(issuer)
	if err != nil || parsedIssuer.Host == "" ||
		(parsedIssuer.Scheme != "https" && !isLoopbackHTTP(parsedIssuer)) {
		return nil, errors.New("OIDC issuer must use HTTPS")
	}
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	}
	ctx = oidc.ClientContext(ctx, client)
	if parsedIssuer.Scheme == "http" {
		ctx = oidc.InsecureIssuerURLContext(ctx, issuer)
	}
	provider, err := oidc.NewProvider(ctx, issuer)
	if err != nil {
		return nil, fmt.Errorf("discover OIDC provider: %w", err)
	}
	return &VerifiedOIDC{
		verifier: provider.Verifier(&oidc.Config{ClientID: audience}),
	}, nil
}

func (v *VerifiedOIDC) Verify(ctx context.Context, request *http.Request) (map[string]any, error) {
	if v == nil || v.verifier == nil || request == nil {
		return nil, errors.New("OIDC verifier is not configured")
	}
	authorization := request.Header.Get("Authorization")
	if !strings.HasPrefix(authorization, "Bearer ") {
		return nil, errors.New("bearer token is required")
	}
	rawToken := strings.TrimSpace(strings.TrimPrefix(authorization, "Bearer "))
	if rawToken == "" || len(rawToken) > maxBearerTokenLength ||
		strings.ContainsAny(rawToken, " \t\r\n") {
		return nil, errors.New("bearer token is invalid")
	}
	token, err := v.verifier.Verify(ctx, rawToken)
	if err != nil {
		return nil, fmt.Errorf("verify OIDC token: %w", err)
	}
	claims := make(map[string]any)
	if err := token.Claims(&claims); err != nil {
		return nil, fmt.Errorf("decode OIDC claims: %w", err)
	}
	claims["iss"] = token.Issuer
	claims["sub"] = token.Subject
	return claims, nil
}

func isLoopbackHTTP(issuer *url.URL) bool {
	if issuer.Scheme != "http" || issuer.User != nil {
		return false
	}
	host := issuer.Hostname()
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
