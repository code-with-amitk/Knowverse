#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
K8S="$ROOT/deploy/kubernetes/local"
NAMESPACE=knowverse

context="$(kubectl config current-context)"
if [[ "$context" != "docker-desktop" ]]; then
    printf "Expected Docker Desktop Kubernetes context 'docker-desktop', got '%s'.\n" "$context" >&2
    exit 1
fi

kubectl cluster-info
kubectl apply -f "$K8S/namespace.yaml"


if kubectl get secret knowverse-platform-secrets -n "$NAMESPACE" >/dev/null 2>&1; then
    printf 'Reusing credentials in namespace %s.\n' "$NAMESPACE"
else
    postgres_password="$(openssl rand -hex 32)"
    redis_password="$(openssl rand -hex 32)"
    rabbitmq_password="$(openssl rand -hex 32)"
    knowverse_app_password="$(openssl rand -hex 32)"
    kubectl apply --filename=- <<EOF
apiVersion: v1
kind: Secret
metadata:
  name: knowverse-platform-secrets
  namespace: $NAMESPACE
type: Opaque
stringData:
  postgres-password: "$postgres_password"
  redis-password: "$redis_password"
  redis.conf: |
    appendonly yes
    requirepass $redis_password
  rabbitmq-password: "$rabbitmq_password"
  knowverse-app-password: "$knowverse_app_password"
EOF
    printf 'Created platform credentials; secret values were not printed.\n'
fi

if ! kubectl get secret knowverse-platform-secrets -n "$NAMESPACE" \
    -o jsonpath='{.data.knowverse-app-password}' | grep -q .; then
    knowverse_app_password="$(openssl rand -hex 32)"
    kubectl patch secret knowverse-platform-secrets -n "$NAMESPACE" \
        --type=merge \
        --patch="{\"stringData\":{\"knowverse-app-password\":\"$knowverse_app_password\"}}"
    printf 'Added the application database credential to the platform secret.\n'
fi

if ! kubectl get secret knowverse-platform-secrets -n "$NAMESPACE" \
    -o jsonpath='{.data.edge-token}' | grep -q .; then
    edge_token="$(openssl rand -hex 32)"
    kubectl patch secret knowverse-platform-secrets -n "$NAMESPACE" \
        --type=merge \
        --patch="{\"stringData\":{\"edge-token\":\"$edge_token\"}}"
fi

if ! kubectl get secret knowverse-platform-secrets -n "$NAMESPACE" \
    -o jsonpath='{.data.gateway-token}' | grep -q .; then
    gateway_token="$(openssl rand -hex 32)"
    kubectl patch secret knowverse-platform-secrets -n "$NAMESPACE" \
        --type=merge \
        --patch="{\"stringData\":{\"gateway-token\":\"$gateway_token\"}}"
fi

if ! kubectl get secret knowverse-edge-tls -n "$NAMESPACE" >/dev/null 2>&1; then
    tls_dir="$(mktemp -d)"
    trap 'rm -rf "$tls_dir"' EXIT
    openssl req -x509 -newkey rsa:2048 -nodes -days 365 \
        -keyout "$tls_dir/tls.key" -out "$tls_dir/tls.crt" \
        -subj "/CN=localhost" \
        -addext "subjectAltName=DNS:localhost,IP:127.0.0.1"
    kubectl create secret tls knowverse-edge-tls -n "$NAMESPACE" \
        --cert="$tls_dir/tls.crt" --key="$tls_dir/tls.key"
fi

docker pull postgres:16.6-bookworm
docker tag postgres:16.6-bookworm knowverse/postgres:16.6-bookworm

docker pull redis:7.4.2-bookworm
docker tag redis:7.4.2-bookworm knowverse/redis:7.4.2-

docker pull rabbitmq:4.0.5-management
docker tag rabbitmq:4.0.5-management knowverse/rabbitmq:4.0.5-management

docker pull chrislusf/seaweedfs:4.58
docker tag chrislusf/seaweedfs:4.58 knowverse/seaweedfs:4.58

docker build --file "$ROOT/Dockerfile" --target knowverse-web \
    --tag knowverse/web-console:dev "$ROOT"
docker build --file "$ROOT/Dockerfile" --target knowverse-gateway \
    --tag knowverse/api-gateway:dev "$ROOT"
docker build --file "$ROOT/Dockerfile" --target knowverse-edge \
    --tag knowverse/tls-edge:dev "$ROOT"

kubectl apply -n "$NAMESPACE" -f "$K8S/config.yaml"
kubectl apply -n "$NAMESPACE" -f "$K8S/base.yaml"
kubectl create configmap knowverse-migrations \
    --namespace "$NAMESPACE" \
    --from-file="$ROOT/migrations" \
    --dry-run=client --output=yaml | kubectl apply -f -
kubectl create configmap knowverse-migration-runner \
    --namespace "$NAMESPACE" \
    --from-file="run-migrations.sh=$ROOT/scripts/run-migrations.sh" \
    --dry-run=client --output=yaml | kubectl apply -f -
kubectl apply -n "$NAMESPACE" -f "$K8S/network-policy.yaml"

printf 'Starting PostgreSQL...\n'
kubectl apply -n "$NAMESPACE" -f "$K8S/postgres.yaml"
kubectl rollout status statefulset/postgres -n "$NAMESPACE" --timeout=600s

printf 'Starting Redis...\n'
kubectl apply -n "$NAMESPACE" -f "$K8S/redis.yaml"
kubectl rollout status statefulset/redis -n "$NAMESPACE" --timeout=600s

printf 'Starting RabbitMQ...\n'
kubectl apply -n "$NAMESPACE" -f "$K8S/rabbitmq.yaml"
kubectl rollout status statefulset/rabbitmq -n "$NAMESPACE" --timeout=600s

printf 'Starting object store...\n'
kubectl apply -n "$NAMESPACE" -f "$K8S/object-store.yaml"
kubectl rollout status statefulset/object-store -n "$NAMESPACE" --timeout=600s

kubectl delete job knowverse-platform-migrations -n "$NAMESPACE" --ignore-not-found --wait=true

kubectl apply -f "$K8S/migration-job.yaml"
kubectl wait --for=condition=complete job/knowverse-platform-migrations \
    -n "$NAMESPACE" --timeout=600s
kubectl logs job/knowverse-platform-migrations -n "$NAMESPACE"

kubectl apply -k "$K8S"
kubectl rollout status deployment/knowverse-web -n "$NAMESPACE" --timeout=300s
kubectl rollout status deployment/knowverse-gateway -n "$NAMESPACE" --timeout=300s
kubectl rollout status deployment/knowverse-edge -n "$NAMESPACE" --timeout=300s

printf 'Knowverse platform is ready in namespace %s.\n' "$NAMESPACE"
printf 'Run: kubectl port-forward --namespace %s service/knowverse-edge 8443:443\n' "$NAMESPACE"
printf 'Then open https://localhost:8443 (local self-signed certificate warning expected).\n'
