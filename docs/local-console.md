# Run the local customer console

The local console serves a workspace overview, direct upload/folder selection, source status,
and a grounded chat window. It binds only to a loopback address and uses a fixed local-development
identity; it is not an authentication implementation for deployment.

## Requirements

- Go 1.24+
- Ollama running locally
- Ollama chat and embedding models:

```shell
ollama serve
```

In another terminal, pull the required models:

```shell
ollama pull llama3.2
ollama pull nomic-embed-text
```

To enable the format-specific processing worker, install the local Python package:

```shell
python3 -m pip install -e 'services/document-processing[pdf]'
```

## Start

From the repository root:

```shell
make web-console
```

On the same machine, open [http://127.0.0.1:8093](http://127.0.0.1:8093). If the repository is
running in a remote SSH, WSL, container, or Codespace workspace, forward port `8093` in VS Code's
**Ports** panel and open the forwarded address shown there. In that setup, `127.0.0.1` in your
desktop browser refers to your desktop, not the remote workspace.

Upload supported files or select a folder.
The installed worker extracts supported PDF, DOCX, XLSX, CSV, and TXT content; OCR, image,
audio, and video processing return explicit provider-required errors unless those adapters are
configured. If the Python worker is unavailable, the console falls back to TXT/CSV/Markdown/log.
The app indexes uploaded content in memory; all documents and chat state are discarded when the
server stops.

If the page still does not open, verify from the workspace terminal with
`curl http://127.0.0.1:8093/api/health`, then confirm port `8093` is forwarded and open the forwarded
URL. The development server deliberately binds only to loopback; do not change it to `0.0.0.0` to
work around forwarding because this local console uses a fixed development identity and is not
designed for direct network exposure.

Optional model/server overrides can be set in the shell before starting:

```shell
export KNOWVERSE_WEB_ADDR=127.0.0.1:8093
export KNOWVERSE_MODEL_PROVIDER=ollama
export KNOWVERSE_MODEL_BASE_URL=http://127.0.0.1:11434
export KNOWVERSE_MODEL_NAME=llama3.2
export KNOWVERSE_EMBEDDING_MODEL=nomic-embed-text
make web-console
```

On Windows PowerShell, the equivalent start command from the repository root is:

```powershell
go run .\cmd\knowverse-web
```

The logging configuration is read from `configs/logging.json`, or from the path in
`KNOWVERSE_LOG_CONFIG`. Its `backend` can be `file`, `stdout`, or `both`; the example writes
structured JSON records to `logs/knowverse.log`. The file and its parent directory are created
automatically. Request logs include a trace ID, local principal/workspace, route, status, and
duration. Chat logs identify retrieval, document authorization, and model-generation stages.

`log_query_text` controls whether the full submitted query is written to the log. It is enabled
in the local example to meet the development logging requirement, but queries may contain
personal or confidential data; disable it before handling real customer data unless query
retention has been explicitly approved.

## Current local-console scope

- TXT, CSV, Markdown, and log upload, chunking, embedding, hybrid retrieval, citations, and
  answer generation are available without the worker.
- With the Python package installed, PDF, DOCX, and XLSX file content is extracted and indexed.
  OCR, vision, transcription, and keyframe extraction require their provider adapters.
- `pypdf` is installed by the `[pdf]` extra; without it, PDF processing emits a clear failure.
- Google Drive, Slack, Confluence, GitHub, and Gmail are shown as connectors, but their OAuth
  clients and synchronization flows must be configured/implemented before connecting customer
  accounts. The UI labels these as not configured; no credentials are sent to the browser.
- The in-memory index and local development identity are for evaluation only. Production requires
  persistent tenant-scoped stores, real authentication, per-request authorization, and configured
  connector credentials.

## External models

Ollama is the default and keeps model requests local. Compatible OpenAI-style adapters support
OpenAI, vLLM, and llama.cpp endpoints when an administrator explicitly enables an external
workspace provider. Never put API keys in the browser or commit them; use server-side secret
references. Unconfigured external provider calls fail closed.
