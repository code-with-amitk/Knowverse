package contracts

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

const testSHA256 = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func TestDecodeEventAcceptsV1Contracts(t *testing.T) {
	tests := []struct {
		name      string
		eventType EventType
		payload   any
	}{
		{
			name:      "upload completed",
			eventType: EventUploadCompleted,
			payload: UploadCompletedPayload{
				UploadSessionID: "upload-1",
				IngestionID:     "ingestion-1",
				SourceID:        "source-1",
				ObjectKey:       "tenant/workspace/original.pdf",
				FileName:        "original.pdf",
				MIMEType:        "application/pdf",
				SizeBytes:       128,
				SHA256:          testSHA256,
			},
		},
		{
			name:      "document processing requested",
			eventType: EventDocumentProcessingRequested,
			payload: DocumentProcessingRequestedPayload{
				IngestionID:       "ingestion-1",
				SourceID:          "source-1",
				DocumentID:        "document-1",
				DocumentVersionID: "version-1",
				ObjectKey:         "tenant/workspace/original.pdf",
				MIMEType:          "application/pdf",
				SHA256:            testSHA256,
			},
		},
		{
			name:      "document processed",
			eventType: EventDocumentProcessed,
			payload: DocumentProcessedPayload{
				IngestionID:       "ingestion-1",
				DocumentID:        "document-1",
				DocumentVersionID: "version-1",
				ArtifactID:        "artifact-1",
				ObjectKey:         "tenant/workspace/canonical.json",
				SHA256:            testSHA256,
			},
		},
		{
			name:      "document indexing requested",
			eventType: EventDocumentIndexingRequested,
			payload: DocumentIndexingRequestedPayload{
				IngestionID:       "ingestion-1",
				DocumentID:        "document-1",
				DocumentVersionID: "version-1",
				ArtifactID:        "artifact-1",
				ObjectKey:         "tenant/workspace/canonical.json",
			},
		},
		{
			name:      "document indexed",
			eventType: EventDocumentIndexed,
			payload: DocumentIndexedPayload{
				IngestionID:       "ingestion-1",
				DocumentID:        "document-1",
				DocumentVersionID: "version-1",
				State:             "succeeded",
				IndexRecordIDs:    []string{"index-1"},
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			payload, err := json.Marshal(test.payload)
			if err != nil {
				t.Fatal(err)
			}
			event := Envelope{
				EventID:        "event-1",
				EventType:      test.eventType,
				SchemaVersion:  SchemaVersionV1,
				OccurredAt:     time.Date(2026, 12, 18, 8, 0, 0, 0, time.UTC),
				TenantID:       "tenant-1",
				WorkspaceID:    "workspace-1",
				TraceID:        "trace-1",
				IdempotencyKey: "idempotency-1",
				Data:           payload,
			}
			wire, err := json.Marshal(event)
			if err != nil {
				t.Fatal(err)
			}

			decoded, err := DecodeEvent(wire)
			if err != nil {
				t.Fatalf("DecodeEvent() error = %v", err)
			}
			if decoded.EventType != test.eventType || decoded.TenantID != event.TenantID {
				t.Fatalf("decoded event did not preserve contract fields: %+v", decoded)
			}
		})
	}
}

func TestDecodeEventRejectsInvalidEnvelopeAndPayload(t *testing.T) {
	validPayload, err := json.Marshal(UploadCompletedPayload{
		UploadSessionID: "upload-1",
		IngestionID:     "ingestion-1",
		SourceID:        "source-1",
		ObjectKey:       "tenant/workspace/original.pdf",
		FileName:        "original.pdf",
		MIMEType:        "application/pdf",
		SizeBytes:       128,
		SHA256:          testSHA256,
	})
	if err != nil {
		t.Fatal(err)
	}

	base := Envelope{
		EventID:        "event-1",
		EventType:      EventUploadCompleted,
		SchemaVersion:  SchemaVersionV1,
		OccurredAt:     time.Date(2026, 12, 18, 8, 0, 0, 0, time.UTC),
		TenantID:       "tenant-1",
		WorkspaceID:    "workspace-1",
		TraceID:        "trace-1",
		IdempotencyKey: "idempotency-1",
		Data:           validPayload,
	}
	tests := []struct {
		name   string
		change func(*Envelope)
	}{
		{name: "missing tenant", change: func(event *Envelope) { event.TenantID = "" }},
		{name: "missing trace", change: func(event *Envelope) { event.TraceID = "" }},
		{name: "unsupported schema", change: func(event *Envelope) { event.SchemaVersion = "v2" }},
		{name: "unsupported event", change: func(event *Envelope) { event.EventType = "unknown.event" }},
		{name: "missing payload field", change: func(event *Envelope) { event.Data = []byte(`{"source_id":"source-1"}`) }},
		{name: "non-object payload", change: func(event *Envelope) { event.Data = []byte(`[]`) }},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			event := base
			test.change(&event)
			wire, err := json.Marshal(event)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := DecodeEvent(wire); err == nil {
				t.Fatal("DecodeEvent() unexpectedly succeeded")
			}
		})
	}
}

