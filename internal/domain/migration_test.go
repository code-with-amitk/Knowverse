package domain

import (
	"os"
	"strings"
	"testing"
)

func TestCoreDomainMigrationShape(t *testing.T) {
	up, err := os.ReadFile("../../migrations/001_core_domain.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	down, err := os.ReadFile("../../migrations/001_core_domain.down.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := string(up)

	requiredTables := []string{
		"CREATE TABLE tenants", "CREATE TABLE workspaces", "CREATE TABLE users",
		"CREATE TABLE workspace_memberships", "CREATE TABLE roles", "CREATE TABLE grants",
		"CREATE TABLE sources", "CREATE TABLE documents", "CREATE TABLE document_versions",
		"CREATE TABLE source_references", "CREATE TABLE artifacts", "CREATE TABLE chunks",
		"CREATE TABLE index_records", "CREATE TABLE document_acls", "CREATE TABLE audit_events",
	}
	for _, table := range requiredTables {
		if !strings.Contains(sql, table) {
			t.Errorf("migration missing %s", table)
		}
	}
	if !strings.Contains(sql, "ENABLE ROW LEVEL SECURITY") {
		t.Error("migration missing row-level-security policies")
	}
	if !strings.Contains(sql, "FOREIGN KEY (tenant_id, workspace_id)") {
		t.Error("migration missing composite tenant/workspace ownership")
	}
	if !strings.Contains(sql, "COMMIT;") || !strings.Contains(string(down), "COMMIT;") {
		t.Error("migration transaction markers missing")
	}
}

func TestAuthorizationMigrationShape(t *testing.T) {
	up, err := os.ReadFile("../../migrations/002_authorization_context.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	down, err := os.ReadFile("../../migrations/002_authorization_context.down.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := string(up)
	if !strings.Contains(sql, "CREATE TABLE credential_references") {
		t.Error("authorization migration missing credential references")
	}
	if !strings.Contains(sql, "effect text") || !strings.Contains(sql, "('allow', 'deny')") {
		t.Error("authorization migration missing explicit ACL allow/deny effects")
	}
	if !strings.Contains(sql, "ENABLE ROW LEVEL SECURITY") {
		t.Error("authorization migration missing credential RLS")
	}
	if !strings.Contains(string(down), "DROP TABLE IF EXISTS credential_references") {
		t.Error("authorization down migration missing credential cleanup")
	}
}
