package contracts

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

type EventType string

const SchemaVersionV1 = "v1"

const (
	EventUploadCompleted             EventType = "upload.completed"
	EventDocumentProcessingRequested EventType = "document.processing.requested"
	EventDocumentProcessed           EventType = "document.processed"
	EventDocumentIndexingRequested   EventType = "document.indexing.requested"
	EventDocumentIndexed             EventType = "document.indexed"
)

type Envelope struct {
	EventID        string          `json:"event_id"`
	EventType      EventType       `json:"event_type"`
	SchemaVersion  string          `json:"schema_version"`
	OccurredAt     time.Time       `json:"occurred_at"`
	TenantID       string          `json:"tenant_id"`
	WorkspaceID    string          `json:"workspace_id"`
	TraceID        string          `json:"trace_id"`
	IdempotencyKey string          `json:"idempotency_key"`
	Data           json.RawMessage `json:"data"`
}

type UploadCompletedPayload struct {
	UploadSessionID string `json:"upload_session_id"`
	IngestionID     string `json:"ingestion_id"`
	SourceID        string `json:"source_id"`
	ObjectKey       string `json:"object_key"`
	FileName        string `json:"file_name"`
	MIMEType        string `json:"mime_type"`
	SizeBytes       int64  `json:"size_bytes"`
	SHA256          string `json:"sha256"`
}

type DocumentProcessingRequestedPayload struct {
	IngestionID       string `json:"ingestion_id"`
	SourceID          string `json:"source_id"`
	DocumentID        string `json:"document_id"`
	DocumentVersionID string `json:"document_version_id"`
	ObjectKey         string `json:"object_key"`
	MIMEType          string `json:"mime_type"`
	SHA256            string `json:"sha256"`
}

type DocumentProcessedPayload struct {
	IngestionID       string `json:"ingestion_id"`
	DocumentID        string `json:"document_id"`
	DocumentVersionID string `json:"document_version_id"`
	ArtifactID        string `json:"artifact_id"`
	ObjectKey         string `json:"object_key"`
	SHA256            string `json:"sha256"`
}

type DocumentIndexingRequestedPayload struct {
	IngestionID       string `json:"ingestion_id"`
	DocumentID        string `json:"document_id"`
	DocumentVersionID string `json:"document_version_id"`
	ArtifactID        string `json:"artifact_id"`
	ObjectKey         string `json:"object_key"`
}

type DocumentIndexedPayload struct {
	IngestionID       string   `json:"ingestion_id"`
	DocumentID        string   `json:"document_id"`
	DocumentVersionID string   `json:"document_version_id"`
	State             string   `json:"state"`
	IndexRecordIDs    []string `json:"index_record_ids"`
}

func DecodeEvent(data []byte) (Envelope, error) {
	var envelope Envelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return Envelope{}, fmt.Errorf("decode event envelope: %w", err)
	}
	if err := envelope.Validate(); err != nil {
		return Envelope{}, err
	}
	return envelope, nil
}

