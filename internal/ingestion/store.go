package ingestion

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/code-with-amitk/knowverse/internal/domain"
)

func sha256Hex(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

type ObjectStore interface {
	Put(context.Context, domain.Scope, string, []byte, string) (Artifact, error)
	Get(context.Context, domain.Scope, string) ([]byte, error)
	Delete(context.Context, domain.Scope, string) error
}

type MemoryObjectStore struct {
	mu      sync.RWMutex
	objects map[string]map[string][]byte
}

func NewMemoryObjectStore() *MemoryObjectStore {
	return &MemoryObjectStore{objects: make(map[string]map[string][]byte)}
}

func scopeKey(scope domain.Scope) string {
	return scope.TenantID + "/" + scope.WorkspaceID
}

func (s *MemoryObjectStore) Put(ctx context.Context, scope domain.Scope, key string, content []byte, mimeType string) (Artifact, error) {
	if err := scope.Validate(true); err != nil {
		return Artifact{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	store := s.objects[scopeKey(scope)]
	if store == nil {
		store = make(map[string][]byte)
		s.objects[scopeKey(scope)] = store
	}
	store[key] = append([]byte(nil), content...)
	return Artifact{ObjectKey: key, MIMEType: mimeType, SHA256: sha256Hex(content), SizeBytes: int64(len(content))}, nil
}

func (s *MemoryObjectStore) Get(ctx context.Context, scope domain.Scope, key string) ([]byte, error) {
	if err := scope.Validate(true); err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	content, ok := s.objects[scopeKey(scope)][key]
	if !ok {
		return nil, errors.New("object not found")
	}
	return append([]byte(nil), content...), nil
}

func (s *MemoryObjectStore) Delete(ctx context.Context, scope domain.Scope, key string) error {
	if err := scope.Validate(true); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.objects[scopeKey(scope)], key)
	return nil
}

type UploadStatus string

const (
	UploadPending   UploadStatus = "pending"
	UploadCompleted UploadStatus = "completed"
	UploadExpired   UploadStatus = "expired"
)

type UploadSession struct {
	ID          string
	TenantID    string
	WorkspaceID string
	SourceID    string
	Filename    string
	MIMEType    string
	Status      UploadStatus
	ExpiresAt   time.Time
	ObjectKey   string
}

type UploadStore struct {
	mu       sync.Mutex
	sessions map[string]*UploadSession
	store    ObjectStore
}

func NewUploadStore(store ObjectStore) *UploadStore {
	return &UploadStore{sessions: make(map[string]*UploadSession), store: store}
}

func (u *UploadStore) Create(scope domain.Scope, id, sourceID, filename, mimeType string, ttl time.Duration) (*UploadSession, error) {
	if err := scope.Validate(true); err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" || strings.TrimSpace(filename) == "" {
		return nil, errors.New("upload id and filename are required")
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if _, ok := u.sessions[scope.TenantID+"/"+scope.WorkspaceID+"/"+id]; ok {
		return nil, ErrDuplicateJob
	}
	session := &UploadSession{
		ID: id, TenantID: scope.TenantID, WorkspaceID: scope.WorkspaceID,
		SourceID: sourceID, Filename: filename, MIMEType: mimeType,
		Status: UploadPending, ExpiresAt: time.Now().UTC().Add(ttl),
		ObjectKey: scope.TenantID + "/" + scope.WorkspaceID + "/uploads/" + id,
	}
	u.sessions[scope.TenantID+"/"+scope.WorkspaceID+"/"+id] = session
	return session, nil
}

func (u *UploadStore) Complete(ctx context.Context, scope domain.Scope, id string, content []byte) (*UploadSession, Artifact, error) {
	if err := scope.Validate(true); err != nil {
		return nil, Artifact{}, err
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	session, ok := u.sessions[scope.TenantID+"/"+scope.WorkspaceID+"/"+id]
	if !ok {
		return nil, Artifact{}, errors.New("upload session not found")
	}
	if time.Now().UTC().After(session.ExpiresAt) {
		session.Status = UploadExpired
		return nil, Artifact{}, errors.New("upload session expired")
	}
	if session.Status == UploadCompleted {
		artifact, err := u.store.Put(ctx, scope, session.ObjectKey, content, session.MIMEType)
		return session, artifact, err
	}
	artifact, err := u.store.Put(ctx, scope, session.ObjectKey, content, session.MIMEType)
	if err != nil {
		return nil, Artifact{}, err
	}
	session.Status = UploadCompleted
	return session, artifact, nil
}
