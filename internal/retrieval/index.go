// Package retrieval provides tenant-scoped hybrid search and citation assembly.
package retrieval

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"sort"
	"strings"
	"sync"
	"unicode"

	"github.com/code-with-amitk/knowverse/internal/domain"
	"github.com/code-with-amitk/knowverse/internal/models"
)

var ErrNoEvidence = errors.New("no sufficiently relevant evidence found")

type Scope = domain.Scope

type Chunk struct {
	ID                string
	TenantID          string
	WorkspaceID       string
	DocumentID        string
	DocumentVersionID string
	SourceID          string
	SourceName        string
	ParentChunkID     string
	CanonicalText     string
	Embedding         []float64
	Ordinal           int
	StartOffset       int
	EndOffset         int
	Metadata          map[string]string
}

type Citation struct {
	DocumentID        string `json:"document_id"`
	DocumentVersionID string `json:"document_version_id"`
	SourceID          string `json:"source_id"`
	SourceName        string `json:"source_name"`
	ChunkID           string `json:"chunk_id"`
	Text              string `json:"text"`
	StartOffset       int    `json:"start_offset"`
	EndOffset         int    `json:"end_offset"`
}

type Candidate struct {
	Chunk   Chunk
	Score   float64
	Vector  float64
	Lexical float64
}

type MetadataFilter map[string]string

type QueryRoute string

const (
	RouteHybrid   QueryRoute = "hybrid"
	RouteExact    QueryRoute = "exact"
	RouteSemantic QueryRoute = "semantic"
)

type QueryPlan struct {
	Query  string
	Route  QueryRoute
	Filter MetadataFilter
}

type Reranker interface {
	Rerank(context.Context, string, []Candidate) ([]Candidate, error)
}

type Index struct {
	mu     sync.RWMutex
	chunks map[string]Chunk //Map
	logger *slog.Logger
}

func NewIndex(logger *slog.Logger) *Index {
	if logger == nil {
		panic("logger is required")
	}
	return &Index{
		chunks: make(map[string]Chunk), //Init empty map
		logger: logger,
	}
}

func chunkKey(scope Scope, id string) string {
	return scope.TenantID + "/" + scope.WorkspaceID + "/" + id
}

func (i *Index) Upsert(scope Scope, chunk Chunk) error {
	return i.UpsertBatch(scope, []Chunk{chunk})
}

func (i *Index) UpsertBatch(scope Scope, chunks []Chunk) error {
	if err := scope.Validate(true); err != nil {
		return err
	}
	for _, chunk := range chunks {
		if chunk.ID == "" || chunk.DocumentID == "" || chunk.CanonicalText == "" {
			return errors.New("chunk identity, document, and text are required")
		}
		if chunk.TenantID != scope.TenantID || chunk.WorkspaceID != scope.WorkspaceID {
			return domain.ErrTenantMismatch
		}
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	for _, chunk := range chunks {
		chunk.Embedding = append([]float64(nil), chunk.Embedding...)
		chunk.Metadata = cloneMetadata(chunk.Metadata)
		i.chunks[chunkKey(scope, chunk.ID)] = chunk
	}
	return nil
}

func (i *Index) Search(scope Scope, query string, embedding []float64, limit int) ([]Candidate, error) {
	return i.SearchFiltered(scope, query, embedding, limit, nil)
}

func (i *Index) SearchFiltered(scope Scope, query string, embedding []float64,
	limit int, filter MetadataFilter) ([]Candidate, error) {

	i.logger.Debug("SearchFiltered()")

	if err := scope.Validate(true); err != nil {
		return nil, err
	}
	if strings.TrimSpace(query) == "" {
		return nil, errors.New("query is required")
	}
	if limit <= 0 {
		return nil, errors.New("limit must be positive")
	}
	i.mu.RLock()
	defer i.mu.RUnlock()

	// Chunk? https://github.com/code-with-amitk/Code-examples/tree/master/Machine_Learning/RAG_Pipeline/Code/RAG_Pipeline_VPN_Firewall_logs
	// Create slice of struct Chunk (len=0)
	// allocates a slice header pointing to an empty backing array
	// https://code-with-amitk.github.io/Languages/Programming/Go/Collections.html#slices
	scoped := make([]Chunk, 0)

	// HashMap [key]value
	// https://code-with-amitk.github.io/Languages/Programming/C++/STL/Containers/Associative_Containers/unordered_map/Functions.html
	documentFrequency := make(map[string]int)

	var totalLength int
	for _, chunk := range i.chunks {
		if chunk.TenantID != scope.TenantID || chunk.WorkspaceID != scope.WorkspaceID {
			continue
		}
		if !matchesFilter(chunk.Metadata, filter) {
			continue
		}
		scoped = append(scoped, chunk)
		terms := termFrequencies(chunk.CanonicalText)
		totalLength += tokenCount(terms)
		for term := range terms {
			documentFrequency[term]++
		}
	}
	queryTerms := termFrequencies(query)
	averageLength := 1.0
	if len(scoped) > 0 && totalLength > 0 {
		averageLength = float64(totalLength) / float64(len(scoped))
	}
	candidates := make([]Candidate, 0, len(scoped))
	for _, chunk := range scoped {
		vector := cosine(embedding, chunk.Embedding)
		lexical := bm25(queryTerms, termFrequencies(chunk.CanonicalText), documentFrequency, len(scoped), averageLength)
		score := 0.65*math.Max(0, vector) + 0.35*lexical
		if score <= 0 {
			continue
		}
		candidates = append(candidates, Candidate{Chunk: chunk, Score: score, Vector: vector, Lexical: lexical})
	}
	sort.Slice(candidates, func(a, b int) bool { return candidates[a].Score > candidates[b].Score })
	if len(candidates) > limit {
		candidates = candidates[:limit]
	}
	return candidates, nil
}

func BuildQueryPlan(query string, filter MetadataFilter) (QueryPlan, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return QueryPlan{}, errors.New("query is required")
	}
	route := RouteHybrid
	if strings.ContainsAny(query, "\"'") || containsIdentifier(query) {
		route = RouteExact
	} else if len(strings.Fields(query)) <= 3 {
		route = RouteSemantic
	}
	copied := make(MetadataFilter, len(filter))
	for key, value := range filter {
		copied[key] = value
	}
	return QueryPlan{Query: query, Route: route, Filter: copied}, nil
}

