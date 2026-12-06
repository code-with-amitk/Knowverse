// Package domain contains the tenant-owned entities and invariants for Phase 1.
package domain

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	ErrMissingScope           = errors.New("tenant and workspace scope are required")
	ErrMissingPrincipal       = errors.New("authenticated principal is required")
	ErrUnauthorized           = errors.New("authorization denied")
	ErrTenantMismatch         = errors.New("cross-tenant relationship is not allowed")
	ErrWorkspaceMismatch      = errors.New("workspace does not belong to tenant")
	ErrInvalidTransition      = errors.New("invalid entity state transition")
	ErrSoftDeleted            = errors.New("record is soft deleted")
	ErrNotFound               = errors.New("record not found")
	ErrDuplicate              = errors.New("record already exists")
	ErrInvalidDocumentVersion = errors.New("document version is invalid")
)

type Scope struct {
	TenantID    string
	WorkspaceID string
}

func (s Scope) Validate(requireWorkspace bool) error {
	if strings.TrimSpace(s.TenantID) == "" {
		return ErrMissingScope
	}
	if requireWorkspace && strings.TrimSpace(s.WorkspaceID) == "" {
		return ErrMissingScope
	}
	return nil
}

type AuditFields struct {
	CreatedAt time.Time
	UpdatedAt time.Time
	DeletedAt *time.Time
}

func NewAuditFields(now time.Time) AuditFields {
	return AuditFields{CreatedAt: now, UpdatedAt: now}
}

func (a *AuditFields) Touch(now time.Time) {
	a.UpdatedAt = now
}

func (a *AuditFields) SoftDelete(now time.Time) {
	if a.DeletedAt == nil {
		a.DeletedAt = &now
		a.Touch(now)
	}
}

func (a AuditFields) IsDeleted() bool { return a.DeletedAt != nil }

type TenantStatus string

const (
	TenantActive    TenantStatus = "active"
	TenantSuspended TenantStatus = "suspended"
	TenantDeleted   TenantStatus = "deleted"
)

func (s TenantStatus) TransitionTo(next TenantStatus) error {
	allowed := map[TenantStatus]map[TenantStatus]bool{
		TenantActive:    {TenantSuspended: true, TenantDeleted: true},
		TenantSuspended: {TenantActive: true, TenantDeleted: true},
		TenantDeleted:   {},
	}
	if allowed[s][next] {
		return nil
	}
	return fmt.Errorf("%w: tenant %s -> %s", ErrInvalidTransition, s, next)
}

type Tenant struct {
	ID     string
	Name   string
	Status TenantStatus
	Config map[string]any
	AuditFields
}

type WorkspaceStatus string

const (
	WorkspaceActive    WorkspaceStatus = "active"
	WorkspaceSuspended WorkspaceStatus = "suspended"
	WorkspaceDeleted   WorkspaceStatus = "deleted"
)

func (s WorkspaceStatus) TransitionTo(next WorkspaceStatus) error {
	allowed := map[WorkspaceStatus]map[WorkspaceStatus]bool{
		WorkspaceActive:    {WorkspaceSuspended: true, WorkspaceDeleted: true},
		WorkspaceSuspended: {WorkspaceActive: true, WorkspaceDeleted: true},
		WorkspaceDeleted:   {},
	}
	if allowed[s][next] {
		return nil
	}
	return fmt.Errorf("%w: workspace %s -> %s", ErrInvalidTransition, s, next)
}

type Workspace struct {
	ID       string
	TenantID string
	Name     string
	Status   WorkspaceStatus
	Config   map[string]any
	AuditFields
}

func (w Workspace) Validate() error {
	if w.ID == "" || w.TenantID == "" || strings.TrimSpace(w.Name) == "" {
		return ErrMissingScope
	}
	return nil
}

type User struct {
	ID              string
	TenantID        string
	ExternalSubject string
	DisplayName     string
	AuditFields
}

type Membership struct {
	TenantID    string
	WorkspaceID string
	UserID      string
	RoleIDs     []string
	AuditFields
}

type Role struct {
	ID          string
	TenantID    string
	Name        string
	Permissions []string
	AuditFields
}

type Grant struct {
	ID          string
	TenantID    string
	WorkspaceID string
	PrincipalID string
	RoleID      string
	AuditFields
}

type Source struct {
	ID            string
	TenantID      string
	WorkspaceID   string
	ConnectorType string
	CredentialRef string
	Config        map[string]any
	Cursor        map[string]any
	Status        string
	AuditFields
}

type PrincipalType string

const (
	PrincipalUser  PrincipalType = "user"
	PrincipalRole  PrincipalType = "role"
	PrincipalGroup PrincipalType = "group"
)

