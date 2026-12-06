# Model Abstraction

## Principle

Knowverse must not depend on a single model vendor. Provider SDKs, credentials, and provider-specific
response types remain at the provider adapter edge.

## Supported Capabilities

Separate configurations and interfaces exist for embeddings, text generation, vision, reranking,
and document extraction.

## Provider Backends

Initial backend targets include OpenAI, Anthropic, Google Gemini, Ollama, vLLM, llama.cpp, and
other OpenAI-compatible providers. Local backends are preferred for customers with strict data
residence requirements.

The Go package currently includes Ollama embedding/chat, Gemini embedding/generation, Anthropic
generation with local Ollama embeddings, and OpenAI-compatible embedding/chat adapters for OpenAI,
vLLM, and llama.cpp. Ollama endpoints are restricted to loopback hosts. External providers require
explicit approval and read API keys only through server-side environment-variable references.

Local defaults are `llama3.2` for generation and `nomic-embed-text` for embeddings, served by
Ollama on `127.0.0.1:11434`. Provider calls enforce timeouts and return provider/model/token/latency
usage metadata. Errors are explicit; no synthetic answer is returned on provider failure.

## Configuration

Model configuration includes provider, model name, embedding model, endpoint, and server-side
authentication environment reference, plus external-provider approval and timeout. Durable,
versioned per-workspace configuration, retry/fallback policy, and cost aggregation remain follow-up
work.

## External Data Policy

External provider calls require explicit workspace configuration and authorization. A workspace can
disable external providers and require a local-only set. Prompts and retrieval context must not send
customer data outside the selected provider boundary.

## Resilience

Provider calls use bounded retries, timeouts, output schema validation, and safe fallback behavior.
Provider failures must not silently fabricate answers. Model cost and token use are measured per
tenant and trace.
