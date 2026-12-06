package ingestion

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/code-with-amitk/knowverse/internal/domain"
)

type JobState string

const (
	JobQueued     JobState = "queued"
	JobRunning    JobState = "running"
	JobRetry      JobState = "retry"
	JobSucceeded  JobState = "succeeded"
	JobDeadLetter JobState = "dead_letter"
)

type IngestionJob struct {
	ID             string
	TenantID       string
	WorkspaceID    string
	PrincipalID    string
	TraceID        string
	IdempotencyKey string
	SourceID       string
	Change         SourceChange
	State          JobState
	Attempts       int
	NextRunAt      time.Time
	LastError      string
	AuditFields    domain.AuditFields
}

type IngestionEvent struct {
	Type        string
	TenantID    string
	WorkspaceID string
	SourceID    string
	TraceID     string
	DocumentID  string
	Outcome     string
	Reason      string
}

type Lineage struct {
	TenantID          string
	WorkspaceID       string
	SourceID          string
	DocumentID        string
	DocumentVersionID string
	ArtifactID        string
	ChunkIDs          []string
	IndexIDs          []string
}

type Orchestrator struct {
	mu         sync.RWMutex
	registry   *ConnectorRegistry
	store      ObjectStore
	jobs       map[string]*IngestionJob
	cursors    map[string]*Cursor
	duplicates map[string]string
	lineage    map[string]Lineage
	events     []IngestionEvent
	retry      RetryPolicy
}

func NewOrchestrator(registry *ConnectorRegistry, store ObjectStore, retry RetryPolicy) *Orchestrator {
	if retry.MaxAttempts < 1 {
		retry.MaxAttempts = 1
	}
	if retry.BaseDelay <= 0 {
		retry.BaseDelay = time.Second
	}
	if retry.MaxDelay < retry.BaseDelay {
		retry.MaxDelay = retry.BaseDelay
	}
	return &Orchestrator{
		registry: registry, store: store,
		jobs: make(map[string]*IngestionJob), cursors: make(map[string]*Cursor),
		duplicates: make(map[string]string), lineage: make(map[string]Lineage),
		retry: retry,
	}
}

