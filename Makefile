.PHONY: test-foundation test-architecture test-platform test-api platform-up platform-start platform-stop cluster-start cluster-stop test-platform-render test-platform-images test-domain test-security test-ingestion test-processing test-retrieval test-models test-frontend test-go test-python fmt-go fmt-python lint-go lint-python build-go security-foundation web-console

test-foundation: test-go test-python

test-architecture:
	go test -race ./internal/contracts

test-platform: test-platform-render test-platform-images

test-api:
	go test -race ./internal/gateway ./internal/edge ./internal/security ./internal/console ./internal/contracts ./cmd/knowverse-gateway ./cmd/knowverse-edge ./cmd/knowverse-web

platform-up:
	bash scripts/platform-up.sh

platform-start:
	kubectl scale statefulset --all --replicas=1 --namespace knowverse

platform-stop:
	kubectl scale statefulset --all --replicas=0 --namespace knowverse

cluster-start:
	docker desktop start

cluster-stop:
	docker desktop stop

test-platform-render:
	kubectl kustomize deploy/kubernetes/local > /dev/null
	kubectl create --dry-run=client --filename deploy/kubernetes/local/migration-job.yaml --output=json > /dev/null

test-platform-images:
	docker build --file Dockerfile --target knowverse-web --tag knowverse/web-console:dev .
	docker build --file Dockerfile --target knowverse-gateway --tag knowverse/api-gateway:dev .
	docker build --file Dockerfile --target knowverse-edge --tag knowverse/tls-edge:dev .
	docker build --file services/document-processing/Dockerfile --tag knowverse/document-processing:dev services/document-processing
	docker run --rm knowverse/document-processing:dev --help

test-domain:
	go test -race ./internal/domain

test-security:
	go test -race ./internal/security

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
