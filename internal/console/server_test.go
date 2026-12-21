package console

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/code-with-amitk/knowverse/internal/domain"
	"github.com/code-with-amitk/knowverse/internal/models"
)

type fakeProvider struct{}

func (fakeProvider) Embed(_ context.Context, _ string) ([]float64, models.Usage, error) {
	return []float64{1, 0}, models.Usage{}, nil
}

func (fakeProvider) Generate(_ context.Context, _, _ string) (string, models.Usage, error) {
	return "The invoice is due in 30 days. [1]", models.Usage{Provider: "test"}, nil
}

func localHandler(t *testing.T) http.Handler {
	t.Helper()
	server, err := New(fakeProvider{})
	if err != nil {
		t.Fatal(err)
	}
	return server.LocalDevelopmentMiddleware(server.Handler())
}

func TestLocalConsoleServesEmbeddedUI(t *testing.T) {
	handler := localHandler(t)
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.RemoteAddr = "127.0.0.1:12345"
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "Connect your knowledge") {
		t.Fatalf("embedded console not served: status=%d", response.Code)
	}
	for _, path := range []string{"/app.css", "/app.js"} {
		request := httptest.NewRequest(http.MethodGet, path, nil)
		request.RemoteAddr = "127.0.0.1:12345"
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusOK || response.Body.Len() == 0 {
			t.Fatalf("embedded asset %s not served: status=%d", path, response.Code)
		}
	}
}

func TestLocalConsoleRejectsNonLoopbackPeer(t *testing.T) {
	handler := localHandler(t)
	request := httptest.NewRequest(http.MethodGet, "/api/sources", nil)
	request.RemoteAddr = "192.0.2.10:12345"
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("non-loopback client accepted: status=%d", response.Code)
	}
}

func TestTrustedGatewayRequiresTokenAndUsesValidatedIdentityHeaders(t *testing.T) {
	server, err := New(fakeProvider{})
	if err != nil {
		t.Fatal(err)
	}
	handler, err := server.TrustedGatewayMiddleware(server.Handler(), strings.Repeat("g", 32))
	if err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequest(http.MethodGet, "/api/sources", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("request without gateway token was accepted: %d", response.Code)
	}

	request = httptest.NewRequest(http.MethodGet, "/api/sources", nil)
	request.Header.Set("X-Knowverse-Gateway-Token", strings.Repeat("g", 32))
	request.Header.Set("X-Knowverse-Tenant-ID", "tenant-1")
	request.Header.Set("X-Knowverse-Workspace-ID", "workspace-1")
	request.Header.Set("X-Knowverse-Principal-ID", "principal-1")
	request.Header.Set("X-Knowverse-External-Subject", "subject-1")
	request.Header.Set("X-Knowverse-Roles", "reader")
	request.Header.Set("X-Knowverse-Trace-ID", "trace-1")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "direct_upload") {
		t.Fatalf("trusted gateway identity was not accepted: status=%d body=%s", response.Code, response.Body.String())
	}
	if request.Header.Get("X-Knowverse-Gateway-Token") != "" {
		t.Fatal("gateway token was not removed before application handling")
	}
}

func TestUploadAndScopedChatFlow(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	server, err := NewWithLogger(fakeProvider{}, logger, false)
	if err != nil {
		t.Fatal(err)
	}
	handler := server.LocalDevelopmentMiddleware(server.RequestLoggingMiddleware(server.Handler()))
	var body strings.Builder
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("files", "invoice.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write([]byte("The invoice is due in 30 days.")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	upload := httptest.NewRequest(http.MethodPost, "/api/documents", strings.NewReader(body.String()))
	upload.RemoteAddr = "127.0.0.1:12345"
	upload.Header.Set("Content-Type", writer.FormDataContentType())
	uploadResponse := httptest.NewRecorder()
	handler.ServeHTTP(uploadResponse, upload)
	if uploadResponse.Code != http.StatusOK {
		t.Fatalf("upload failed: status=%d body=%s", uploadResponse.Code, uploadResponse.Body.String())
	}
	var uploadResult struct {
		Results []struct {
			Status string `json:"status"`
		} `json:"results"`
	}
	if err := json.Unmarshal(uploadResponse.Body.Bytes(), &uploadResult); err != nil {
		t.Fatal(err)
	}
	if len(uploadResult.Results) != 1 || uploadResult.Results[0].Status != "indexed" {
		t.Fatalf("document not indexed: %+v", uploadResult)
	}
	for _, expected := range []string{
		`"msg":"uploaded document received"`,
		`"msg":"document text extraction completed"`,
		`"msg":"document embedding and vector indexing completed"`,
		`"msg":"document indexed"`,
	} {
		if !strings.Contains(logs.String(), expected) {
			t.Errorf("expected upload logs to contain %s; logs: %s", expected, logs.String())
		}
	}

	chat := httptest.NewRequest(http.MethodPost, "/api/chat", strings.NewReader(`{"query":"invoice due days"}`))
	chat.RemoteAddr = "127.0.0.1:12345"
	chat.Header.Set("Content-Type", "application/json")
	chatResponse := httptest.NewRecorder()
	handler.ServeHTTP(chatResponse, chat)
	if chatResponse.Code != http.StatusOK {
		t.Fatalf("chat failed: status=%d body=%s", chatResponse.Code, chatResponse.Body.String())
	}
	var answer struct {
		Answer    string            `json:"answer"`
		Citations []json.RawMessage `json:"citations"`
	}
	if err := json.Unmarshal(chatResponse.Body.Bytes(), &answer); err != nil {
		t.Fatal(err)
	}
	if answer.Answer == "" || len(answer.Citations) == 0 {
		t.Fatalf("answer missing citations: %+v", answer)
	}
}

func TestPDFUploadLogsProcessingFailureBeforeEmbedding(t *testing.T) {
	t.Setenv("KNOWVERSE_PROCESSING_COMMAND", filepath.Join(t.TempDir(), "missing-worker"))
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	server, err := NewWithLogger(fakeProvider{}, logger, false)
	if err != nil {
		t.Fatal(err)
	}
	handler := server.LocalDevelopmentMiddleware(server.RequestLoggingMiddleware(server.Handler()))
	var body strings.Builder
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("files", "boarding-pass.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write([]byte("%PDF-1.7 placeholder content")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/documents", strings.NewReader(body.String()))
	request.RemoteAddr = "127.0.0.1:12345"
	request.Header.Set("Content-Type", writer.FormDataContentType())
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("expected unsupported PDF response, got status=%d body=%s", response.Code, response.Body.String())
	}
	for _, expected := range []string{
		`"msg":"document processing worker unavailable; using built-in extractor"`,
		`"msg":"document text extraction failed"`,
		"requires the document-processing worker",
	} {
		if !strings.Contains(logs.String(), expected) {
			t.Errorf("expected PDF failure logs to contain %q; logs: %s", expected, logs.String())
		}
	}
	if strings.Contains(logs.String(), `"msg":"document embedding and vector indexing started"`) {
		t.Fatalf("failed PDF should not reach embedding/indexing: %s", logs.String())
	}
}

