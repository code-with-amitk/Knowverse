"""Knowverse document-processing package."""

from .adapters import (
    KeyframeAdapter,
    OllamaModelAdapter,
    OCRAdapter,
    TranscriptionAdapter,
    VisionAdapter,
)
from .canonical import (
    Artifact,
    CanonicalDocument,
    Citation,
    DocumentChunk,
    FailureArtifact,
    Figure,
    Lineage,
    Section,
    SourceOffset,
    Table,
)
from .chunking import ChunkingConfig, ChunkingPolicy, chunk_canonical_document
from .classification import DocumentClassifier, classify_document
from .extraction import TEMPLATES, extract_housing_fields
from .processors import (
    CSVProcessor,
    DOCXProcessor,
    PDFProcessor,
    TXTProcessor,
    XLSXProcessor,
    ProcessorRegistry,
)
from .router import DocumentProcessorRouter, ProcessorRouter, process_document

__version__ = "0.0.0"

__all__ = [
    "Artifact",
    "CanonicalDocument",
    "Citation",
    "DocumentChunk",
    "FailureArtifact",
    "Figure",
    "Lineage",
    "Section",
    "SourceOffset",
    "Table",
    "ChunkingConfig",
    "ChunkingPolicy",
    "chunk_canonical_document",
    "DocumentClassifier",
    "classify_document",
    "TEMPLATES",
    "extract_housing_fields",
    "KeyframeAdapter",
    "OllamaModelAdapter",
    "OCRAdapter",
    "TranscriptionAdapter",
    "VisionAdapter",
    "CSVProcessor",
    "DOCXProcessor",
    "PDFProcessor",
    "TXTProcessor",
    "XLSXProcessor",
    "ProcessorRegistry",
    "ProcessorRouter",
    "DocumentProcessorRouter",
    "process_document",
    "__version__",
]
