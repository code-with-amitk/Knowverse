package security

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/code-with-amitk/knowverse/internal/domain"
)

func securityFixture(t *testing.T) (*domain.MemoryRepository, AuthorizationContext) {
	t.Helper()
	repo := domain.NewMemoryRepository()
	now := time.Now().UTC()
	scope := domain.Scope{TenantID: "tenant-a", WorkspaceID: "workspace-a"}
	if err := repo.CreateTenant(domain.Tenant{ID: "tenant-a", Name: "Tenant A", Status: domain.TenantActive, AuditFields: domain.NewAuditFields(now)}); err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateWorkspace(scope, domain.Workspace{ID: "workspace-a", TenantID: "tenant-a", Name: "Main", Status: domain.WorkspaceActive, AuditFields: domain.NewAuditFields(now)}); err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateUser(scope, domain.User{ID: "user-a", TenantID: "tenant-a", ExternalSubject: "subject-a", DisplayName: "User A", AuditFields: domain.NewAuditFields(now)}); err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateMembership(scope, domain.Membership{TenantID: "tenant-a", WorkspaceID: "workspace-a", UserID: "user-a", RoleIDs: []string{"role-reader"}, AuditFields: domain.NewAuditFields(now)}); err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateRole(scope, domain.Role{ID: "role-reader", TenantID: "tenant-a", Name: "reader", Permissions: []string{"read", "document.read"}, AuditFields: domain.NewAuditFields(now)}); err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateDocument(scope, domain.Document{ID: "document-a", TenantID: "tenant-a", WorkspaceID: "workspace-a", LogicalURI: "upload://a", Status: domain.DocumentActive, AuditFields: domain.NewAuditFields(now)}); err != nil {
		t.Fatal(err)
	}
	auth := AuthorizationContext{
		Scope: scope, PrincipalID: "user-a", ExternalSubject: "subject-a",
		Roles: []string{"role-reader"}, TraceID: "trace-a",
	}
	return repo, auth
}

func TestMissingAuthorizationIsDenied(t *testing.T) {
	repo, _ := securityFixture(t)
	authorizer := NewAuthorizer(repo)
	allowed, err := authorizer.Authorize(AuthorizationContext{}, "document-a", domain.PermissionRead)
	if allowed {
		t.Fatal("missing authorization was allowed")
	}
	if err == nil {
		t.Fatal("missing authorization returned no error")
	}
}

func TestRBACAndCrossTenantDenial(t *testing.T) {
	repo, auth := securityFixture(t)
	authorizer := NewAuthorizer(repo)
	allowed, err := authorizer.Authorize(auth, "document-a", domain.PermissionRead)
	if err != nil || !allowed {
		t.Fatalf("valid RBAC access denied: allowed=%v err=%v", allowed, err)
	}

	auth.Scope.TenantID = "tenant-b"
	allowed, err = authorizer.Authorize(auth, "document-a", domain.PermissionRead)
	if allowed || !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("cross-tenant access accepted: allowed=%v err=%v", allowed, err)
	}
}

func TestACLDeniesTakePrecedence(t *testing.T) {
	repo, auth := securityFixture(t)
	now := time.Now().UTC()
	allow := domain.DocumentACL{
		ID: "acl-a", TenantID: "tenant-a", WorkspaceID: "workspace-a", DocumentID: "document-a",
		PrincipalType: domain.PrincipalUser, PrincipalID: "user-a", Permission: domain.PermissionRead,
		Effect: domain.ACLEffectAllow, AuditFields: domain.NewAuditFields(now),
	}
	deny := allow
	deny.ID = "acl-b"
	deny.Effect = domain.ACLEffectDeny
	if err := repo.CreateACL(auth.Scope, allow); err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateACL(auth.Scope, deny); err != nil {
		t.Fatal(err)
	}

	allowed, err := NewAuthorizer(repo).Authorize(auth, "document-a", domain.PermissionRead)
	if allowed || !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("deny ACL did not take precedence: allowed=%v err=%v", allowed, err)
	}
}

func TestClaimsAndHTTPMiddlewareRequireContext(t *testing.T) {
	claims, err := (HeaderClaimsMapper{}).Map(map[string]any{
		"tenant_id": "tenant-a", "workspace_id": "workspace-a",
		"principal_id": "user-a", "external_subject": "subject-a",
		"roles": []string{"role-reader"}, "trace_id": "trace-a",
	})
	if err != nil {
		t.Fatal(err)
	}
	auth, err := claims.AuthorizationContext()
	if err != nil {
		t.Fatal(err)
	}
	ctx, err := WithAuthorizationContext(context.Background(), auth)
	if err != nil {
		t.Fatal(err)
	}
	fromCtx, err := FromContext(ctx)
	if err != nil || fromCtx.PrincipalID != "user-a" {
		t.Fatalf("context propagation failed: ctx=%+v err=%v", fromCtx, err)
	}

	called := false
	handler := RequireAuthorization(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusNoContent)
	}))
	request := httptest.NewRequest(http.MethodGet, "/protected", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if called || response.Code != http.StatusUnauthorized {
		t.Fatalf("missing headers accepted: called=%v status=%d", called, response.Code)
	}
}

func TestCredentialReferenceCannotContainInlineSecret(t *testing.T) {
	repo, auth := securityFixture(t)
	err := repo.CreateCredentialReference(auth.Scope, domain.CredentialReference{
		ID: "credential-a", TenantID: "tenant-a", WorkspaceID: "workspace-a",
		Provider: "vault", SecretID: "vault://secret/" + "password:hunter2",
	})
	if err == nil {
		t.Fatal("inline credential secret was accepted")
	}

	err = repo.CreateCredentialReference(auth.Scope, domain.CredentialReference{
		ID: "credential-b", TenantID: "tenant-a", WorkspaceID: "workspace-a",
		Provider: "vault", SecretID: "vault://secret/connectors/github",
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestEventEnvelopeRequiresValidatedContext(t *testing.T) {
	envelope := EventEnvelope{Authorization: AuthorizationContext{}, Type: "document.ingested"}
	if err := envelope.Validate(); err == nil {
		t.Fatal("event without tenant context was accepted")
	}
}
