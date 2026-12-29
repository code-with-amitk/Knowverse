// Package domain repository implementations remain tenant-aware.
package domain

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

type MemoryRepository struct {
	mu          sync.RWMutex
	tenants     map[string]*Tenant
	workspaces  map[string]*Workspace
	users       map[string]*User
	memberships map[string]*Membership
	roles       map[string]*Role
	grants      map[string]*Grant
	documents   map[string]*Document
	versions    map[string]*DocumentVersion
	sourceRefs  map[string]*SourceReference
	artifacts   map[string]*Artifact
	chunks      map[string]*Chunk
	indexes     map[string]*IndexRecord
	acls        map[string]*DocumentACL
	audits      []*AuditEvent
	credentials map[string]*CredentialReference
}

func NewMemoryRepository() *MemoryRepository {
	return &MemoryRepository{
		tenants: make(map[string]*Tenant), workspaces: make(map[string]*Workspace),
		users: make(map[string]*User), memberships: make(map[string]*Membership),
		roles: make(map[string]*Role), grants: make(map[string]*Grant),
		documents: make(map[string]*Document), versions: make(map[string]*DocumentVersion),
		sourceRefs: make(map[string]*SourceReference), artifacts: make(map[string]*Artifact),
		chunks: make(map[string]*Chunk), indexes: make(map[string]*IndexRecord),
		acls: make(map[string]*DocumentACL), credentials: make(map[string]*CredentialReference),
	}
}

func key(scope Scope, id string) (string, error) {
	if err := scope.Validate(true); err != nil {
		return "", err
	}
	return scope.TenantID + "/" + scope.WorkspaceID + "/" + id, nil
}

func GetTenantIDFromScope(scope Scope) (string, error) {
	if err := scope.Validate(false); err != nil {
		return "", err
	}
	return scope.TenantID, nil
}

func cloneMap[T any](v map[string]T) map[string]T {
	out := make(map[string]T, len(v))
	for k, value := range v {
		out[k] = value
	}
	return out
}

