package security

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestVerifiedOIDCValidatesIssuerAudienceSignatureAndExpiry(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	var provider *httptest.Server
	provider = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(map[string]string{
				"issuer": provider.URL, "jwks_uri": provider.URL + "/keys",
			})
		case "/keys":
			exponent := big.NewInt(int64(key.PublicKey.E)).Bytes()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"keys": []map[string]string{{
					"kty": "RSA", "kid": "test-key", "use": "sig", "alg": "RS256",
					"n": base64.RawURLEncoding.EncodeToString(key.PublicKey.N.Bytes()),
					"e": base64.RawURLEncoding.EncodeToString(exponent),
				}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer provider.Close()

	verifier, err := NewVerifiedOIDC(context.Background(), provider.URL, "knowverse",
		&http.Client{Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, test := range []struct {
		name     string
		issuer   string
		audience string
		expiry   time.Time
		wantErr  bool
	}{
		{name: "valid", issuer: provider.URL, audience: "knowverse", expiry: now.Add(time.Minute)},
		{name: "wrong issuer", issuer: provider.URL + "/other", audience: "knowverse", expiry: now.Add(time.Minute), wantErr: true},
		{name: "wrong audience", issuer: provider.URL, audience: "other-client", expiry: now.Add(time.Minute), wantErr: true},
		{name: "expired", issuer: provider.URL, audience: "knowverse", expiry: now.Add(-time.Minute), wantErr: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			token := signOIDCTestToken(t, key, test.issuer, test.audience, test.expiry)
			request := httptest.NewRequest(http.MethodGet, "/api", nil)
			request.Header.Set("Authorization", "Bearer "+token)
			claims, err := verifier.Verify(context.Background(), request)
			if test.wantErr {
				if err == nil {
					t.Fatalf("accepted invalid token with claims: %#v", claims)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if claims["sub"] != "user-1" || claims["tenant_id"] != "tenant-1" {
				t.Fatalf("unexpected verified claims: %#v", claims)
			}
		})
	}

	request := httptest.NewRequest(http.MethodGet, "/api", nil)
	request.Header.Set("Authorization", "Bearer malformed")
	if _, err := verifier.Verify(context.Background(), request); err == nil {
		t.Fatal("accepted malformed bearer token")
	}
}

func TestVerifiedOIDCRequiresHTTPSOutsideLoopback(t *testing.T) {
	if _, err := NewVerifiedOIDC(context.Background(), "http://issuer.example", "audience", nil); err == nil {
		t.Fatal("accepted non-HTTPS OIDC issuer")
	}
}

func signOIDCTestToken(t *testing.T, key *rsa.PrivateKey, issuer, audience string, expiry time.Time) string {
	t.Helper()
	header, err := json.Marshal(map[string]string{"alg": "RS256", "kid": "test-key", "typ": "JWT"})
	if err != nil {
		t.Fatal(err)
	}
	claims, err := json.Marshal(map[string]any{
		"iss": issuer, "sub": "user-1", "aud": audience, "exp": expiry.Unix(),
		"iat": time.Now().Add(-time.Minute).Unix(), "tenant_id": "tenant-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	unsigned := base64.RawURLEncoding.EncodeToString(header) + "." +
		base64.RawURLEncoding.EncodeToString(claims)
	digest := sha256.Sum256([]byte(unsigned))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	return unsigned + "." + base64.RawURLEncoding.EncodeToString(signature)
}
