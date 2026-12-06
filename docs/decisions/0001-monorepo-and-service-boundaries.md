# ADR 0001: Monorepo and Initial Service Boundaries

- **Status:** Proposed
- **Context:** The product needs Go platform services and Python AI/document services without
  creating a fragmented MVP.
- **Decision:** Use one monorepo. Keep Go entry points in `cmd/` and internally partitioned packages
  in `internal/`. Keep Python document-processing workers in `services/document-processing/`.
  Share interfaces in `pkg/contracts/`. Deploy modular binaries initially if operations require,
  but do not introduce a service mesh or independent databases.
- **Consequences:** Teams share schemas, contracts, and test fixtures, while runtime boundaries
  remain replaceable. A future split is possible, but source is initially coupled by repository.
- **Alternatives:** Multiple repositories would complicate contract synchronization in the MVP.
  Separate microservices immediately would add deployment and observability cost before measured need.
- **Verification:** CI builds both boundaries; interface tests cover provider and worker contracts.
