.PHONY: test-foundation test-domain test-security test-ingestion test-processing test-retrieval test-models test-frontend test-go test-python fmt-go fmt-python lint-go lint-python build-go security-foundation web-console

test-foundation: test-go test-python

test-domain: test-go

test-security: test-go

test-ingestion: test-go

test-processing:
	cd services/document-processing && PYTHONPATH=src python3 -m unittest discover -s tests -v

test-retrieval:
	go test -race ./internal/retrieval

test-models:
	go test -race ./internal/models

test-frontend:
	go test -race ./internal/console ./cmd/knowverse-web

web-console:
	go run ./cmd/knowverse-web

test-go:
	go test -race -coverprofile=coverage-go.out ./...

test-python:
	cd services/document-processing && PYTHONPATH=src python3 -m unittest discover -s tests -v

fmt-go:
	gofmt -w $(shell find . -path './.git' -prune -o -name '*.go' -print)

fmt-python:
	cd services/document-processing && python3 -m compileall -q src tests

lint-go:
	go vet ./...

lint-python:
	cd services/document-processing && python3 -m compileall -q src tests

build-go:
	mkdir -p bin
	go build -trimpath -ldflags="-X github.com/code-with-amitk/knowverse/internal/buildinfo.Version=dev -X github.com/code-with-amitk/knowverse/internal/buildinfo.Commit=$$(git rev-parse --short HEAD) -X github.com/code-with-amitk/knowverse/internal/buildinfo.BuildTime=$$(date -u +%Y-%m-%dT%H:%M:%SZ)" -o bin/knowverse ./cmd/knowverse

security-foundation: lint-go lint-python
	@! git grep -n -I -E '(AKIA[0-9A-Z]{16}|BEGIN (RSA |EC |OPENSSH )?PRIVATE KEY|password[[:space:]]*=[[:space:]]*[^[:space:]#]+)' -- ':!todolist.md' ':!LICENSE'