type Permission string

const (
	PermissionRead   Permission = "read"
	PermissionWrite  Permission = "write"
	PermissionAdmin  Permission = "admin"
	PermissionDelete Permission = "delete"
)

type DocumentACL struct {
	ID            string
	TenantID      string
	WorkspaceID   string
	DocumentID    string
	PrincipalType PrincipalType
	PrincipalID   string
	Permission    Permission
	Effect        ACLEffect
	AuditFields
}

type ACLEffect string

const (
	ACLEffectAllow ACLEffect = "allow"
	ACLEffectDeny  ACLEffect = "deny"
)

type DocumentStatus string

const (
	DocumentActive   DocumentStatus = "active"
	DocumentArchived DocumentStatus = "archived"
	DocumentDeleted  DocumentStatus = "deleted"
)

func (s DocumentStatus) TransitionTo(next DocumentStatus) error {
	allowed := map[DocumentStatus]map[DocumentStatus]bool{
		DocumentActive:   {DocumentArchived: true, DocumentDeleted: true},
		DocumentArchived: {DocumentActive: true, DocumentDeleted: true},
		DocumentDeleted:  {},
	}
	if allowed[s][next] {
		return nil
	}
	return fmt.Errorf("%w: document %s -> %s", ErrInvalidTransition, s, next)
}

type Document struct {
	ID          string
	TenantID    string
	WorkspaceID string
	SourceID    string
	LogicalURI  string
	Status      DocumentStatus
	Metadata    map[string]any
	AuditFields
}

type DocumentVersionState string

const (
	VersionPending         DocumentVersionState = "pending"
	VersionImmutable       DocumentVersionState = "immutable"
	DocumentVersionDeleted DocumentVersionState = "deleted"
)

type DocumentVersion struct {
	ID          string
	TenantID    string
	WorkspaceID string
	DocumentID  string
	Version     int
	SourceHash  string
	State       DocumentVersionState
	AuditFields
}

func (v *DocumentVersion) Immutable(now time.Time) error {
	if v.Version < 1 || v.SourceHash == "" {
		return ErrInvalidDocumentVersion
	}
	if v.State == DocumentVersionDeleted {
		return fmt.Errorf("%w: immutable -> deleted", ErrInvalidTransition)
	}
	v.State = VersionImmutable
	v.Touch(now)
	return nil
}

type SourceReference struct {
	ID          string
	TenantID    string
	WorkspaceID string
	DocumentID  string
	Kind        string
	ExternalID  string
	URI         string
	Metadata    map[string]any
	AuditFields
}

type ArtifactKind string

const (
	ArtifactOriginal  ArtifactKind = "original"
	ArtifactExtracted ArtifactKind = "extracted"
)

type Artifact struct {
	ID                string
	TenantID          string
	WorkspaceID       string
	DocumentVersionID string
	Kind              ArtifactKind
	ObjectKey         string
	MIMEType          string
	SHA256            string
	Metadata          map[string]any
	AuditFields
}

type Chunk struct {
	ID                string
	TenantID          string
	WorkspaceID       string
	DocumentVersionID string
	ParentChunkID     string
	Ordinal           int
	CanonicalText     string
	Metadata          map[string]any
	SourceSpans       []map[string]any
	AuditFields
}

type IndexRecord struct {
	ID          string
	TenantID    string
	WorkspaceID string
	ChunkID     string
	Backend     string
	State       string
	Revision    string
	AuditFields
}

type AuditOutcome string

const (
	AuditAllowed AuditOutcome = "allowed"
	AuditDenied  AuditOutcome = "denied"
	AuditFailed  AuditOutcome = "failed"
)

type AuditEvent struct {
	ID          string
	TenantID    string
	WorkspaceID string
	ActorID     string
	Action      string
	TargetType  string
	TargetID    string
	Outcome     AuditOutcome
	Reason      string
	TraceID     string
	AuditFields
}

type CredentialReference struct {
	ID          string
	TenantID    string
	WorkspaceID string
	Provider    string
	SecretID    string
	Revision    string
	Status      string
	CreatedAt   time.Time
	UpdatedAt   time.Time
	DeletedAt   *time.Time
}

func (c CredentialReference) Validate() error {
	if c.TenantID == "" || c.WorkspaceID == "" || c.Provider == "" || c.SecretID == "" {
		return ErrMissingScope
	}
	if strings.Contains(strings.ToLower(c.SecretID), "password") ||
		strings.Contains(strings.ToLower(c.SecretID), "secret=") {
		return errors.New("credential references must not contain plaintext secrets")
	}
	return nil
}
