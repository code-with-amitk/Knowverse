package domain

import (
	"errors"
	"testing"
	"time"
)

func testScope() Scope { return Scope{TenantID: "tenant-a", WorkspaceID: "workspace-a"} }

func TestTenantAndWorkspaceTransitions(t *testing.T) {
	if err := TenantActive.TransitionTo(TenantSuspended); err != nil {
		t.Fatal(err)
	}
	if err := TenantDeleted.TransitionTo(TenantActive); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("deleted tenant accepted activation: %v", err)
	}
	if err := WorkspaceActive.TransitionTo(WorkspaceSuspended); err != nil {
		t.Fatal(err)
	}
	if err := WorkspaceDeleted.TransitionTo(WorkspaceActive); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("deleted workspace accepted activation: %v", err)
	}
}

func TestDocumentVersionIsUniqueAndImmutable(t *testing.T) {
	repo := NewMemoryRepository()
	scope := testScope()
	now := time.Now().UTC()
	tenant := Tenant{ID: "tenant-a", Name: "Tenant A", Status: TenantActive, AuditFields: NewAuditFields(now)}
	if err := repo.CreateTenant(tenant); err != nil {
		t.Fatal(err)
	}
	workspace := Workspace{ID: "workspace-a", TenantID: "tenant-a", Name: "Main", Status: WorkspaceActive, AuditFields: NewAuditFields(now)}
	if err := repo.CreateWorkspace(scope, workspace); err != nil {
		t.Fatal(err)
	}
	document := Document{ID: "document-a", TenantID: "tenant-a", WorkspaceID: "workspace-a", LogicalURI: "upload://a", Status: DocumentActive, AuditFields: NewAuditFields(now)}
	if err := repo.CreateDocument(scope, document); err != nil {
		t.Fatal(err)
	}

	version := DocumentVersion{ID: "version-a", TenantID: "tenant-a", WorkspaceID: "workspace-a", DocumentID: "document-a", Version: 1, SourceHash: "sha256:a", State: VersionPending, AuditFields: NewAuditFields(now)}
	if err := repo.CreateDocumentVersion(scope, version); err != nil {
		t.Fatal(err)
	}
	stored, err := repo.GetDocumentVersion(scope, "version-a")
	if err != nil {
		t.Fatal(err)
	}
	if err := stored.Immutable(now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}

	duplicate := version
	duplicate.ID = "version-b"
	if err := repo.CreateDocumentVersion(scope, duplicate); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("duplicate version accepted: %v", err)
	}
}

func TestDocumentArchiveAndDeleteTransitions(t *testing.T) {
	repo := NewMemoryRepository()
	scope := testScope()
	now := time.Now().UTC()
	if err := repo.CreateTenant(Tenant{
		ID: scope.TenantID, Name: "Tenant A", Status: TenantActive, AuditFields: NewAuditFields(now),
	}); err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateWorkspace(scope, Workspace{
		ID: scope.WorkspaceID, TenantID: scope.TenantID, Name: "Main",
		Status: WorkspaceActive, AuditFields: NewAuditFields(now),
	}); err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateDocument(scope, Document{
		ID: "document-a", TenantID: scope.TenantID, WorkspaceID: scope.WorkspaceID,
		Status: DocumentActive, AuditFields: NewAuditFields(now),
	}); err != nil {
		t.Fatal(err)
	}
	if err := repo.TransitionDocument(scope, "document-a", DocumentArchived); err != nil {
		t.Fatal(err)
	}
	if err := repo.TransitionDocument(scope, "document-a", DocumentActive); err != nil {
		t.Fatal(err)
	}
	if err := repo.TransitionDocument(scope, "document-a", DocumentDeleted); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.GetDocument(scope, "document-a"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("soft-deleted document remained visible: %v", err)
	}
	if err := repo.TransitionDocument(scope, "document-a", DocumentActive); !errors.Is(err, ErrNotFound) {
		t.Fatalf("soft-deleted document was restored: %v", err)
	}
}

