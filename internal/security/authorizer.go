package security

import (
	"fmt"
	"strings"
	"time"

	"github.com/code-with-amitk/knowverse/internal/domain"
)

type Authorizer struct {
	repository *domain.MemoryRepository
}

func NewAuthorizer(repository *domain.MemoryRepository) *Authorizer {
	return &Authorizer{repository: repository}
}

func (a *Authorizer) Authorize(auth AuthorizationContext, documentID string, permission domain.Permission) (bool, error) {
	if err := auth.Validate(); err != nil {
		a.audit(auth, "authorize", documentID, domain.AuditDenied, err.Error())
		return false, err
	}
	if a.repository == nil {
		err := domain.ErrUnauthorized
		a.audit(auth, "authorize", documentID, domain.AuditDenied, err.Error())
		return false, err
	}

	membership, err := a.repository.GetMembership(auth.Scope, auth.PrincipalID)
	if err != nil {
		a.audit(auth, "authorize", documentID, domain.AuditDenied, err.Error())
		return false, domain.ErrUnauthorized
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
		a.audit(auth, "authorize", documentID, domain.AuditDenied, "RBAC denied")
		return false, domain.ErrUnauthorized
	}

	denyMatched, allowMatched, err := a.evaluateACL(auth, documentID, permission)
	if err != nil {
		a.audit(auth, "authorize", documentID, domain.AuditDenied, err.Error())
		return false, err
	}
	if denyMatched {
		a.audit(auth, "authorize", documentID, domain.AuditDenied, "document ACL deny")
		return false, domain.ErrUnauthorized
	}
	if allowMatched {
		a.audit(auth, "authorize", documentID, domain.AuditAllowed, "document ACL allow")
		return true, nil
	}

	a.audit(auth, "authorize", documentID, domain.AuditAllowed, "RBAC allow")
	return true, nil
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

	hasRule := false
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
				hasRule = true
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
	_ = hasRule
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

func (a *Authorizer) audit(auth AuthorizationContext, action, targetID string, outcome domain.AuditOutcome, reason string) {
	if a.repository == nil {
		return
	}
	event := domain.AuditEvent{
		ID:          fmt.Sprintf("audit-%d", time.Now().UnixNano()),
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
	_ = a.repository.RecordAudit(auth.Scope, event)
}
