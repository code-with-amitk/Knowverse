"""Command-line entry point for processing a document into canonical JSON."""

from __future__ import annotations

import argparse
import json
import sys
from pathlib import Path
from typing import Sequence

from .canonical import FailureArtifact
from .router import DocumentProcessorRouter


def _parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(
        prog="knowverse-document-processing",
        description="Process a document file and write its canonical representation as JSON.",
    )
    parser.add_argument("path", type=Path, help="input document file")
    parser.add_argument("--source-id", help="stable source identifier")
    parser.add_argument("--artifact-id", help="stable original-artifact identifier")
    parser.add_argument(
        "--source-metadata-json",
        default="{}",
        metavar="JSON",
        help="source metadata object encoded as JSON (default: {})",
    )
    parser.add_argument("--media-type", help="override media type inferred from the file extension")
    return parser


def main(argv: Sequence[str] | None = None) -> int:
    args = _parser().parse_args(argv)
    try:
        source_metadata = json.loads(args.source_metadata_json)
    except json.JSONDecodeError as exc:
        print(f"error: --source-metadata-json must be valid JSON ({exc.msg})", file=sys.stderr)
        return 2
    if not isinstance(source_metadata, dict):
        print("error: --source-metadata-json must contain a JSON object", file=sys.stderr)
        return 2

    try:
        data = args.path.read_bytes()
    except OSError as exc:
        print(f"error: cannot read input file ({exc.strerror or exc.__class__.__name__})", file=sys.stderr)
        return 2

    try:
        result = DocumentProcessorRouter().process(
            data,
            filename=args.path.name,
            media_type=args.media_type,
            source_id=args.source_id,
            artifact_id=args.artifact_id,
            source_metadata=source_metadata,
        )
    except Exception as exc:
        print(f"error: processing failed ({exc.__class__.__name__})", file=sys.stderr)
        return 1

    if isinstance(result, FailureArtifact):
        provider = (
            f" (required adapter: {result.provider_required})"
            if result.provider_required
            else ""
        )
        print(f"error: {result.error_code}{provider}", file=sys.stderr)
        return 1

    json.dump(result.to_dict(), sys.stdout, ensure_ascii=False, sort_keys=True)
    sys.stdout.write("\n")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
