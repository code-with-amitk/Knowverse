// Package ingestion defines source connectors and asynchronous ingestion orchestration.
package ingestion

import (
	"context"
	"errors"
	"time"

	"github.com/code-with-amitk/knowverse/internal/domain"
)

var (
	ErrMissingScope  = errors.New("tenant, workspace, and principal context are required")
	ErrDuplicateJob  = errors.New("ingestion job idempotency key already exists")
	ErrMaxRetries    = errors.New("ingestion retry limit reached")
	ErrInvalidCursor = errors.New("cursor is invalid")
)

type ChangeType string

const (
	ChangeUpsert ChangeType = "upsert"
	ChangeDelete ChangeType = "delete"
)

type SourceChange struct {
	SourceID    string
	ExternalID  string
	LogicalURI  string
	Type        ChangeType
	MIMEType    string
	SHA256      string
	Metadata    map[string]any
	Downloaded  bool
	ArtifactKey string
}

type SyncResult struct {
	Changes       []SourceChange
	NextCursor    string
	RemovedCursor bool
}

type Connector interface {
	Type() string
	ValidateCredential(context.Context, domain.Scope, string) error
	Sync(context.Context, domain.Scope, string, string) (SyncResult, error)
	Fetch(context.Context, domain.Scope, SourceChange) (Artifact, error)
	Delete(context.Context, domain.Scope, SourceChange) error
}

type Artifact struct {
	ObjectKey string
	MIMEType  string
	SHA256    string
	SizeBytes int64
	Metadata  map[string]any
}

type ConnectorRegistry struct {
	connectors map[string]Connector
}

func NewConnectorRegistry() *ConnectorRegistry {
	return &ConnectorRegistry{connectors: make(map[string]Connector)}
}

func (r *ConnectorRegistry) Register(connector Connector) error {
	if connector == nil || connector.Type() == "" {
		return errors.New("connector type is required")
	}
	r.connectors[connector.Type()] = connector
	return nil
}

func (r *ConnectorRegistry) Get(connectorType string) (Connector, error) {
	connector, ok := r.connectors[connectorType]
	if !ok {
		return nil, errors.New("unknown connector type")
	}
	return connector, nil
}

type CredentialResolver interface {
	Resolve(context.Context, domain.Scope, string) (string, error)
}

type Cursor struct {
	SourceID    string
	TenantID    string
	WorkspaceID string
	Value       string
	UpdatedAt   time.Time
}

type RetryPolicy struct {
	MaxAttempts int
	BaseDelay   time.Duration
	MaxDelay    time.Duration
}

type ScheduleSpec struct {
	SourceID  string
	Interval  time.Duration
	Enabled   bool
	LastRunAt time.Time
	NextRunAt time.Time
}

type Scheduler interface {
	Schedule(context.Context, domain.Scope, ScheduleSpec) error
	Due(context.Context, domain.Scope, time.Time) ([]ScheduleSpec, error)
	Disable(context.Context, domain.Scope, string) error
}

func (p RetryPolicy) Delay(attempt int) time.Duration {
	if attempt <= 0 {
		return p.BaseDelay
	}
	delay := p.BaseDelay
	for i := 1; i < attempt && delay < p.MaxDelay; i++ {
		delay *= 2
		if delay > p.MaxDelay {
			delay = p.MaxDelay
		}
	}
	return delay
}