func TestUploadCompletedRequiresPositiveSize(t *testing.T) {
	payload, err := json.Marshal(UploadCompletedPayload{
		UploadSessionID: "upload-1",
		IngestionID:     "ingestion-1",
		SourceID:        "source-1",
		ObjectKey:       "tenant/workspace/original.pdf",
		FileName:        "original.pdf",
		MIMEType:        "application/pdf",
		SHA256:          testSHA256,
	})
	if err != nil {
		t.Fatal(err)
	}
	event := Envelope{
		EventID:        "event-1",
		EventType:      EventUploadCompleted,
		SchemaVersion:  SchemaVersionV1,
		OccurredAt:     time.Now().UTC(),
		TenantID:       "tenant-1",
		WorkspaceID:    "workspace-1",
		TraceID:        "trace-1",
		IdempotencyKey: "idempotency-1",
		Data:           payload,
	}
	err = event.Validate()
	if err == nil || !strings.Contains(err.Error(), "size_bytes") {
		t.Fatalf("Validate() error = %v, want size_bytes validation failure", err)
	}
}

func TestUploadCompletedRequiresLowercaseSHA256(t *testing.T) {
	payload, err := json.Marshal(UploadCompletedPayload{
		UploadSessionID: "upload-1",
		IngestionID:     "ingestion-1",
		SourceID:        "source-1",
		ObjectKey:       "tenant/workspace/original.pdf",
		FileName:        "original.pdf",
		MIMEType:        "application/pdf",
		SizeBytes:       128,
		SHA256:          strings.ToUpper(testSHA256),
	})
	if err != nil {
		t.Fatal(err)
	}
	event := Envelope{
		EventID:        "event-1",
		EventType:      EventUploadCompleted,
		SchemaVersion:  SchemaVersionV1,
		OccurredAt:     time.Now().UTC(),
		TenantID:       "tenant-1",
		WorkspaceID:    "workspace-1",
		TraceID:        "trace-1",
		IdempotencyKey: "idempotency-1",
		Data:           payload,
	}
	err = event.Validate()
	if err == nil || !strings.Contains(err.Error(), "sha256") {
		t.Fatalf("Validate() error = %v, want SHA-256 validation failure", err)
	}
}

func TestDocumentIndexedRequiresSuccessAndIndexRecordIDs(t *testing.T) {
	tests := []struct {
		name    string
		payload DocumentIndexedPayload
	}{
		{
			name: "missing index record IDs",
			payload: DocumentIndexedPayload{
				IngestionID:       "ingestion-1",
				DocumentID:        "document-1",
				DocumentVersionID: "version-1",
				State:             "succeeded",
			},
		},
		{
			name: "non-success state",
			payload: DocumentIndexedPayload{
				IngestionID:       "ingestion-1",
				DocumentID:        "document-1",
				DocumentVersionID: "version-1",
				State:             "failed",
				IndexRecordIDs:    []string{},
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			data, err := json.Marshal(test.payload)
			if err != nil {
				t.Fatal(err)
			}
			event := Envelope{
				EventID:        "event-1",
				EventType:      EventDocumentIndexed,
				SchemaVersion:  SchemaVersionV1,
				OccurredAt:     time.Now().UTC(),
				TenantID:       "tenant-1",
				WorkspaceID:    "workspace-1",
				TraceID:        "trace-1",
				IdempotencyKey: "idempotency-1",
				Data:           data,
			}
			if err := event.Validate(); err == nil {
				t.Fatal("Validate() unexpectedly succeeded")
			}
		})
	}
}