func (o *Orchestrator) Submit(ctx context.Context, scope domain.Scope, principalID, traceID, sourceID, idempotencyKey string, change SourceChange) (*IngestionJob, error) {
	if err := scope.Validate(true); err != nil {
		return nil, ErrMissingScope
	}
	if strings.TrimSpace(principalID) == "" || strings.TrimSpace(traceID) == "" || strings.TrimSpace(idempotencyKey) == "" {
		return nil, ErrMissingScope
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	key := scope.TenantID + "/" + scope.WorkspaceID + "/" + idempotencyKey
	if existing, ok := o.jobs[key]; ok {
		return existing, nil
	}
	now := time.Now().UTC()
	job := &IngestionJob{
		ID: idempotencyKey, TenantID: scope.TenantID, WorkspaceID: scope.WorkspaceID,
		PrincipalID: principalID, TraceID: traceID, IdempotencyKey: idempotencyKey,
		SourceID: sourceID, Change: change, State: JobQueued, NextRunAt: now,
		AuditFields: domain.NewAuditFields(now),
	}
	o.jobs[key] = job
	o.events = append(o.events, IngestionEvent{
		Type: "ingestion.queued", TenantID: scope.TenantID, WorkspaceID: scope.WorkspaceID,
		SourceID: sourceID, TraceID: traceID, DocumentID: change.ExternalID, Outcome: "queued",
	})
	return job, nil
}

func (o *Orchestrator) Process(ctx context.Context, scope domain.Scope, idempotencyKey string) (*IngestionJob, error) {
	if err := scope.Validate(true); err != nil {
		return nil, ErrMissingScope
	}
	key := scope.TenantID + "/" + scope.WorkspaceID + "/" + idempotencyKey
	o.mu.Lock()
	job, ok := o.jobs[key]
	if !ok {
		o.mu.Unlock()
		return nil, errors.New("ingestion job not found")
	}
	if job.State == JobSucceeded {
		o.mu.Unlock()
		return job, nil
	}
	job.State = JobRunning
	job.Attempts++
	job.AuditFields.Touch(time.Now().UTC())
	o.mu.Unlock()

	if job.Change.Type != ChangeUpsert && job.Change.Type != ChangeDelete {
		return o.failJob(scope, job, "unsupported change type")
	}

	duplicateKey := scope.TenantID + "/" + scope.WorkspaceID + "/" + job.SourceID + "/" + job.Change.LogicalURI + "/" + job.Change.SHA256
	o.mu.Lock()
	if existing, found := o.duplicates[duplicateKey]; found && job.Change.Type == ChangeUpsert {
		job.State = JobSucceeded
		job.AuditFields.Touch(time.Now().UTC())
		o.lineage[job.IdempotencyKey] = o.lineage[existing]
		o.mu.Unlock()
		o.recordEvent(job, "ingestion.deduplicated", existing, "deduplicated", "duplicate source content")
		return job, nil
	}
	o.mu.Unlock()

	if job.Change.Type == ChangeDelete {
		job.State = JobSucceeded
		job.AuditFields.Touch(time.Now().UTC())
		o.recordEvent(job, "ingestion.deleted", job.Change.ExternalID, "succeeded", "")
		return job, nil
	}

	documentID := strings.TrimSpace(job.Change.ExternalID)
	if documentID == "" {
		documentID = "document-" + job.IdempotencyKey
	}
	versionID := "version-" + job.IdempotencyKey
	artifactID := "artifact-" + job.IdempotencyKey
	lineage := Lineage{
		TenantID: scope.TenantID, WorkspaceID: scope.WorkspaceID,
		SourceID: job.SourceID, DocumentID: documentID,
		DocumentVersionID: versionID, ArtifactID: artifactID,
	}

	o.mu.Lock()
	job.State = JobSucceeded
	job.AuditFields.Touch(time.Now().UTC())
	o.duplicates[duplicateKey] = job.IdempotencyKey
	o.lineage[job.IdempotencyKey] = lineage
	o.mu.Unlock()
	o.recordEvent(job, "ingestion.succeeded", documentID, "succeeded", "")
	return job, nil
}

func (o *Orchestrator) failJob(scope domain.Scope, job *IngestionJob, reason string) (*IngestionJob, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	job.LastError = reason
	job.AuditFields.Touch(time.Now().UTC())
	if job.Attempts >= o.retry.MaxAttempts {
		job.State = JobDeadLetter
		o.recordEventLocked(job, "ingestion.dead_letter", job.Change.ExternalID, "failed", reason)
		return job, ErrMaxRetries
	}
	job.State = JobRetry
	delay := o.retry.Delay(job.Attempts)
	job.NextRunAt = time.Now().UTC().Add(delay)
	o.recordEventLocked(job, "ingestion.retry", job.Change.ExternalID, "retry", reason)
	return job, fmt.Errorf("ingestion retry scheduled: %w", ErrMaxRetries)
}

func (o *Orchestrator) recordEvent(job *IngestionJob, eventType, documentID, outcome, reason string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.recordEventLocked(job, eventType, documentID, outcome, reason)
}

func (o *Orchestrator) recordEventLocked(job *IngestionJob, eventType, documentID, outcome, reason string) {
	o.events = append(o.events, IngestionEvent{
		Type: eventType, TenantID: job.TenantID, WorkspaceID: job.WorkspaceID,
		SourceID: job.SourceID, TraceID: job.TraceID, DocumentID: documentID,
		Outcome: outcome, Reason: reason,
	})
}

func (o *Orchestrator) Sync(ctx context.Context, scope domain.Scope, principalID, traceID, sourceID, connectorType, credentialRef, cursor string) (SyncResult, error) {
	if err := scope.Validate(true); err != nil {
		return SyncResult{}, ErrMissingScope
	}
	connector, err := o.registry.Get(connectorType)
	if err != nil {
		return SyncResult{}, err
	}
	if err := connector.ValidateCredential(ctx, scope, credentialRef); err != nil {
		return SyncResult{}, err
	}
	result, err := connector.Sync(ctx, scope, sourceID, cursor)
	if err != nil {
		return SyncResult{}, err
	}
	for _, change := range result.Changes {
		key := fmt.Sprintf("sync:%s:%s:%s", sourceID, change.ExternalID, change.SHA256)
		if _, err := o.Submit(ctx, scope, principalID, traceID, sourceID, key, change); err != nil {
			return SyncResult{}, err
		}
	}
	if !result.RemovedCursor {
		o.mu.Lock()
		o.cursors[scope.TenantID+"/"+scope.WorkspaceID+"/"+sourceID] = &Cursor{
			SourceID: sourceID, TenantID: scope.TenantID, WorkspaceID: scope.WorkspaceID,
			Value: result.NextCursor, UpdatedAt: time.Now().UTC(),
		}
		o.mu.Unlock()
	}
	return result, nil
}

func (o *Orchestrator) Cursor(scope domain.Scope, sourceID string) (*Cursor, error) {
	if err := scope.Validate(true); err != nil {
		return nil, ErrMissingScope
	}
	o.mu.RLock()
	defer o.mu.RUnlock()
	cursor, ok := o.cursors[scope.TenantID+"/"+scope.WorkspaceID+"/"+sourceID]
	if !ok {
		return nil, ErrInvalidCursor
	}
	copy := *cursor
	return &copy, nil
}

func (o *Orchestrator) GetJob(scope domain.Scope, idempotencyKey string) (*IngestionJob, error) {
	if err := scope.Validate(true); err != nil {
		return nil, ErrMissingScope
	}
	o.mu.RLock()
	defer o.mu.RUnlock()
	job, ok := o.jobs[scope.TenantID+"/"+scope.WorkspaceID+"/"+idempotencyKey]
	if !ok {
		return nil, errors.New("ingestion job not found")
	}
	copy := *job
	copy.Change.Metadata = nil
	return &copy, nil
}

func (o *Orchestrator) Lineage(scope domain.Scope, idempotencyKey string) (Lineage, error) {
	if err := scope.Validate(true); err != nil {
		return Lineage{}, ErrMissingScope
	}
	o.mu.RLock()
	defer o.mu.RUnlock()
	lineage, ok := o.lineage[idempotencyKey]
	if !ok {
		return Lineage{}, errors.New("lineage not found")
	}
	if lineage.TenantID != scope.TenantID || lineage.WorkspaceID != scope.WorkspaceID {
		return Lineage{}, domain.ErrTenantMismatch
	}
	return lineage, nil
}

func (o *Orchestrator) Events(scope domain.Scope) ([]IngestionEvent, error) {
	if err := scope.Validate(true); err != nil {
		return nil, ErrMissingScope
	}
	o.mu.RLock()
	defer o.mu.RUnlock()
	out := make([]IngestionEvent, 0)
	for _, event := range o.events {
		if event.TenantID == scope.TenantID &&
			(event.WorkspaceID == "" || event.WorkspaceID == scope.WorkspaceID) {
			out = append(out, event)
		}
	}
	return out, nil
}
