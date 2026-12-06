"""Processor routing helpers."""

from __future__ import annotations

from pathlib import Path
from typing import Any

from .adapters import KeyframeAdapter, OCRAdapter, TranscriptionAdapter, VisionAdapter
from .canonical import CanonicalDocument, FailureArtifact
from .classification import DocumentClassifier
from .chunking import ChunkingPolicy
from .processors import (
    MIME_TYPES,
    AudioProcessor,
    CSVProcessor,
    DOCXProcessor,
    ImageProcessor,
    PDFProcessor,
    ProcessorRegistry,
    TXTProcessor,
    VideoProcessor,
    XLSXProcessor,
)


class DocumentProcessorRouter:
    def __init__(
        self,
        registry: ProcessorRegistry | None = None,
        *,
        classifier: DocumentClassifier | None = None,
        chunking: ChunkingPolicy | dict[str, Any] | None = None,
        ocr: OCRAdapter | None = None,
        vision: VisionAdapter | None = None,
        transcription: TranscriptionAdapter | None = None,
        keyframes: KeyframeAdapter | None = None,
    ) -> None:
        self.registry = registry or ProcessorRegistry().default_registry(classifier, chunking)
        self.classifier = classifier
        self.chunking = chunking
        self.ocr = ocr
        self.vision = vision
        self.transcription = transcription
        self.keyframes = keyframes

    @classmethod
    def with_defaults(cls, **kwargs: Any) -> "DocumentProcessorRouter":
        return cls(**kwargs)

    def resolve(self, filename: str = "", media_type: str | None = None) -> type[Any] | Any | None:
        if media_type:
            processor = self.registry.get(media_type)
            if processor:
                return processor
        suffix = Path(filename).suffix.lower()
        if suffix:
            return self.registry.get(suffix)
        return None

    def process(
        self,
        data: bytes,
        *,
        filename: str = "document",
        media_type: str | None = None,
        source_id: str | None = None,
        artifact_id: str | None = None,
        source_metadata: dict[str, Any] | None = None,
    ) -> CanonicalDocument | FailureArtifact:
        media_type = media_type or MIME_TYPES.get(Path(filename).suffix.lower())
        processor = self.resolve(filename, media_type)
        if processor is None:
            return FailureArtifact(
                id="unsupported-format",
                source_id=source_id or "unknown",
                artifact_id=artifact_id or "unknown",
                error_code="unsupported_format",
                message=f"No processor configured for '{filename}'",
            )
        processor_kwargs: dict[str, Any] = {
            "classifier": self.classifier,
            "chunking": self.chunking,
            "source_id": source_id,
            "artifact_id": artifact_id,
        }
        if isinstance(processor, type):
            if issubclass(processor, (ImageProcessor, AudioProcessor, VideoProcessor)):
                processor_kwargs.update(
                    ocr=self.ocr,
                    vision=self.vision,
                    transcription=self.transcription,
                    keyframes=self.keyframes,
                )
            instance = processor(**processor_kwargs)
        else:
            instance = processor
        result = instance.process_bytes(
            data,
            filename=filename,
            media_type=media_type or "application/octet-stream",
        )
        if source_metadata:
            result.metadata["source_metadata"] = source_metadata
        return result

    process_bytes = process

    def process_path(
        self,
        path: str | Path,
        *,
        media_type: str | None = None,
        source_id: str | None = None,
        artifact_id: str | None = None,
        source_metadata: dict[str, Any] | None = None,
    ) -> CanonicalDocument | FailureArtifact:
        path = Path(path)
        return self.process(
            path.read_bytes(),
            filename=path.name,
            media_type=media_type,
            source_id=source_id,
            artifact_id=artifact_id,
            source_metadata=source_metadata,
        )


ProcessorRouter = DocumentProcessorRouter


def process_document(
    data: bytes,
    *,
    filename: str = "document",
    media_type: str | None = None,
    router: DocumentProcessorRouter | None = None,
    source_metadata: dict[str, Any] | None = None,
    **kwargs: Any,
) -> CanonicalDocument | FailureArtifact:
    return (router or DocumentProcessorRouter()).process(
        data,
        filename=filename,
        media_type=media_type,
        source_metadata=source_metadata,
        **kwargs,
    )
