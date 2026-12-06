# Deployment

## Supported Models

- Hosted SaaS.
- Customer private cloud.
- Customer on-premises.

The application data plane must operate independently from the central SaaS control plane after
deployment. All customer configuration and model policy remain customer-controlled.

## Initial MVP Topology

Start with a small number of deployables:

- API and administration service.
- Ingestion and orchestration worker.
- Document-processing worker.
- Retrieval and generation worker or gateway.
- PostgreSQL and pgvector.
- S3-compatible storage.
- Optional Redis and OpenSearch components.
- Kafka only where asynchronous reliability justifies it.

## Updates

Application updates, container images, models, configuration, and migrations are separate versioned
channels. Artifacts are signed and verified. Database migrations require preflight, backup, and
rollback guidance. Customer update policies govern installation timing.

## Operations

Deployment includes liveness, readiness, health checks, metrics, traces, logs, resource limits,
backup/restore, retention, deletion, and audit exports. Deployments use Docker and Helm for
Kubernetes environments.
