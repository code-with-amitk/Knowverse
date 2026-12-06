"""Configurable policy-based chunking with parent-child relationships."""

from __future__ import annotations

from dataclasses import dataclass
from typing import Any

from .canonical import CanonicalDocument, DocumentChunk, Lineage, SourceOffset


@dataclass
class ChunkingConfig:
    parent_chars: int = 4000
    child_chars: int = 1000
    overlap_chars: int = 100

    def validate(self) -> None:
        if self.parent_chars <= 0 or self.child_chars <= 0:
            raise ValueError("chunk sizes must be positive")
        if self.overlap_chars < 0 or self.overlap_chars >= self.child_chars:
            raise ValueError("overlap must be non-negative and smaller than child size")
        if self.child_chars > self.parent_chars:
            raise ValueError("child size cannot exceed parent size")


class ChunkingPolicy:
    def __init__(
        self,
        parent_chars: int = 4000,
        child_chars: int = 1000,
        overlap_chars: int = 100,
    ) -> None:
        self.config = ChunkingConfig(parent_chars, child_chars, overlap_chars)
        self.config.validate()

    @classmethod
    def from_config(cls, config: dict[str, Any] | ChunkingConfig | None) -> "ChunkingPolicy":
        if config is None:
            return cls()
        if isinstance(config, ChunkingConfig):
            config.validate()
            return cls(config.parent_chars, config.child_chars, config.overlap_chars)
        return cls(
            int(config.get("parent_chars", 4000)),
            int(config.get("child_chars", 1000)),
            int(config.get("overlap_chars", 100)),
        )


def chunk_canonical_document(
    document: CanonicalDocument,
    policy: ChunkingPolicy | dict[str, Any] | ChunkingConfig | None = None,
) -> list[DocumentChunk]:
    if not isinstance(policy, ChunkingPolicy):
        policy = ChunkingPolicy.from_config(policy)
    text = document.text
    if not text:
        document.chunks = []
        return document.chunks

    chunks: list[DocumentChunk] = []
    parent_size = policy.config.parent_chars
    child_size = policy.config.child_chars
    overlap = policy.config.overlap_chars

    parent_start = 0
    parent_number = 0
    while parent_start < len(text):
        parent_end = min(parent_start + parent_size, len(text))
        parent_id = f"{document.id}:parent:{parent_number}"
        parent_offset = SourceOffset(start=parent_start, end=parent_end)
        parent_lineage = Lineage(
            source_id=document.source_id,
            artifact_id=document.artifact_id,
            offset=parent_offset,
        )
        parent = DocumentChunk(
            id=parent_id,
            text=text[parent_start:parent_end],
            kind="parent",
            offset=parent_offset,
            lineage=parent_lineage,
        )

        child_start = parent_start
        child_number = 0
        while child_start < parent_end:
            child_end = min(child_start + child_size, parent_end)
            child_id = f"{document.id}:child:{parent_number}:{child_number}"
            child_offset = SourceOffset(start=child_start, end=child_end)
            child_lineage = Lineage(
                source_id=document.source_id,
                artifact_id=document.artifact_id,
                parent_id=parent_id,
                offset=child_offset,
            )
            child = DocumentChunk(
                id=child_id,
                text=text[child_start:child_end],
                kind="child",
                parent_id=parent_id,
                offset=child_offset,
                lineage=child_lineage,
            )
            parent.child_ids.append(child_id)
            chunks.append(child)
            child_number += 1
            next_start = child_end - overlap
            if next_start <= child_start:
                next_start = child_end
            child_start = next_start

        chunks.append(parent)
        parent_number += 1
        parent_start = parent_end

    document.chunks = chunks
    return chunks
