package security

import (
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/code-with-amitk/knowverse/internal/domain"
)

var ErrAuditFailure = errors.New("authorization audit failed")

type Authorizer struct {
	repository *domain.MemoryRepository
}

func NewAuthorizer(repository *domain.MemoryRepository) *Authorizer {
	return &Authorizer{repository: repository}
}

func (a *Authorizer) Authorize(auth AuthorizationContext, documentID string, permission domain.Permission) (bool, error) {
	// TenantId, workspaceId, PrincipalID are not null
	if err := auth.Validate(); err != nil {
		return false, a.denied(auth, documentID, err.Error(), err)
	}
	if a.repository == nil {
		err := domain.ErrUnauthorized
		return false, a.denied(auth, documentID, err.Error(), err)
	}
	tenant, err := a.repository.GetTenantFromMemoryRepository(auth.Scope, auth.Scope.TenantID)
	if err != nil || tenant.Status != domain.TenantActive {
		return false, a.denied(auth, documentID, "tenant is not active", domain.ErrUnauthorized)
	}
	workspace, err := a.repository.GetWorkspaceFromMemoryRepository(auth.Scope, auth.Scope.WorkspaceID)
	if err != nil || workspace.Status != domain.WorkspaceActive {
		return false, a.denied(auth, documentID, "workspace is not active", domain.ErrUnauthorized)
	}
	if documentID != "" {
		document, err := a.repository.GetDocument(auth.Scope, documentID)
		if err != nil || document.Status != domain.DocumentActive {
			return false, a.denied(auth, documentID, "document is outside the authorized scope", domain.ErrUnauthorized)
		}
	}

	membership, err := a.repository.GetMembership(auth.Scope, auth.PrincipalID)
	if err != nil {
		return false, a.denied(auth, documentID, err.Error(), domain.ErrUnauthorized)
	}

	rbacAllowed := false
	roleIDs := append([]string{}, membership.RoleIDs...)
	roleIDs = append(roleIDs, auth.Roles...)

	for _, roleID := range uniqueStrings(roleIDs) {
		role, roleErr := a.repository.GetRole(auth.Scope, roleID)
		if roleErr != nil {
			continue
		}
		membershipRole := contains(membership.RoleIDs, roleID)
		if !membershipRole {
			if _, grantErr := a.repository.GetGrant(auth.Scope, auth.PrincipalID, roleID); grantErr != nil {
				continue
			}
		}
		for _, allowedPermission := range role.Permissions {
			if permissionMatches(domain.Permission(allowedPermission), permission) {
				rbacAllowed = true
				break
			}
		}
	}

	if !rbacAllowed {
		return false, a.denied(auth, documentID, "RBAC denied", domain.ErrUnauthorized)
	}

	if documentID != "" {
		denyMatched, allowMatched, err := a.evaluateACL(auth, documentID, permission)
		if err != nil {
			return false, a.denied(auth, documentID, err.Error(), err)
		}
		if denyMatched {
			return false, a.denied(auth, documentID, "document ACL deny", domain.ErrUnauthorized)
		}
		if allowMatched {
			if err := a.audit(auth, "authorize", documentID, domain.AuditAllowed, "document ACL allow"); err != nil {
				return false, fmt.Errorf("%w: %w", ErrAuditFailure, err)
			}
			return true, nil
		}
	}

	if err := a.audit(auth, "authorize", documentID, domain.AuditAllowed, "RBAC allow"); err != nil {
		return false, fmt.Errorf("%w: %w", ErrAuditFailure, err)
	}
	return true, nil
}

func (a *Authorizer) denied(auth AuthorizationContext, targetID, reason string, denial error) error {
	if err := a.audit(auth, "authorize", targetID, domain.AuditDenied, reason); err != nil {
		return errors.Join(denial, fmt.Errorf("%w: %w", ErrAuditFailure, err))
	}
	return denial
}

func (a *Authorizer) evaluateACL(auth AuthorizationContext, documentID string, permission domain.Permission) (deny, allow bool, err error) {
	principals := []struct {
		typ domain.PrincipalType
		ids []string
	}{
		{domain.PrincipalUser, []string{auth.PrincipalID}},
		{domain.PrincipalRole, append([]string{}, auth.Roles...)},
		{domain.PrincipalGroup, append([]string{}, auth.GroupIDs...)},
	}

	for _, principal := range principals {
		for _, id := range uniqueStrings(principal.ids) {
			acls, aclErr := a.repository.MatchingACLs(auth.Scope, documentID, id, principal.typ)
			if aclErr != nil {
				return false, false, aclErr
			}
			for _, acl := range acls {
				if acl.Permission != permission {
					continue
				}
				if acl.Effect == domain.ACLEffectDeny {
					deny = true
				}
				if acl.Effect == domain.ACLEffectAllow {
					allow = true
				}
			}
		}
	}
	if deny {
		return true, false, nil
	}
	if allow {
		return false, true, nil
	}
	return false, false, nil
}

func permissionMatches(allowed, requested domain.Permission) bool {
	allowedText := strings.ToLower(strings.TrimSpace(string(allowed)))
	requestedText := strings.ToLower(strings.TrimSpace(string(requested)))
	if allowedText == "*" || allowedText == "admin" || allowedText == "admin:"+requestedText {
		return true
	}
	return allowedText == requestedText ||
		allowedText == "document."+requestedText ||
		allowedText == "document:*"
}

func uniqueStrings(values []string) []string {
	seen := make(map[string]struct{})
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}

func contains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func (a *Authorizer) audit(auth AuthorizationContext, action, targetID string, outcome domain.AuditOutcome, reason string) error {
	if a.repository == nil {
		return domain.ErrUnauthorized
	}
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return fmt.Errorf("generate authorization audit ID: %w", err)
	}
	id[6] = (id[6] & 0x0f) | 0x40
	id[8] = (id[8] & 0x3f) | 0x80
	event := domain.AuditEvent{
		ID:          fmt.Sprintf("%x-%x-%x-%x-%x", id[0:4], id[4:6], id[6:8], id[8:10], id[10:16]),
		TenantID:    auth.Scope.TenantID,
		WorkspaceID: auth.Scope.WorkspaceID,
		ActorID:     auth.PrincipalID,
		Action:      action,
		TargetType:  "document",
		TargetID:    targetID,
		Outcome:     outcome,
		Reason:      reason,
		TraceID:     auth.TraceID,
		AuditFields: domain.NewAuditFields(time.Now().UTC()),
	}
	return a.repository.RecordAudit(auth.Scope, event)
}
