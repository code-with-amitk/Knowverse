"""Canonical, format-independent document representations."""

from __future__ import annotations

from dataclasses import asdict, dataclass, field
from typing import Any


@dataclass
class SourceOffset:
    """A traceable location in a source artifact."""

    start: int = 0
    end: int = 0
    unit: str = "character"
    page: int | None = None
    line: int | None = None
    sheet: str | None = None
    table: str | None = None
    locator: str | None = None

    def to_dict(self) -> dict[str, Any]:
        return asdict(self)


@dataclass
class Lineage:
    """Source provenance for canonical content."""

    source_id: str
    artifact_id: str
    offset: SourceOffset
    parent_id: str | None = None
    metadata: dict[str, Any] = field(default_factory=dict)

    def to_dict(self) -> dict[str, Any]:
        data = asdict(self)
        data["offset"] = self.offset.to_dict()
        return data


@dataclass
class Section:
    id: str
    type: str
    text: str
    title: str | None = None
    offset: SourceOffset | None = None
    lineage: Lineage | None = None
    metadata: dict[str, Any] = field(default_factory=dict)

    def to_dict(self) -> dict[str, Any]:
        data = asdict(self)
        data["offset"] = self.offset.to_dict() if self.offset else None
        data["lineage"] = self.lineage.to_dict() if self.lineage else None
        return data


@dataclass
class Table:
    id: str
    name: str
    headers: list[str]
    rows: list[list[Any]]
    offset: SourceOffset | None = None
    lineage: Lineage | None = None
    metadata: dict[str, Any] = field(default_factory=dict)

    def to_dict(self) -> dict[str, Any]:
        data = asdict(self)
        data["offset"] = self.offset.to_dict() if self.offset else None
        data["lineage"] = self.lineage.to_dict() if self.lineage else None
        return data


@dataclass
class Figure:
    id: str
    kind: str
    text: str = ""
    path: str | None = None
    offset: SourceOffset | None = None
    lineage: Lineage | None = None
    metadata: dict[str, Any] = field(default_factory=dict)

    def to_dict(self) -> dict[str, Any]:
        data = asdict(self)
        data["offset"] = self.offset.to_dict() if self.offset else None
        data["lineage"] = self.lineage.to_dict() if self.lineage else None
        return data


@dataclass
class Citation:
    id: str
    text: str
    offset: SourceOffset | None = None
    lineage: Lineage | None = None
    metadata: dict[str, Any] = field(default_factory=dict)

    def to_dict(self) -> dict[str, Any]:
        data = asdict(self)
        data["offset"] = self.offset.to_dict() if self.offset else None
        data["lineage"] = self.lineage.to_dict() if self.lineage else None
        return data


@dataclass
class DocumentChunk:
    id: str
    text: str
    kind: str = "child"
    parent_id: str | None = None
    offset: SourceOffset | None = None
    lineage: Lineage | None = None
    child_ids: list[str] = field(default_factory=list)
    metadata: dict[str, Any] = field(default_factory=dict)

    def to_dict(self) -> dict[str, Any]:
        data = asdict(self)
        data["offset"] = self.offset.to_dict() if self.offset else None
        data["lineage"] = self.lineage.to_dict() if self.lineage else None
        return data


@dataclass
class CanonicalDocument:
    id: str
    source_id: str
    artifact_id: str
    media_type: str
    title: str | None = None
    sections: list[Section] = field(default_factory=list)
    tables: list[Table] = field(default_factory=list)
    figures: list[Figure] = field(default_factory=list)
    citations: list[Citation] = field(default_factory=list)
    chunks: list[DocumentChunk] = field(default_factory=list)
    classification: dict[str, Any] = field(default_factory=dict)
    metadata: dict[str, Any] = field(default_factory=dict)

    @property
    def text(self) -> str:
        return "\n".join(section.text for section in self.sections)

    def to_dict(self) -> dict[str, Any]:
        return {
            "schema": "knowverse.canonical-document.v1",
            "id": self.id,
            "source_id": self.source_id,
            "artifact_id": self.artifact_id,
            "media_type": self.media_type,
            "title": self.title,
            "sections": [item.to_dict() for item in self.sections],
            "tables": [item.to_dict() for item in self.tables],
            "figures": [item.to_dict() for item in self.figures],
            "citations": [item.to_dict() for item in self.citations],
            "chunks": [item.to_dict() for item in self.chunks],
            "classification": self.classification,
            "metadata": self.metadata,
        }


@dataclass
class Artifact:
    """An original or derived processing artifact."""

    id: str
    type: str
    path: str | None = None
    media_type: str | None = None
    metadata: dict[str, Any] = field(default_factory=dict)

    def to_dict(self) -> dict[str, Any]:
        return asdict(self)


@dataclass
class FailureArtifact:
    """Reviewable failure produced instead of silently returning empty content."""

    id: str
    source_id: str
    artifact_id: str
    status: str = "failed"
    error_code: str = "processing_failed"
    message: str = ""
    provider_required: str | None = None
    metadata: dict[str, Any] = field(default_factory=dict)

    def to_dict(self) -> dict[str, Any]:
        return {
            "schema": "knowverse.processing-failure.v1",
            "id": self.id,
            "source_id": self.source_id,
            "artifact_id": self.artifact_id,
            "status": self.status,
            "error_code": self.error_code,
            "message": self.message,
            "provider_required": self.provider_required,
            "metadata": self.metadata,
        }