func matchesFilter(metadata map[string]string, filter MetadataFilter) bool {
	for key, value := range filter {
		if metadata[key] != value {
			return false
		}
	}
	return true
}

func containsIdentifier(query string) bool {
	for _, character := range query {
		if unicode.IsDigit(character) {
			return true
		}
	}
	return false
}

func ApplyReranker(ctx context.Context, reranker Reranker, query string, candidates []Candidate) ([]Candidate, error) {
	if reranker == nil {
		return candidates, nil
	}
	return reranker.Rerank(ctx, query, candidates)
}

type StructuredQuery struct {
	Table     string
	Columns   []string
	Aggregate string
	Filters   map[string]string
	Limit     int
	TenantID  string
}

func ValidateStructuredQuery(query StructuredQuery, tenantID string, allowlist map[string]map[string]bool) error {
	if query.TenantID == "" || query.TenantID != tenantID {
		return domain.ErrTenantMismatch
	}
	columns, ok := allowlist[query.Table]
	if !ok {
		return errors.New("structured query table is not allowlisted")
	}
	if query.Limit < 1 || query.Limit > 100 {
		return errors.New("structured query limit must be between 1 and 100")
	}
	if len(query.Columns) == 0 {
		return errors.New("structured query requires at least one column")
	}
	for _, column := range query.Columns {
		if !columns[column] {
			return errors.New("structured query column is not allowlisted")
		}
	}
	for column := range query.Filters {
		if !columns[column] {
			return errors.New("structured query filter is not allowlisted")
		}
	}
	switch query.Aggregate {
	case "", "count", "sum", "min", "max":
	default:
		return errors.New("structured query aggregate is not allowed")
	}
	if query.Aggregate != "" && query.Aggregate != "count" && len(query.Columns) != 1 {
		return errors.New("numeric aggregate must target exactly one column")
	}
	return nil
}

func (i *Index) AddText(ctx context.Context, provider models.EmbeddingProvider,
	scope Scope, documentID, versionID, sourceID, sourceName,
	text string, chunkSize, overlap int) ([]Chunk, error) {

	i.logger.Warn(
		"Inside AddText() ",
		"documentId", documentID,
		"chunkSize", chunkSize,
		"chunk overlap size", overlap,
		"text", text)

	// if tenantID & workspaceID not null
	if err := scope.Validate(true); err != nil {
		i.logger.ErrorContext(ctx, "scope validation failed",
			"document_id", documentID,
			"error", err,
		)
		return nil, err
	}

	parts, err := i.SplitTextIntoChunks(text, chunkSize, overlap)
	if err != nil {
		i.logger.ErrorContext(ctx, "text splitting failed",
			"document_id", documentID,
			"error", err,
		)
		return nil, err
	}

	result := make([]Chunk, 0, len(parts))
	for ordinal, part := range parts {
		vector, _, err := provider.Embed(ctx, part.Text)
		if err != nil {
			i.logger.ErrorContext(ctx, "Provider Embedding failed",
				"document_id", documentID,
				"error", err,
			)
			return nil, err
		}
		chunk := Chunk{
			ID:       documentID + ":" + versionID + ":" + intString(ordinal),
			TenantID: scope.TenantID, WorkspaceID: scope.WorkspaceID,
			DocumentID: documentID, DocumentVersionID: versionID,
			SourceID: sourceID, SourceName: sourceName,
			CanonicalText: part.Text, Embedding: vector, Ordinal: ordinal,
			StartOffset: part.Start, EndOffset: part.End,
		}
		result = append(result, chunk)
	}
	if err := i.UpsertBatch(scope, result); err != nil {
		return nil, err
	}
	return result, nil
}