/*
Check TenantId, Name != ""
mutex lock() struct MemoryRepository
write into struct MemoryRepository
*/
func (r *MemoryRepository) CreateTenant(t Tenant) error {
	if strings.TrimSpace(t.ID) == "" || strings.TrimSpace(t.Name) == "" {
		return ErrMissingScope
	}
	if t.Status != TenantActive && t.Status != TenantSuspended {
		return ErrInvalidTransition
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.tenants[t.ID]; ok {
		return ErrDuplicate
	}
	r.tenants[t.ID] = &t
	return nil
}

func (r *MemoryRepository) GetTenantFromMemoryRepository(scope Scope, id string) (*Tenant, error) {
	scope.TenantID = id
	tid, err := GetTenantIDFromScope(scope)
	if err != nil {
		return nil, err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	t, ok := r.tenants[tid]
	if !ok || t.IsDeleted() {
		return nil, ErrNotFound
	}
	return t, nil
}

func (r *MemoryRepository) TransitionTenant(scope Scope, id string, next TenantStatus) error {
	tid, err := GetTenantIDFromScope(scope)
	if err != nil {
		return err
	}
	if tid != id {
		return ErrTenantMismatch
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	tenant, ok := r.tenants[tid]
	if !ok {
		return ErrNotFound
	}
	if err := tenant.Status.TransitionTo(next); err != nil {
		return err
	}
	tenant.Status = next
	now := scopeTenantTime()
	if next == TenantDeleted {
		tenant.SoftDelete(now)
	} else {
		tenant.Touch(now)
	}
	return nil
}

func (r *MemoryRepository) CreateWorkspace(scope Scope, w Workspace) error {
	tid, err := GetTenantIDFromScope(scope)
	if err != nil {
		return err
	}
	if tid != w.TenantID {
		return ErrTenantMismatch
	}
	if err := w.Validate(); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	tenant, ok := r.tenants[tid]
	if !ok || tenant.IsDeleted() || tenant.Status != TenantActive {
		return ErrNotFound
	}
	if w.Status != WorkspaceActive {
		return ErrInvalidTransition
	}
	k := tid + "/" + w.ID
	if _, ok := r.workspaces[k]; ok {
		return ErrDuplicate
	}
	r.workspaces[k] = &w
	return nil
}

func (r *MemoryRepository) CreateUser(scope Scope, u User) error {
	tid, err := GetTenantIDFromScope(scope)
	if err != nil {
		return err
	}
	if u.TenantID != tid {
		return ErrTenantMismatch
	}
	if strings.TrimSpace(u.ID) == "" || strings.TrimSpace(u.ExternalSubject) == "" {
		return ErrMissingPrincipal
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	tenant, ok := r.tenants[tid]
	if !ok || tenant.IsDeleted() || tenant.Status != TenantActive {
		return ErrNotFound
	}
	if _, ok := r.users[tid+"/"+u.ID]; ok {
		return ErrDuplicate
	}
	for _, existing := range r.users {
		if existing.TenantID == tid && existing.ExternalSubject == u.ExternalSubject {
			return ErrDuplicate
		}
	}
	r.users[tid+"/"+u.ID] = &u
	return nil
}

func (r *MemoryRepository) CreateMembership(scope Scope, m Membership) error {
	tid, err := GetTenantIDFromScope(scope)
	if err != nil {
		return err
	}
	if m.TenantID != tid || (scope.WorkspaceID != "" && scope.WorkspaceID != m.WorkspaceID) {
		return ErrTenantMismatch
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	workspace, ok := r.workspaces[tid+"/"+m.WorkspaceID]
	if !ok || workspace.IsDeleted() || workspace.Status != WorkspaceActive {
		return ErrNotFound
	}
	user, ok := r.users[tid+"/"+m.UserID]
	if !ok || user.IsDeleted() {
		return ErrNotFound
	}
	k := tid + "/" + m.WorkspaceID + "/" + m.UserID
	if _, ok := r.memberships[k]; ok {
		return ErrDuplicate
	}
	for _, roleID := range m.RoleIDs {
		if _, ok := r.roles[tid+"/"+roleID]; !ok {
			return ErrNotFound
		}
	}
	m.RoleIDs = append([]string(nil), m.RoleIDs...)
	r.memberships[k] = &m
	return nil
}

func (r *MemoryRepository) CreateRole(scope Scope, role Role) error {
	tid, err := GetTenantIDFromScope(scope)
	if err != nil {
		return err
	}
	if role.TenantID != tid {
		return ErrTenantMismatch
	}
	if strings.TrimSpace(role.ID) == "" || strings.TrimSpace(role.Name) == "" {
		return ErrMissingScope
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	tenant, ok := r.tenants[tid]
	if !ok || tenant.IsDeleted() || tenant.Status != TenantActive {
		return ErrNotFound
	}
	if _, ok := r.roles[tid+"/"+role.ID]; ok {
		return ErrDuplicate
	}
	for _, existing := range r.roles {
		if existing.TenantID == tid && existing.Name == role.Name {
			return ErrDuplicate
		}
	}
	role.Permissions = append([]string(nil), role.Permissions...)
	r.roles[tid+"/"+role.ID] = &role
	return nil
}

func (r *MemoryRepository) CreateGrant(scope Scope, grant Grant) error {
	tid, err := GetTenantIDFromScope(scope)
	if err != nil {
		return err
	}
	if grant.TenantID != tid {
		return ErrTenantMismatch
	}
	if strings.TrimSpace(grant.ID) == "" || strings.TrimSpace(grant.PrincipalID) == "" ||
		strings.TrimSpace(grant.RoleID) == "" {
		return ErrMissingPrincipal
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	tenant, ok := r.tenants[tid]
	if !ok || tenant.IsDeleted() || tenant.Status != TenantActive {
		return ErrNotFound
	}
	if grant.WorkspaceID != "" {
		workspace, ok := r.workspaces[tid+"/"+grant.WorkspaceID]
		if !ok || workspace.IsDeleted() || workspace.Status != WorkspaceActive {
			return ErrNotFound
		}
	}
	role, ok := r.roles[tid+"/"+grant.RoleID]
	if !ok || role.IsDeleted() {
		return ErrNotFound
	}
	if _, ok := r.users[tid+"/"+grant.PrincipalID]; !ok {
		return ErrNotFound
	}
	if grant.WorkspaceID != "" {
		k := tid + "/" + grant.WorkspaceID + "/" + grant.PrincipalID
		if _, ok := r.memberships[k]; !ok {
			return ErrNotFound
		}
	}
	k := tid + "/" + grant.WorkspaceID + "/" + grant.ID
	if _, ok := r.grants[k]; ok {
		return ErrDuplicate
	}
	r.grants[k] = &grant
	return nil
}

func (r *MemoryRepository) GetWorkspaceFromMemoryRepository(scope Scope, id string) (*Workspace, error) {
	tid, err := GetTenantIDFromScope(scope)
	if err != nil {
		return nil, err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	w, ok := r.workspaces[tid+"/"+id]
	if !ok || w.IsDeleted() {
		return nil, ErrNotFound
	}
	return w, nil
}

func (r *MemoryRepository) TransitionWorkspace(scope Scope, id string, next WorkspaceStatus) error {
	if scope.WorkspaceID != "" && scope.WorkspaceID != id {
		return ErrWorkspaceMismatch
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	tid, err := GetTenantIDFromScope(scope)
	if err != nil {
		return err
	}
	w, ok := r.workspaces[tid+"/"+id]
	if !ok || w.IsDeleted() {
		return ErrNotFound
	}
	if w.TenantID != tid {
		return ErrTenantMismatch
	}
	if err := w.Status.TransitionTo(next); err != nil {
		return err
	}
	w.Status = next
	now := scopeTenantTime()
	if next == WorkspaceDeleted {
		w.SoftDelete(now)
	} else {
		w.Touch(now)
	}
	return nil
}

func scopeTenantTime() time.Time { return time.Now().UTC() }

func (r *MemoryRepository) CreateDocument(scope Scope, d Document) error {
	k, err := key(scope, d.ID)
	if err != nil {
		return err
	}
	if d.TenantID != scope.TenantID || d.WorkspaceID != scope.WorkspaceID {
		return ErrTenantMismatch
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	w, ok := r.workspaces[d.TenantID+"/"+d.WorkspaceID]
	if !ok || w.IsDeleted() || w.Status != WorkspaceActive {
		return ErrNotFound
	}
	tenant, ok := r.tenants[d.TenantID]
	if !ok || tenant.IsDeleted() || tenant.Status != TenantActive {
		return ErrNotFound
	}
	if w.TenantID != d.TenantID {
		return ErrWorkspaceMismatch
	}
	if _, ok := r.documents[k]; ok {
		return ErrDuplicate
	}
	if d.Status != DocumentActive {
		return ErrInvalidTransition
	}
	r.documents[k] = &d
	return nil
}

func (r *MemoryRepository) GetDocument(scope Scope, id string) (*Document, error) {
	k, err := key(scope, id)
	if err != nil {
		return nil, err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	d, ok := r.documents[k]
	if !ok || d.IsDeleted() {
		return nil, ErrNotFound
	}
	return d, nil
}

func (r *MemoryRepository) TransitionDocument(scope Scope, id string, next DocumentStatus) error {
	k, err := key(scope, id)
	if err != nil {
		return err
	}
	if scope.WorkspaceID == "" {
		return ErrMissingScope
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	document, ok := r.documents[k]
	if !ok || document.IsDeleted() {
		return ErrNotFound
	}
	if err := document.Status.TransitionTo(next); err != nil {
		return err
	}
	document.Status = next
	now := scopeTenantTime()
	if next == DocumentDeleted {
		document.SoftDelete(now)
	} else {
		document.Touch(now)
	}
	return nil
}

func (r *MemoryRepository) CreateDocumentVersion(scope Scope, v DocumentVersion) error {
	k, err := key(scope, v.ID)
	if err != nil {
		return err
	}
	if v.TenantID != scope.TenantID || v.WorkspaceID != scope.WorkspaceID {
		return ErrTenantMismatch
	}
	if v.Version < 1 {
		return ErrInvalidDocumentVersion
	}
	if (v.State != VersionPending && v.State != VersionImmutable) ||
		(v.State == VersionImmutable && v.SourceHash == "") {
		return ErrInvalidDocumentVersion
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	doc, ok := r.documents[v.TenantID+"/"+v.WorkspaceID+"/"+v.DocumentID]
	if !ok || doc.IsDeleted() || doc.Status != DocumentActive {
		return ErrNotFound
	}
	if doc.TenantID != v.TenantID || doc.WorkspaceID != v.WorkspaceID {
		return ErrTenantMismatch
	}
	for _, existing := range r.versions {
		if existing.TenantID == v.TenantID && existing.WorkspaceID == v.WorkspaceID &&
			existing.DocumentID == v.DocumentID && existing.Version == v.Version {
			return ErrDuplicate
		}
	}
	r.versions[k] = &v
	return nil
}

func (r *MemoryRepository) GetDocumentVersion(scope Scope, id string) (*DocumentVersion, error) {
	k, err := key(scope, id)
	if err != nil {
		return nil, err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	v, ok := r.versions[k]
	if !ok || v.IsDeleted() {
		return nil, ErrNotFound
	}
	return v, nil
}

func (r *MemoryRepository) CreateSourceReference(scope Scope, s SourceReference) error {
	k, err := key(scope, s.ID)
	if err != nil {
		return err
	}
	if s.TenantID != scope.TenantID || s.WorkspaceID != scope.WorkspaceID {
		return ErrTenantMismatch
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	document, ok := r.documents[s.TenantID+"/"+s.WorkspaceID+"/"+s.DocumentID]
	if !ok || document.IsDeleted() || document.Status != DocumentActive {
		return ErrNotFound
	}
	if _, ok := r.sourceRefs[k]; ok {
		return ErrDuplicate
	}
	r.sourceRefs[k] = &s
	return nil
}

func (r *MemoryRepository) CreateArtifact(scope Scope, a Artifact) error {
	k, err := key(scope, a.ID)
	if err != nil {
		return err
	}
	if a.TenantID != scope.TenantID || a.WorkspaceID != scope.WorkspaceID {
		return ErrTenantMismatch
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.versions[a.TenantID+"/"+a.WorkspaceID+"/"+a.DocumentVersionID]; !ok {
		return ErrNotFound
	}
	if _, ok := r.artifacts[k]; ok {
		return ErrDuplicate
	}
	if a.Kind != ArtifactOriginal && a.Kind != ArtifactExtracted {
		return ErrInvalidDocumentVersion
	}
	r.artifacts[k] = &a
	return nil
}

func (r *MemoryRepository) CreateChunk(scope Scope, c Chunk) error {
	k, err := key(scope, c.ID)
	if err != nil {
		return err
	}
	if c.TenantID != scope.TenantID || c.WorkspaceID != scope.WorkspaceID {
		return ErrTenantMismatch
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.versions[c.TenantID+"/"+c.WorkspaceID+"/"+c.DocumentVersionID]; !ok {
		return ErrNotFound
	}
	if _, ok := r.chunks[k]; ok {
		return ErrDuplicate
	}
	if c.Ordinal < 0 {
		return ErrInvalidDocumentVersion
	}
	if c.ParentChunkID != "" {
		parent, ok := r.chunks[c.TenantID+"/"+c.WorkspaceID+"/"+c.ParentChunkID]
		if !ok || parent.DocumentVersionID != c.DocumentVersionID {
			return ErrNotFound
		}
	}
	r.chunks[k] = &c
	return nil
}

func (r *MemoryRepository) CreateIndexRecord(scope Scope, i IndexRecord) error {
	k, err := key(scope, i.ID)
	if err != nil {
		return err
	}
	if i.TenantID != scope.TenantID || i.WorkspaceID != scope.WorkspaceID {
		return ErrTenantMismatch
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.chunks[i.TenantID+"/"+i.WorkspaceID+"/"+i.ChunkID]; !ok {
		return ErrNotFound
	}
	if _, ok := r.indexes[k]; ok {
		return ErrDuplicate
	}
	r.indexes[k] = &i
	return nil
}

func (r *MemoryRepository) CreateACL(scope Scope, acl DocumentACL) error {
	k, err := key(scope, acl.ID)
	if err != nil {
		return err
	}
	if acl.TenantID != scope.TenantID || acl.WorkspaceID != scope.WorkspaceID {
		return ErrTenantMismatch
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	document, ok := r.documents[acl.TenantID+"/"+acl.WorkspaceID+"/"+acl.DocumentID]
	if !ok || document.IsDeleted() || document.Status != DocumentActive {
		return ErrNotFound
	}
	if _, ok := r.acls[k]; ok {
		return ErrDuplicate
	}
	if !validPrincipalType(acl.PrincipalType) || !validPermission(acl.Permission) ||
		(acl.Effect != ACLEffectAllow && acl.Effect != ACLEffectDeny) ||
		strings.TrimSpace(acl.PrincipalID) == "" {
		return ErrUnauthorized
	}
	if acl.PrincipalType == PrincipalUser {
		if _, ok := r.users[acl.TenantID+"/"+acl.PrincipalID]; !ok {
			return ErrNotFound
		}
		if _, ok := r.memberships[acl.TenantID+"/"+acl.WorkspaceID+"/"+acl.PrincipalID]; !ok {
			return ErrNotFound
		}
	}
	if acl.PrincipalType == PrincipalRole {
		if _, ok := r.roles[acl.TenantID+"/"+acl.PrincipalID]; !ok {
			return ErrNotFound
		}
	}
	r.acls[k] = &acl
	return nil
}

func validPrincipalType(principalType PrincipalType) bool {
	return principalType == PrincipalUser || principalType == PrincipalRole || principalType == PrincipalGroup
}

func validPermission(permission Permission) bool {
	return permission == PermissionRead || permission == PermissionWrite ||
		permission == PermissionAdmin || permission == PermissionDelete
}

func (r *MemoryRepository) GetMembership(scope Scope, userID string) (*Membership, error) {
	k, err := key(scope, "")
	if err != nil {
		return nil, err
	}
	k = strings.TrimSuffix(k, "/")
	r.mu.RLock()
	defer r.mu.RUnlock()
	m, ok := r.memberships[k+"/"+userID]
	if !ok || m.IsDeleted() {
		return nil, ErrNotFound
	}
	result := *m
	result.RoleIDs = append([]string(nil), m.RoleIDs...)
	return &result, nil
}

func (r *MemoryRepository) GetRole(scope Scope, roleID string) (*Role, error) {
	tid, err := GetTenantIDFromScope(scope)
	if err != nil {
		return nil, err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	role, ok := r.roles[tid+"/"+roleID]
	if !ok || role.IsDeleted() {
		return nil, ErrNotFound
	}
	result := *role
	result.Permissions = append([]string(nil), role.Permissions...)
	return &result, nil
}

func (r *MemoryRepository) GetGrant(scope Scope, principalID, roleID string) (*Grant, error) {
	tid, err := GetTenantIDFromScope(scope)
	if err != nil {
		return nil, err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, grant := range r.grants {
		if grant.TenantID == tid &&
			(grant.WorkspaceID == "" || grant.WorkspaceID == scope.WorkspaceID) &&
			grant.PrincipalID == principalID &&
			(grant.RoleID == roleID || roleID == "") &&
			!grant.IsDeleted() {
			return grant, nil
		}
	}
	return nil, ErrNotFound
}

func (r *MemoryRepository) MatchingACLs(scope Scope, documentID, principalID string, principalType PrincipalType) ([]DocumentACL, error) {
	k, err := key(scope, documentID)
	if err != nil {
		return nil, err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]DocumentACL, 0)
	for _, acl := range r.acls {
		if k == acl.TenantID+"/"+acl.WorkspaceID+"/"+acl.DocumentID &&
			!acl.IsDeleted() &&
			acl.PrincipalID == principalID &&
			acl.PrincipalType == principalType {
			out = append(out, *acl)
		}
	}
	return out, nil
}

func (r *MemoryRepository) CreateCredentialReference(scope Scope, credential CredentialReference) error {
	if err := scope.Validate(true); err != nil {
		return err
	}
	if credential.TenantID != scope.TenantID || credential.WorkspaceID != scope.WorkspaceID {
		return ErrTenantMismatch
	}
	if err := credential.Validate(); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if strings.TrimSpace(credential.ID) == "" {
		return ErrMissingScope
	}
	k := scope.TenantID + "/" + scope.WorkspaceID + "/" + credential.ID
	if _, ok := r.credentials[k]; ok {
		return ErrDuplicate
	}
	r.credentials[k] = &credential
	return nil
}

func (r *MemoryRepository) GetCredentialReference(scope Scope, id string) (*CredentialReference, error) {
	k, err := key(scope, id)
	if err != nil {
		return nil, err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	credential, ok := r.credentials[k]
	if !ok || credential.DeletedAt != nil {
		return nil, ErrNotFound
	}
	return credential, nil
}

func (r *MemoryRepository) RecordAudit(scope Scope, event AuditEvent) error {
	if err := scope.Validate(false); err != nil {
		return err
	}
	if event.TenantID != scope.TenantID {
		return ErrTenantMismatch
	}
	if strings.TrimSpace(event.ID) == "" || strings.TrimSpace(event.Action) == "" ||
		(event.Outcome != AuditAllowed && event.Outcome != AuditDenied && event.Outcome != AuditFailed) {
		return ErrMissingScope
	}
	if event.WorkspaceID != "" {
		workspace, err := r.GetWorkspaceFromMemoryRepository(scope, event.WorkspaceID)
		if err != nil {
			return err
		}
		if workspace.TenantID != event.TenantID {
			return ErrWorkspaceMismatch
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, existing := range r.audits {
		if existing.ID == event.ID {
			return ErrDuplicate
		}
	}
	r.audits = append(r.audits, &event)
	return nil
}

func (r *MemoryRepository) Audits(scope Scope) ([]AuditEvent, error) {
	tid, err := GetTenantIDFromScope(scope)
	if err != nil {
		return nil, err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]AuditEvent, 0)
	for _, event := range r.audits {
		if event.TenantID == tid && (scope.WorkspaceID == "" || event.WorkspaceID == scope.WorkspaceID) {
			out = append(out, *event)
		}
	}
	return out, nil
}

func (r *MemoryRepository) CrossTenantCheck(scope Scope, targetTenantID string) error {
	if err := scope.Validate(false); err != nil {
		return err
	}
	if scope.TenantID != targetTenantID {
		return fmt.Errorf("%w: scope tenant %s, target tenant %s", ErrTenantMismatch, scope.TenantID, targetTenantID)
	}
	return nil
}