func (e Envelope) Validate() error {
	required := []struct {
		name  string
		value string
	}{
		{"event_id", e.EventID},
		{"tenant_id", e.TenantID},
		{"workspace_id", e.WorkspaceID},
		{"trace_id", e.TraceID},
		{"idempotency_key", e.IdempotencyKey},
	}
	for _, field := range required {
		if strings.TrimSpace(field.value) == "" {
			return fmt.Errorf("%s is required", field.name)
		}
	}
	if e.EventType == "" {
		return errors.New("event_type is required")
	}
	if e.SchemaVersion != SchemaVersionV1 {
		return fmt.Errorf("unsupported schema_version %q", e.SchemaVersion)
	}
	if e.OccurredAt.IsZero() {
		return errors.New("occurred_at is required")
	}
	if len(bytes.TrimSpace(e.Data)) == 0 || bytes.Equal(bytes.TrimSpace(e.Data), []byte("null")) {
		return errors.New("data must be a JSON object")
	}

	switch e.EventType {
	case EventUploadCompleted:
		var payload UploadCompletedPayload
		if err := decodePayload(e.Data, &payload); err != nil {
			return err
		}
		if payload.SizeBytes <= 0 {
			return errors.New("data.size_bytes must be greater than zero")
		}
		if err := requireStrings(
			"upload_session_id", payload.UploadSessionID,
			"ingestion_id", payload.IngestionID,
			"source_id", payload.SourceID,
			"object_key", payload.ObjectKey,
			"file_name", payload.FileName,
			"mime_type", payload.MIMEType,
			"sha256", payload.SHA256,
		); err != nil {
			return err
		}
		return validateSHA256(payload.SHA256)
	case EventDocumentProcessingRequested:
		var payload DocumentProcessingRequestedPayload
		if err := decodePayload(e.Data, &payload); err != nil {
			return err
		}
		if err := requireStrings(
			"ingestion_id", payload.IngestionID,
			"source_id", payload.SourceID,
			"document_id", payload.DocumentID,
			"document_version_id", payload.DocumentVersionID,
			"object_key", payload.ObjectKey,
			"mime_type", payload.MIMEType,
			"sha256", payload.SHA256,
		); err != nil {
			return err
		}
		return validateSHA256(payload.SHA256)
	case EventDocumentProcessed:
		var payload DocumentProcessedPayload
		if err := decodePayload(e.Data, &payload); err != nil {
			return err
		}
		if err := requireStrings(
			"ingestion_id", payload.IngestionID,
			"document_id", payload.DocumentID,
			"document_version_id", payload.DocumentVersionID,
			"artifact_id", payload.ArtifactID,
			"object_key", payload.ObjectKey,
			"sha256", payload.SHA256,
		); err != nil {
			return err
		}
		return validateSHA256(payload.SHA256)
	case EventDocumentIndexingRequested:
		var payload DocumentIndexingRequestedPayload
		if err := decodePayload(e.Data, &payload); err != nil {
			return err
		}
		return requireStrings(
			"ingestion_id", payload.IngestionID,
			"document_id", payload.DocumentID,
			"document_version_id", payload.DocumentVersionID,
			"artifact_id", payload.ArtifactID,
			"object_key", payload.ObjectKey,
		)
	case EventDocumentIndexed:
		var payload DocumentIndexedPayload
		if err := decodePayload(e.Data, &payload); err != nil {
			return err
		}
		if err := requireStrings(
			"ingestion_id", payload.IngestionID,
			"document_id", payload.DocumentID,
			"document_version_id", payload.DocumentVersionID,
			"state", payload.State,
		); err != nil {
			return err
		}
		if payload.IndexRecordIDs == nil {
			return errors.New("data.index_record_ids is required")
		}
		if payload.State != "succeeded" {
			return fmt.Errorf("document.indexed state must be %q", "succeeded")
		}
		return nil
	default:
		return fmt.Errorf("unsupported event_type %q", e.EventType)
	}
}

func decodePayload(data json.RawMessage, target any) error {
	if err := json.Unmarshal(data, target); err != nil {
		return fmt.Errorf("decode event data: %w", err)
	}
	return nil
}

func requireStrings(fields ...string) error {
	for i := 0; i < len(fields); i += 2 {
		if strings.TrimSpace(fields[i+1]) == "" {
			return fmt.Errorf("data.%s is required", fields[i])
		}
	}
	return nil
}

func validateSHA256(value string) error {
	if len(value) != sha256.Size*2 || value != strings.ToLower(value) {
		return errors.New("data.sha256 must be a 64-character lowercase hexadecimal SHA-256")
	}
	if _, err := hex.DecodeString(value); err != nil {
		return errors.New("data.sha256 must be a 64-character lowercase hexadecimal SHA-256")
	}
	return nil
}
