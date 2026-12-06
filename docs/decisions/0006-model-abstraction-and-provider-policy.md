# ADR 0006: Model Abstraction and Provider Policy

- **Status:** Proposed
- **Context:** Customers require SaaS, private cloud, and on-premises deployment with different
  provider and data-residence policies.
- **Decision:** Separate embeddings, generation, vision, extraction, and reranking behind provider-
  independent interfaces. Store provider/model/revision configuration at workspace scope. Keep
  application data from external providers unless the workspace explicitly allows it. Separate
  model and application versions.
- **Consequences:** Provider integration is isolated but every provider must satisfy common contracts,
  timeouts, schema validation, retry, and telemetry. Configuration and model rollout are more explicit.
- **Alternatives:** Direct SDK integration is simpler initially but makes provider independence,
  private deployment, testing, and policy enforcement harder.
- **Verification:** Core answer tests run against at least two implementations; external-call policy
  tests prove deny behavior for unconfigured providers.
