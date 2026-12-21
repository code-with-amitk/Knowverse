package contracts

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

type openAPIDocument struct {
	OpenAPI string `json:"openapi"`
	Info    struct {
		Version string `json:"version"`
	} `json:"info"`
	Security   []map[string][]string                  `json:"security"`
	Paths      map[string]map[string]openAPIOperation `json:"paths"`
	Components struct {
		SecuritySchemes map[string]struct {
			Type   string `json:"type"`
			Scheme string `json:"scheme"`
		} `json:"securitySchemes"`
		Schemas   map[string]json.RawMessage `json:"schemas"`
		Responses map[string]json.RawMessage `json:"responses"`
	} `json:"components"`
}

type openAPIOperation struct {
	OperationID string `json:"operationId"`
	Parameters  []struct {
		Name     string `json:"name"`
		In       string `json:"in"`
		Required bool   `json:"required"`
	} `json:"parameters"`
	RequestBody *struct {
		Required bool `json:"required"`
	} `json:"requestBody"`
	Responses map[string]json.RawMessage `json:"responses"`
}

func TestOpenAPIUploadContracts(t *testing.T) {
	_, currentFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("could not locate test source file")
	}
	specPath := filepath.Join(filepath.Dir(currentFile), "..", "..", "docs", "openapi.v1.json")
	data, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatalf("read OpenAPI contract: %v", err)
	}

	var document openAPIDocument
	if err := json.Unmarshal(data, &document); err != nil {
		t.Fatalf("decode OpenAPI contract: %v", err)
	}
	if document.OpenAPI != "3.1.0" || document.Info.Version != "1.0.0" {
		t.Fatalf("unexpected OpenAPI version: openapi=%q info.version=%q", document.OpenAPI, document.Info.Version)
	}
	if len(document.Security) == 0 || document.Security[0]["bearerAuth"] == nil {
		t.Fatal("all API operations must require bearer authentication")
	}
	if scheme := document.Components.SecuritySchemes["bearerAuth"]; scheme.Type != "http" || scheme.Scheme != "bearer" {
		t.Fatalf("unexpected bearerAuth scheme: %+v", scheme)
	}

	requiredOperations := []struct {
		path       string
		method     string
		response   string
		pathParam  string
		hasBody    bool
		idempotent bool
	}{
		{"/v1/workspaces/{workspace_id}/upload-sessions", "post", "201", "workspace_id", true, true},
		{"/v1/upload-sessions/{upload_session_id}/complete", "post", "202", "upload_session_id", false, true},
		{"/v1/ingestions/{ingestion_id}", "get", "200", "ingestion_id", false, false},
	}
	for _, expected := range requiredOperations {
		t.Run(expected.method+" "+expected.path, func(t *testing.T) {
			methods, ok := document.Paths[expected.path]
			if !ok {
				t.Fatalf("missing path %q", expected.path)
			}
			operation, ok := methods[expected.method]
			if !ok {
				t.Fatalf("missing %s operation", expected.method)
			}
			if operation.OperationID == "" {
				t.Fatal("operationId is required")
			}
			if !hasRequiredParameter(operation, "path", expected.pathParam) {
				t.Errorf("required path parameter %q is missing", expected.pathParam)
			}
			if expected.idempotent && !hasRequiredParameter(operation, "header", "Idempotency-Key") {
				t.Error("required Idempotency-Key header is missing")
			}
			if expected.hasBody && (operation.RequestBody == nil || !operation.RequestBody.Required) {
				t.Error("required JSON request body is missing")
			}
			if _, ok := operation.Responses[expected.response]; !ok {
				t.Errorf("success response %s is missing", expected.response)
			}
			for status, response := range operation.Responses {
				var reference struct {
					Ref string `json:"$ref"`
				}
				if err := json.Unmarshal(response, &reference); err != nil {
					t.Errorf("decode response %s: %v", status, err)
					continue
				}
				if reference.Ref != "" {
					if !strings.HasPrefix(reference.Ref, "#/components/responses/") {
						t.Errorf("response %s has unsupported reference %q", status, reference.Ref)
						continue
					}
					name := strings.TrimPrefix(reference.Ref, "#/components/responses/")
					if _, ok := document.Components.Responses[name]; !ok {
						t.Errorf("response %s references undefined component %q", status, name)
					}
				}
			}
		})
	}
}

func hasRequiredParameter(operation openAPIOperation, in, name string) bool {
	for _, parameter := range operation.Parameters {
		if parameter.In == in && parameter.Name == name && parameter.Required {
			return true
		}
	}
	return false
}

func TestOpenAPICreateUploadRequestSchema(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "docs", "openapi.v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var document struct {
		Components struct {
			Schemas map[string]struct {
				Required   []string `json:"required"`
				Properties map[string]struct {
					Type    string `json:"type"`
					Minimum int    `json:"minimum"`
					Pattern string `json:"pattern"`
				} `json:"properties"`
			} `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(data, &document); err != nil {
		t.Fatal(err)
	}
	request, ok := document.Components.Schemas["CreateUploadSessionRequest"]
	if !ok {
		t.Fatal("CreateUploadSessionRequest schema is missing")
	}
	for _, field := range []string{"source_id", "file_name", "mime_type", "size_bytes", "sha256"} {
		if !contains(request.Required, field) {
			t.Errorf("required field %q is missing", field)
		}
	}
	if size := request.Properties["size_bytes"]; size.Type != "integer" || size.Minimum != 1 {
		t.Errorf("size_bytes must be a positive integer; got %+v", size)
	}
	if hash := request.Properties["sha256"]; hash.Pattern != "^[a-f0-9]{64}$" {
		t.Errorf("sha256 must use the lowercase hexadecimal digest pattern; got %+v", hash)
	}
}

func contains(values []string, expected string) bool {
	for _, value := range values {
		if value == expected {
			return true
		}
	}
	return false
}
