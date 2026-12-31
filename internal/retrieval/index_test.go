package retrieval

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"testing"

	"github.com/code-with-amitk/knowverse/internal/domain"
	"github.com/code-with-amitk/knowverse/internal/models"
)

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelDebug,
	}))
}

type fakeEmbedder struct{}

func (fakeEmbedder) Embed(_ context.Context, text string) ([]float64, models.Usage, error) {
	if text == "unrelated query" {
		return []float64{-1, 0}, models.Usage{}, nil
	}
	return []float64{1, 0}, models.Usage{}, nil
}

type failSecondEmbedder struct{ calls int }

func (f *failSecondEmbedder) Embed(_ context.Context, _ string) ([]float64, models.Usage, error) {
	f.calls++
	if f.calls == 2 {
		return nil, models.Usage{}, errors.New("embedding unavailable")
	}
	return []float64{1, 0}, models.Usage{}, nil
}

func TestHybridSearchIsTenantScopedAndCitesOffsets(t *testing.T) {
	index := NewIndex(testLogger())
	scope := domain.Scope{TenantID: "tenant-a", WorkspaceID: "workspace-a"}
	chunk := Chunk{
		ID: "chunk-a", TenantID: scope.TenantID, WorkspaceID: scope.WorkspaceID,
		DocumentID: "document-a", DocumentVersionID: "version-a", SourceID: "source-a",
		SourceName: "minutes.txt", CanonicalText: "The meeting approved the roof repairs.",
		Embedding: []float64{1, 0}, StartOffset: 10, EndOffset: 48,
		Metadata: map[string]string{"category": "minutes"},
	}
	if err := index.Upsert(scope, chunk); err != nil {
		t.Fatal(err)
	}
	results, err := index.Retrieve(context.Background(), fakeEmbedder{}, scope, "roof repairs", 4)
	if err != nil {
		t.Fatal(err)
	}
	citations := Citations(results)
	if len(citations) != 1 || citations[0].SourceName != "minutes.txt" ||
		citations[0].StartOffset != 10 || citations[0].EndOffset != 48 {
		t.Fatalf("citation metadata incomplete: %+v", citations)
	}
	filtered, err := index.SearchFiltered(
		scope, "roof repairs", []float64{1, 0}, 4,
		MetadataFilter{"category": "invoice"},
	)
	if err != nil || len(filtered) != 0 {
		t.Fatalf("metadata filter was not applied: candidates=%+v err=%v", filtered, err)
	}
	crossTenant := domain.Scope{TenantID: "tenant-b", WorkspaceID: "workspace-a"}
	if _, err := index.Retrieve(context.Background(), fakeEmbedder{}, crossTenant, "roof repairs", 4); !errors.Is(err, ErrNoEvidence) {
		t.Fatalf("cross-tenant results were returned: %v", err)
	}
}

func TestQueryPlanningAndStructuredQueryAllowlist(t *testing.T) {
	plan, err := BuildQueryPlan(`invoice "INV-204"`, MetadataFilter{"document_type": "invoice"})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Route != RouteExact || plan.Filter["document_type"] != "invoice" {
		t.Fatalf("query plan is incomplete: %+v", plan)
	}
	allowlist := map[string]map[string]bool{
		"invoice_summary": {"vendor": true, "amount": true, "tenant_id": true},
	}
	valid := StructuredQuery{
		Table: "invoice_summary", Columns: []string{"amount"}, Aggregate: "sum",
		Filters: map[string]string{"vendor": "Acme"}, Limit: 10, TenantID: "tenant-a",
	}
	if err := ValidateStructuredQuery(valid, "tenant-a", allowlist); err != nil {
		t.Fatalf("allowlisted structured query rejected: %v", err)
	}
	valid.Table = "invoices; DROP TABLE users"
	if err := ValidateStructuredQuery(valid, "tenant-a", allowlist); err == nil {
		t.Fatal("unallowlisted SQL-like table was accepted")
	}
	valid.Table = "invoice_summary"
	valid.TenantID = "tenant-b"
	if err := ValidateStructuredQuery(valid, "tenant-a", allowlist); !errors.Is(err, domain.ErrTenantMismatch) {
		t.Fatalf("cross-tenant structured query accepted: %v", err)
	}
}

func TestNoAnswerWhenEvidenceIsWeak(t *testing.T) {
	index := NewIndex(testLogger())
	scope := domain.Scope{TenantID: "tenant-a", WorkspaceID: "workspace-a"}
	chunk := Chunk{
		ID: "chunk-a", TenantID: scope.TenantID, WorkspaceID: scope.WorkspaceID,
		DocumentID: "document-a", CanonicalText: "A topic unrelated to the user's question.",
		Embedding: []float64{1, 0},
	}
	if err := index.Upsert(scope, chunk); err != nil {
		t.Fatal(err)
	}
	if _, err := index.Retrieve(context.Background(), fakeEmbedder{}, scope, "unrelated query", 4); !errors.Is(err, ErrNoEvidence) {
		t.Fatalf("weak evidence did not result in no-answer: %v", err)
	}
}

func TestChunkOffsetsAreSourceCharacterOffsets(t *testing.T) {
	i := NewIndex(testLogger())
	i.logger.Debug("inside TestChunkOffsetsAreSourceCharacterOffsets()")
	parts, err := i.SplitTextIntoChunks("one two three four", 8, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) < 2 || parts[0].Start != 0 || parts[1].Start != 6 {
		t.Fatalf("unexpected chunks: %+v", parts)
	}
	emoji, err := i.SplitTextIntoChunks("a😀b", 2, 0)
	if err != nil {
		t.Fatal(err)
	}
	if emoji[0].Text != "a😀" || emoji[1].Text != "b" {
		t.Fatalf("rune boundaries were corrupted: %+v", emoji)
	}
}

func TestFailedEmbeddingDoesNotPartiallyIndexDocument(t *testing.T) {
	index := NewIndex(testLogger())
	scope := domain.Scope{TenantID: "tenant-a", WorkspaceID: "workspace-a"}
	provider := &failSecondEmbedder{}
	if _, err := index.AddText(
		context.Background(), provider, scope,
		"document-a", "version-a", "source-a", "notes.txt",
		"first chunk; second chunk", 10, 0,
	); err == nil {
		t.Fatal("expected second chunk embedding to fail")
	}
	chunks, err := index.Search(scope, "first", []float64{1, 0}, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(chunks) != 0 {
		t.Fatal("partial chunks remained indexed after batch failure")
	}
}
