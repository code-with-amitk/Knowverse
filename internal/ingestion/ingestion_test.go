package ingestion

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/code-with-amitk/knowverse/internal/domain"
)

func ingestionScope() domain.Scope {
	return domain.Scope{TenantID: "tenant-a", WorkspaceID: "workspace-a"}
}

func testOrchestrator() *Orchestrator {
	store := NewMemoryObjectStore()
	registry := NewConnectorRegistry()
	_ = registry.Register(NewDirectUploadConnector(store))
	return NewOrchestrator(registry, store, RetryPolicy{
		MaxAttempts: 2,
		BaseDelay:   time.Millisecond,
		MaxDelay:    time.Second,
	})
}

func TestSubmitIsIdempotent(t *testing.T) {
	orchestrator := testOrchestrator()
	scope := ingestionScope()
	change := SourceChange{
		Type: ChangeUpsert, ExternalID: "document-a",
		LogicalURI: "upload://a", SHA256: "hash-a",
	}
	first, err := orchestrator.Submit(context.Background(), scope, "user-a", "trace-a", "source-a", "job-a", change)
	if err != nil {
		t.Fatal(err)
	}
	second, err := orchestrator.Submit(context.Background(), scope, "user-a", "trace-a", "source-a", "job-a", change)
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatal("same idempotency key returned separate jobs")
	}
}

func TestProcessingDeduplicatesAndPreservesLineage(t *testing.T) {
	orchestrator := testOrchestrator()
	scope := ingestionScope()
	change := SourceChange{
		Type: ChangeUpsert, ExternalID: "document-a",
		LogicalURI: "upload://a", SHA256: "hash-a",
	}
	if _, err := orchestrator.Submit(context.Background(), scope, "user-a", "trace-a", "source-a", "job-a", change); err != nil {
		t.Fatal(err)
	}
	first, err := orchestrator.Process(context.Background(), scope, "job-a")
	if err != nil {
		t.Fatal(err)
	}
	if first.State != JobSucceeded {
		t.Fatalf("job did not succeed: %s", first.State)
	}
	lineage, err := orchestrator.Lineage(scope, "job-a")
	if err != nil {
		t.Fatal(err)
	}
	if lineage.SourceID != "source-a" || lineage.DocumentID != "document-a" ||
		lineage.DocumentVersionID == "" || lineage.ArtifactID == "" {
		t.Fatalf("incomplete lineage: %+v", lineage)
	}

	if _, err := orchestrator.Submit(context.Background(), scope, "user-a", "trace-a", "source-a", "job-b", change); err != nil {
		t.Fatal(err)
	}
	second, err := orchestrator.Process(context.Background(), scope, "job-b")
	if err != nil {
		t.Fatal(err)
	}
	if second.State != JobSucceeded {
		t.Fatalf("duplicate job did not complete: %s", second.State)
	}
}

func TestCursorAndSyncTenantScope(t *testing.T) {
	orchestrator := testOrchestrator()
	scope := ingestionScope()
	result, err := orchestrator.Sync(
		context.Background(), scope, "user-a", "trace-a",
		"source-a", "direct_upload", "", "",
	)
	if err != nil {
		t.Fatal(err)
	}
	if result.NextCursor == "" {
		t.Fatal("sync did not produce a cursor")
	}
	cursor, err := orchestrator.Cursor(scope, "source-a")
	if err != nil {
		t.Fatal(err)
	}
	if cursor.Value != result.NextCursor {
		t.Fatalf("cursor mismatch: got %q want %q", cursor.Value, result.NextCursor)
	}
	crossTenant := domain.Scope{TenantID: "tenant-b", WorkspaceID: "workspace-a"}
	if _, err := orchestrator.Cursor(crossTenant, "source-a"); !errors.Is(err, ErrInvalidCursor) {
		t.Fatalf("cross-tenant cursor accepted: %v", err)
	}
}

func TestUploadCompletesWithinTenantScope(t *testing.T) {
	store := NewMemoryObjectStore()
	uploads := NewUploadStore(store)
	scope := ingestionScope()
	session, err := uploads.Create(
		scope, "upload-a", "source-a",
		"invoice.pdf", "application/pdf", time.Minute,
	)
	if err != nil {
		t.Fatal(err)
	}
	completed, artifact, err := uploads.Complete(
		context.Background(), scope, session.ID, []byte("pdf-content"),
	)
	if err != nil {
		t.Fatal(err)
	}
	if completed.Status != UploadCompleted || artifact.SHA256 == "" {
		t.Fatalf("upload not completed: session=%+v artifact=%+v", completed, artifact)
	}
	content, err := store.Get(context.Background(), scope, session.ObjectKey)
	if err != nil || string(content) != "pdf-content" {
		t.Fatalf("object storage failed: content=%q err=%v", content, err)
	}
	crossTenant := domain.Scope{TenantID: "tenant-b", WorkspaceID: "workspace-a"}
	if _, err := store.Get(context.Background(), crossTenant, session.ObjectKey); err == nil {
		t.Fatal("cross-tenant object was readable")
	}
}

func TestUploadSessionExpires(t *testing.T) {
	store := NewMemoryObjectStore()
	uploads := NewUploadStore(store)
	scope := ingestionScope()
	session, err := uploads.Create(
		scope, "upload-expired", "source-a",
		"file.pdf", "application/pdf", time.Nanosecond,
	)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Millisecond)
	completed, _, err := uploads.Complete(
		context.Background(), scope, session.ID, []byte("late"),
	)
	if err == nil {
		t.Fatal("expired upload was accepted")
	}
	if completed != nil {
		t.Fatal("expired upload returned a session")
	}
}

func TestDeadLetterAfterBoundedRetries(t *testing.T) {
	orchestrator := testOrchestrator()
	orchestrator.retry = RetryPolicy{
		MaxAttempts: 1,
		BaseDelay:   time.Millisecond,
		MaxDelay:    time.Millisecond,
	}
	scope := ingestionScope()
	change := SourceChange{Type: ChangeType("unknown"), ExternalID: "document-a"}
	if _, err := orchestrator.Submit(
		context.Background(), scope, "user-a", "trace-a",
		"source-a", "job-a", change,
	); err != nil {
		t.Fatal(err)
	}
	job, err := orchestrator.Process(context.Background(), scope, "job-a")
	if !errors.Is(err, ErrMaxRetries) {
		t.Fatalf("terminal retry did not return dead-letter error: %v", err)
	}
	if job.State != JobDeadLetter {
		t.Fatalf("job did not enter dead letter: %s", job.State)
	}
}

func TestIngestionMigrationShape(t *testing.T) {
	up, err := os.ReadFile("../../migrations/003_ingestion.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	down, err := os.ReadFile("../../migrations/003_ingestion.down.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := string(up)
	for _, table := range []string{
		"CREATE TABLE ingestion_jobs",
		"CREATE TABLE source_cursors",
		"CREATE TABLE upload_sessions",
		"CREATE TABLE ingestion_lineage",
	} {
		if !strings.Contains(sql, table) {
			t.Errorf("migration missing %s", table)
		}
	}
	if !strings.Contains(sql, "ENABLE ROW LEVEL SECURITY") {
		t.Error("ingestion migration missing row-level security")
	}
	if !strings.Contains(sql, "UNIQUE (tenant_id, workspace_id, idempotency_key)") {
		t.Error("ingestion migration missing tenant idempotency key")
	}
	if !strings.Contains(string(down), "COMMIT;") {
		t.Error("ingestion down migration is not transactional")
	}
}