func TestCrossTenantAndMissingScopeAreRejected(t *testing.T) {
	repo := NewMemoryRepository()
	if err := repo.CreateDocument(Scope{}, Document{}); !errors.Is(err, ErrMissingScope) {
		t.Fatalf("missing scope accepted: %v", err)
	}
	scope := testScope()
	if err := repo.CrossTenantCheck(scope, "tenant-b"); !errors.Is(err, ErrTenantMismatch) {
		t.Fatalf("cross tenant accepted: %v", err)
	}
}

func TestMembershipRequiresTenantOwnedRolesAndCannotOverwrite(t *testing.T) {
	repo := NewMemoryRepository()
	scope := testScope()
	now := time.Now().UTC()
	if err := repo.CreateTenant(Tenant{ID: scope.TenantID, Name: "Tenant A", Status: TenantActive}); err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateWorkspace(scope, Workspace{
		ID: scope.WorkspaceID, TenantID: scope.TenantID, Name: "Main", Status: WorkspaceActive,
	}); err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateUser(scope, User{
		ID: "user-a", TenantID: scope.TenantID, ExternalSubject: "subject-a",
	}); err != nil {
		t.Fatal(err)
	}
	membership := Membership{
		TenantID: scope.TenantID, WorkspaceID: scope.WorkspaceID, UserID: "user-a",
		RoleIDs: []string{"role-a"}, AuditFields: NewAuditFields(now),
	}
	if err := repo.CreateMembership(scope, membership); !errors.Is(err, ErrNotFound) {
		t.Fatalf("membership with orphaned role was accepted: %v", err)
	}
	if err := repo.CreateRole(scope, Role{
		ID: "role-a", TenantID: scope.TenantID, Name: "reader",
	}); err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateMembership(scope, membership); err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateMembership(scope, membership); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("duplicate membership overwrote existing record: %v", err)
	}
	membership.TenantID = "tenant-b"
	if err := repo.CreateMembership(scope, membership); !errors.Is(err, ErrTenantMismatch) {
		t.Fatalf("cross-tenant membership accepted: %v", err)
	}
}

func TestRolePermissionsAreIsolatedFromRepositoryCallers(t *testing.T) {
	repo := NewMemoryRepository()
	now := time.Now().UTC()
	if err := repo.CreateTenant(Tenant{
		ID: "tenant-a", Name: "Tenant A", Status: TenantActive, AuditFields: NewAuditFields(now),
	}); err != nil {
		t.Fatal(err)
	}
	permissions := []string{"read"}
	if err := repo.CreateRole(Scope{TenantID: "tenant-a"}, Role{
		ID: "role-a", TenantID: "tenant-a", Name: "reader", Permissions: permissions,
	}); err != nil {
		t.Fatal(err)
	}
	permissions[0] = "admin"
	role, err := repo.GetRole(Scope{TenantID: "tenant-a"}, "role-a")
	if err != nil {
		t.Fatal(err)
	}
	role.Permissions[0] = "delete"
	role, err = repo.GetRole(Scope{TenantID: "tenant-a"}, "role-a")
	if err != nil {
		t.Fatal(err)
	}
	if len(role.Permissions) != 1 || role.Permissions[0] != "read" {
		t.Fatalf("caller mutated stored role permissions: %v", role.Permissions)
	}
}

func TestSoftDeleteAndWorkspaceTransition(t *testing.T) {
	repo := NewMemoryRepository()
	scope := testScope()
	now := time.Now().UTC()
	if err := repo.CreateTenant(Tenant{ID: "tenant-a", Name: "Tenant A", Status: TenantActive, AuditFields: NewAuditFields(now)}); err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateWorkspace(scope, Workspace{ID: "workspace-a", TenantID: "tenant-a", Name: "Main", Status: WorkspaceActive, AuditFields: NewAuditFields(now)}); err != nil {
		t.Fatal(err)
	}
	if err := repo.TransitionWorkspace(scope, "workspace-a", WorkspaceSuspended); err != nil {
		t.Fatal(err)
	}
	if err := repo.TransitionWorkspace(scope, "workspace-a", WorkspaceActive); err != nil {
		t.Fatal(err)
	}
	if err := repo.TransitionWorkspace(scope, "workspace-a", WorkspaceDeleted); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.GetWorkspaceFromMemoryRepository(scope, "workspace-a"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("soft-deleted workspace visible: %v", err)
	}
}