func cloneMetadata(source map[string]string) map[string]string {
	if source == nil {
		return nil
	}
	copy := make(map[string]string, len(source))
	for key, value := range source {
		copy[key] = value
	}
	return copy
}

func (i *Index) Retrieve(ctx context.Context, provider models.EmbeddingProvider,
	scope Scope, query string, limit int) ([]Candidate, error) {

	i.logger.Debug("Retrieve()")

	embedding, _, err := provider.Embed(ctx, query)
	if err != nil {
		return nil, err
	}
	i.logger.Debug("Embedding calculated successfully")

	candidates, err := i.Search(scope, query, embedding, limit)
	if err != nil {
		return nil, err
	}
	if len(candidates) == 0 || candidates[0].Score < 0.18 {
		return nil, ErrNoEvidence
	}
	return candidates, nil
}

func Citations(candidates []Candidate) []Citation {
	out := make([]Citation, 0, len(candidates))
	for _, candidate := range candidates {
		out = append(out, Citation{
			DocumentID:        candidate.Chunk.DocumentID,
			DocumentVersionID: candidate.Chunk.DocumentVersionID,
			SourceID:          candidate.Chunk.SourceID, SourceName: candidate.Chunk.SourceName,
			ChunkID: candidate.Chunk.ID, Text: candidate.Chunk.CanonicalText,
			StartOffset: candidate.Chunk.StartOffset, EndOffset: candidate.Chunk.EndOffset,
		})
	}
	return out
}

type TextPart struct {
	Text       string
	Start, End int
}

func (i *Index) SplitTextIntoChunks(text string, chunkSize, chunkOverlap int) ([]TextPart, error) {

	// rune(int32) converts a UTF-8 encoded string into a slice of individual characters so we can safely index, count, or modify them.
	// text:"=a😀b ", chunkSize=2, chunkOverlap = 0
	// runes: "="[97 128512 98]",
	// parts:"="[{Text:a😀 Start:0 End:2} {Text:b Start:2 End:3}]"

	// text"="one two three four" chunkSize=8 chunkOverlap=2
	// runes="[111 110 101 32 116 119 111 32 116 104 114 101 101 32 102 111 117 114]" len(runes)=18
	// parts="[{Text:one two  Start:0 End:8} {Text:o three  Start:6 End:14} {Text:e four Start:12 End:18}]"
	runes := []rune(text)
	if chunkSize <= 0 || chunkOverlap < 0 || chunkOverlap >= chunkSize {
		return nil, errors.New("chunk size must be positive and overlap must be smaller than size")
	}
	lrunes := len(runes)
	if lrunes == 0 {
		return nil, errors.New("document text is empty")
	}
	i.logger.Warn("SplitText()",
		", text", text,
		"chunkSize", chunkSize,
		"chunkOverlap", chunkOverlap,
		"runes", runes,
		"len(runes)", lrunes)

	// Slice of TextPart, init to 0.
	parts := make([]TextPart, 0, (len(runes)+chunkSize-1)/(chunkSize-chunkOverlap))

	for start := 0; start < lrunes; {
		end := start + chunkSize
		if end > lrunes {
			end = lrunes
		}
		parts = append(parts, TextPart{
			Text: string(runes[start:end]), Start: start, End: end,
		})
		if end == len(runes) {
			break
		}
		start = end - chunkOverlap
	}
	i.logger.Warn("SplitText()",
		"parts", parts)

	return parts, nil
}

func cosine(a, b []float64) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	var dot, normA, normB float64
	for index := range a {
		dot += a[index] * b[index]
		normA += a[index] * a[index]
		normB += b[index] * b[index]
	}
	if normA == 0 || normB == 0 {
		return 0
	}
	return dot / (math.Sqrt(normA) * math.Sqrt(normB))
}

func termFrequencies(text string) map[string]int {
	out := make(map[string]int)
	for _, term := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r)
	}) {
		if len(term) > 1 {
			out[term]++
		}
	}
	return out
}

func tokenCount(terms map[string]int) int {
	count := 0
	for _, frequency := range terms {
		count += frequency
	}
	return count
}

func bm25(query, document map[string]int, documentFrequency map[string]int, documentCount int, averageLength float64) float64 {
	if documentCount == 0 || len(query) == 0 || len(document) == 0 {
		return 0
	}
	const k1 = 1.2
	const b = 0.75
	length := float64(tokenCount(document))
	score := 0.0
	for term := range query {
		tf := float64(document[term])
		if tf == 0 {
			continue
		}
		df := float64(documentFrequency[term])
		idf := math.Log(1 + (float64(documentCount)-df+0.5)/(df+0.5))
		normalizer := tf + k1*(1-b+b*length/averageLength)
		score += idf * tf * (k1 + 1) / normalizer
	}
	return score / (score + 1)
}

func intString(value int) string {
	const digits = "0123456789"
	if value == 0 {
		return "0"
	}
	var buffer [20]byte
	position := len(buffer)
	for value > 0 {
		position--
		buffer[position] = digits[value%10]
		value /= 10
	}
	return string(buffer[position:])
}