func TestUnsupportedUploadReturnsExplicitFailure(t *testing.T) {
	handler := localHandler(t)
	var body strings.Builder
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("files", "document.zip")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write([]byte("not a supported document format"))
	_ = writer.Close()
	request := httptest.NewRequest(http.MethodPost, "/api/documents", strings.NewReader(body.String()))
	request.RemoteAddr = "127.0.0.1:12345"
	request.Header.Set("Content-Type", writer.FormDataContentType())
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusUnsupportedMediaType || !strings.Contains(response.Body.String(), "failed") {
		t.Fatalf("unsupported file did not return explicit error: %d %s", response.Code, response.Body.String())
	}
}

func TestAnswerFeedbackIsAcceptedWithLocalContext(t *testing.T) {
	handler := localHandler(t)
	request := httptest.NewRequest(http.MethodPost, "/api/feedback", strings.NewReader(`{"helpful":true}`))
	request.RemoteAddr = "127.0.0.1:12345"
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusAccepted {
		t.Fatalf("feedback rejected: status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestChatLogsQueryAndBackendComponents(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	server, err := NewWithLogger(fakeProvider{}, logger, true)
	if err != nil {
		t.Fatal(err)
	}
	scope := domain.Scope{TenantID: "local-tenant", WorkspaceID: "default"}
	if err := server.repository.CreateDocument(scope, domain.Document{
		ID: "document-1", TenantID: scope.TenantID, WorkspaceID: scope.WorkspaceID,
		LogicalURI: "upload://document-1", Status: domain.DocumentActive,
	}); err != nil {
		t.Fatal(err)
	}
	_, err = server.index.AddText(context.Background(), fakeProvider{},
		scope,
		"document-1", "version-1", "source-1", "test", "private invoice question", 100, 0)
	if err != nil {
		t.Fatal(err)
	}
	handler := server.LocalDevelopmentMiddleware(server.RequestLoggingMiddleware(server.Handler()))
	query := "private invoice question"
	request := httptest.NewRequest(http.MethodPost, "/api/chat", strings.NewReader(`{"query":"`+query+`"}`))
	request.RemoteAddr = "127.0.0.1:12345"
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("chat failed: status=%d body=%s", response.Code, response.Body.String())
	}
	for _, expected := range []string{
		query,
		`"component_name":"retrieval"`,
		`"component_name":"document_authorization"`,
		`"component_name":"model_generation"`,
	} {
		if !strings.Contains(logs.String(), expected) {
			t.Errorf("expected chat logs to contain %q; logs: %s", expected, logs.String())
		}
	}
}

func TestChatCanOmitQueryTextFromLogs(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	server, err := NewWithLogger(fakeProvider{}, logger, false)
	if err != nil {
		t.Fatal(err)
	}
	handler := server.LocalDevelopmentMiddleware(server.RequestLoggingMiddleware(server.Handler()))
	query := "private invoice question"
	request := httptest.NewRequest(http.MethodPost, "/api/chat", strings.NewReader(`{"query":"`+query+`"}`))
	request.RemoteAddr = "127.0.0.1:12345"
	request.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(httptest.NewRecorder(), request)
	if strings.Contains(logs.String(), query) {
		t.Fatalf("query text should not be logged when disabled: %s", logs.String())
	}
	if !strings.Contains(logs.String(), `"query_chars"`) {
		t.Fatalf("query metadata was not logged: %s", logs.String())
	}
}

func TestOpeningWebUIIsLogged(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	server, err := NewWithLogger(fakeProvider{}, logger, false)
	if err != nil {
		t.Fatal(err)
	}
	handler := server.LocalDevelopmentMiddleware(server.RequestLoggingMiddleware(server.Handler()))
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.RemoteAddr = "127.0.0.1:12345"
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("opening UI failed: status=%d", response.Code)
	}
	if !strings.Contains(logs.String(), `"msg":"webui opened"`) {
		t.Fatalf("opening UI event was not logged: %s", logs.String())
	}
}
