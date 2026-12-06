package console

import (
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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

func TestUploadAndScopedChatFlow(t *testing.T) {
	handler := localHandler(t)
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
