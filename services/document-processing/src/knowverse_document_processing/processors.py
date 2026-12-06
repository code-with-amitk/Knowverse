"""Format processors and routing registry."""

from __future__ import annotations

import csv
import io
import mimetypes
import os
import uuid
import xml.etree.ElementTree as ET
import zipfile
from pathlib import Path
from typing import Any, BinaryIO

from .adapters import KeyframeAdapter, OCRAdapter, TranscriptionAdapter, VisionAdapter
from .canonical import (
    CanonicalDocument,
    FailureArtifact,
    Lineage,
    Section,
    SourceOffset,
    Table,
)
from .chunking import ChunkingPolicy, chunk_canonical_document
from .classification import DocumentClassifier
from .extraction import extract_housing_fields


MIME_TYPES = {
    ".pdf": "application/pdf",
    ".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
    ".xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
    ".csv": "text/csv",
    ".txt": "text/plain",
    ".jpg": "image/jpeg",
    ".jpeg": "image/jpeg",
    ".png": "image/png",
    ".gif": "image/gif",
    ".bmp": "image/bmp",
    ".tiff": "image/tiff",
    ".mp3": "audio/mpeg",
    ".wav": "audio/wav",
    ".m4a": "audio/mp4",
    ".mp4": "video/mp4",
    ".mov": "video/quicktime",
    ".mkv": "video/x-matroska",
}


def _ids(source_id: str | None, artifact_id: str | None) -> tuple[str, str, str]:
    source = source_id or str(uuid.uuid4())
    artifact = artifact_id or str(uuid.uuid4())
    document = str(uuid.uuid4())
    return source, artifact, document


def _lineage(source_id: str, artifact_id: str, offset: SourceOffset) -> Lineage:
    return Lineage(source_id=source_id, artifact_id=artifact_id, offset=offset)


class BaseProcessor:
    name = "base"

    def __init__(
        self,
        classifier: DocumentClassifier | None = None,
        chunking: ChunkingPolicy | dict[str, Any] | None = None,
        source_id: str | None = None,
        artifact_id: str | None = None,
    ) -> None:
        self.classifier = classifier or DocumentClassifier()
        self.chunking = chunking
        self.source_id = source_id
        self.artifact_id = artifact_id

    def finalize(
        self,
        document: CanonicalDocument,
        text: str,
        metadata: dict[str, Any] | None = None,
    ) -> CanonicalDocument:
        document.classification = self.classifier.classify(text, metadata)
        document.metadata["extraction_template"] = (
            document.classification.get("document_type", "general")
        )
        document.metadata["extracted_fields"] = extract_housing_fields(
            text,
            document_type=document.classification.get("document_type", "general"),
        )
        chunk_canonical_document(document, self.chunking)
        return document

    def failure(
        self,
        error_code: str,
        message: str,
        provider_required: str | None = None,
        metadata: dict[str, Any] | None = None,
    ) -> FailureArtifact:
        source, artifact, _ = _ids(self.source_id, self.artifact_id)
        return FailureArtifact(
            str(uuid.uuid4()),
            source,
            artifact,
            error_code=error_code,
            message=message,
            provider_required=provider_required,
            metadata=metadata or {},
        )


class TXTProcessor(BaseProcessor):
    name = "txt"

    def process_bytes(
        self,
        data: bytes,
        *,
        filename: str = "document.txt",
        media_type: str = "text/plain",
    ) -> CanonicalDocument:
        text = data.decode("utf-8-sig")
        source, artifact, document_id = _ids(self.source_id, self.artifact_id)
        offset = SourceOffset(start=0, end=len(text), unit="character", line=1)
        lineage = _lineage(source, artifact, offset)
        document = CanonicalDocument(
            id=document_id,
            source_id=source,
            artifact_id=artifact,
            media_type=media_type,
            title=Path(filename).name,
            metadata={"filename": filename},
        )
        document.sections.append(
            Section(
                id=f"{document_id}:section:0",
                type="text",
                text=text,
                offset=offset,
                lineage=lineage,
            )
        )
        return self.finalize(document, text)

    process = process_bytes


class CSVProcessor(BaseProcessor):
    name = "csv"

    def process_bytes(
        self,
        data: bytes,
        *,
        filename: str = "document.csv",
        media_type: str = "text/csv",
    ) -> CanonicalDocument:
        text = data.decode("utf-8-sig")
        source, artifact, document_id = _ids(self.source_id, self.artifact_id)
        try:
            dialect = csv.Sniffer().sniff(text[:4096], delimiters=",;\t|")
        except csv.Error:
            dialect = csv.excel
        rows = list(csv.reader(io.StringIO(text), dialect=dialect))
        headers = rows[0] if rows else []
        body = rows[1:] if rows else []
        offset = SourceOffset(start=0, end=len(text), unit="character", table="csv")
        lineage = _lineage(source, artifact, offset)
        document = CanonicalDocument(
            id=document_id,
            source_id=source,
            artifact_id=artifact,
            media_type=media_type,
            title=Path(filename).name,
            metadata={"filename": filename, "delimiter": dialect.delimiter},
        )
        document.tables.append(
            Table(
                id=f"{document_id}:table:0",
                name="csv",
                headers=headers,
                rows=body,
                offset=offset,
                lineage=lineage,
                metadata={"line_count": len(rows)},
            )
        )
        document.sections.append(
            Section(
                id=f"{document_id}:section:0",
                type="table",
                text=text,
                offset=offset,
                lineage=lineage,
            )
        )
        return self.finalize(document, text)

    process = process_bytes


class PDFProcessor(BaseProcessor):
    name = "pdf"

    def process_bytes(
        self,
        data: bytes,
        *,
        filename: str = "document.pdf",
        media_type: str = "application/pdf",
    ) -> CanonicalDocument | FailureArtifact:
        try:
            from pypdf import PdfReader
        except ImportError:
            return self.failure(
                "provider_unavailable",
                "PDF extraction requires the optional 'pypdf' package",
                provider_required="pypdf",
            )
        source, artifact, document_id = _ids(self.source_id, self.artifact_id)
        try:
            reader = PdfReader(io.BytesIO(data))
            document = CanonicalDocument(
                id=document_id,
                source_id=source,
                artifact_id=artifact,
                media_type=media_type,
                title=Path(filename).name,
                metadata={"filename": filename, "page_count": len(reader.pages)},
            )
            absolute = 0
            all_text: list[str] = []
            for index, page in enumerate(reader.pages, start=1):
                page_text = page.extract_text() or ""
                all_text.append(page_text)
                end = absolute + len(page_text)
                offset = SourceOffset(
                    start=absolute,
                    end=end,
                    unit="character",
                    page=index,
                )
                document.sections.append(
                    Section(
                        id=f"{document_id}:section:{index}",
                        type="page",
                        text=page_text,
                        offset=offset,
                        lineage=_lineage(source, artifact, offset),
                        metadata={"page": index},
                    )
                )
                absolute = end + 1
            text = "\n".join(all_text)
            return self.finalize(document, text)
        except Exception as exc:
            return self.failure("extraction_failed", str(exc), provider_required="pypdf")

    process = process_bytes


class DOCXProcessor(BaseProcessor):
    name = "docx"
    NS = {"w": "http://schemas.openxmlformats.org/wordprocessingml/2006/main"}

    def process_bytes(
        self,
        data: bytes,
        *,
        filename: str = "document.docx",
        media_type: str = "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
    ) -> CanonicalDocument | FailureArtifact:
        source, artifact, document_id = _ids(self.source_id, self.artifact_id)
        try:
            with zipfile.ZipFile(io.BytesIO(data)) as archive:
                root = ET.fromstring(archive.read("word/document.xml"))

            document = CanonicalDocument(
                id=document_id,
                source_id=source,
                artifact_id=artifact,
                media_type=media_type,
                title=Path(filename).name,
                metadata={"filename": filename},
            )
            absolute = 0
            pieces: list[str] = []
            section_number = 0
            for paragraph in root.findall(".//w:body/w:p", self.NS):
                text = "".join(
                    node.text or ""
                    for node in paragraph.findall(".//w:t", self.NS)
                )
                if not text:
                    continue
                end = absolute + len(text)
                offset = SourceOffset(start=absolute, end=end, unit="character")
                section_number += 1
                document.sections.append(
                    Section(
                        id=f"{document_id}:section:{section_number}",
                        type="paragraph",
                        text=text,
                        offset=offset,
                        lineage=_lineage(source, artifact, offset),
                    )
                )
                pieces.append(text)
                absolute = end + 1

            table_number = 0
            for table in root.findall(".//w:tbl", self.NS):
                table_rows: list[list[str]] = []
                for row in table.findall("./w:tr", self.NS):
                    cells = [
                        "".join(node.text or "" for node in cell.findall(".//w:t", self.NS))
                        for cell in row.findall("./w:tc", self.NS)
                    ]
                    table_rows.append(cells)
                if not table_rows:
                    continue
                table_number += 1
                headers = table_rows[0]
                offset = SourceOffset(
                    start=absolute,
                    end=len("\n".join(" | ".join(row) for row in table_rows)) + absolute,
                    unit="character",
                    table=f"table-{table_number}",
                )
                document.tables.append(
                    Table(
                        id=f"{document_id}:table:{table_number}",
                        name=f"table-{table_number}",
                        headers=headers,
                        rows=table_rows[1:],
                        offset=offset,
                        lineage=_lineage(source, artifact, offset),
                    )
                )
            text = "\n".join(pieces)
            return self.finalize(document, text)
        except (KeyError, zipfile.BadZipFile, ET.ParseError) as exc:
            return self.failure("invalid_docx", str(exc))

    process = process_bytes


class XLSXProcessor(BaseProcessor):
    name = "xlsx"
    NS = {
        "m": "http://schemas.openxmlformats.org/spreadsheetml/2006/main",
        "r": "http://schemas.openxmlformats.org/officeDocument/2006/relationships",
    }

    def process_bytes(
        self,
        data: bytes,
        *,
        filename: str = "document.xlsx",
        media_type: str = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
    ) -> CanonicalDocument | FailureArtifact:
        source, artifact, document_id = _ids(self.source_id, self.artifact_id)
        try:
            with zipfile.ZipFile(io.BytesIO(data)) as archive:
                shared: list[str] = []
                if "xl/sharedStrings.xml" in archive.namelist():
                    shared_root = ET.fromstring(archive.read("xl/sharedStrings.xml"))
                    for item in shared_root.findall("./m:si", self.NS):
                        shared.append("".join(
                            node.text or "" for node in item.findall(".//m:t", self.NS)
                        ))

                workbook = ET.fromstring(archive.read("xl/workbook.xml"))
                rels = ET.fromstring(
                    archive.read("xl/_rels/workbook.xml.rels")
                )
                rel_map = {
                    rel.attrib["Id"]: rel.attrib["Target"].lstrip("/")
                    for rel in rels
                }

            document = CanonicalDocument(
                id=document_id,
                source_id=source,
                artifact_id=artifact,
                media_type=media_type,
                title=Path(filename).name,
                metadata={"filename": filename},
            )
            absolute = 0
            text_parts: list[str] = []
            sheet_number = 0
            for sheet in workbook.findall("./m:sheets/m:sheet", self.NS):
                sheet_number += 1
                name = sheet.attrib.get("name", f"Sheet{sheet_number}")
                rel_id = sheet.attrib.get(
                    "{http://schemas.openxmlformats.org/officeDocument/2006/relationships}id"
                )
                target = rel_map.get(rel_id or "", f"xl/worksheets/sheet{sheet_number}.xml")
                if not target.startswith("xl/"):
                    target = f"xl/{target}"
                with zipfile.ZipFile(io.BytesIO(data)) as archive:
                    sheet_root = ET.fromstring(archive.read(target))

                rows: list[list[str]] = []
                for row in sheet_root.findall(".//m:sheetData/m:row", self.NS):
                    cells: list[str] = []
                    for cell in row.findall("./m:c", self.NS):
                        value = cell.find("./m:v", self.NS)
                        value_text = "" if value is None or value.text is None else value.text
                        if cell.attrib.get("t") == "s" and value_text:
                            value_text = shared[int(value_text)]
                        elif cell.attrib.get("t") == "inlineStr":
                            inline = cell.find("./m:is", self.NS)
                            value_text = (
                                "".join(node.text or "" for node in inline.findall(".//m:t", self.NS))
                                if inline is not None
                                else ""
                            )
                        cells.append(value_text)
                    rows.append(cells)
                if not rows:
                    continue
                sheet_text = "\n".join("\t".join(row) for row in rows)
                end = absolute + len(sheet_text)
                offset = SourceOffset(
                    start=absolute,
                    end=end,
                    unit="character",
                    sheet=name,
                )
                document.sections.append(
                    Section(
                        id=f"{document_id}:section:{sheet_number}",
                        type="sheet",
                        text=sheet_text,
                        title=name,
                        offset=offset,
                        lineage=_lineage(source, artifact, offset),
                        metadata={"sheet": name},
                    )
                )
                document.tables.append(
                    Table(
                        id=f"{document_id}:table:{sheet_number}",
                        name=name,
                        headers=rows[0],
                        rows=rows[1:],
                        offset=offset,
                        lineage=_lineage(source, artifact, offset),
                    )
                )
                text_parts.append(sheet_text)
                absolute = end + 1
            text = "\n".join(text_parts)
            return self.finalize(document, text)
        except (KeyError, zipfile.BadZipFile, ET.ParseError, IndexError, ValueError) as exc:
            return self.failure("invalid_xlsx", str(exc))

    process = process_bytes


class MediaProcessor(BaseProcessor):
    name = "media"

    def __init__(
        self,
        *args: Any,
        ocr: OCRAdapter | None = None,
        vision: VisionAdapter | None = None,
        transcription: TranscriptionAdapter | None = None,
        keyframes: KeyframeAdapter | None = None,
        **kwargs: Any,
    ) -> None:
        super().__init__(*args, **kwargs)
        self.ocr = ocr
        self.vision = vision
        self.transcription = transcription
        self.keyframes = keyframes


class ImageProcessor(MediaProcessor):
    name = "image"

    def process_bytes(
        self,
        data: bytes,
        *,
        filename: str = "image",
        media_type: str = "image/*",
    ) -> CanonicalDocument | FailureArtifact:
        text = ""
        provider_required = "ocr"
        if self.ocr:
            try:
                text = self.ocr.extract_text(data, {"filename": filename, "media_type": media_type})
            except Exception as exc:
                return self.failure("provider_failed", str(exc), provider_required="ocr")
        elif self.vision:
            try:
                text = self.vision.describe(data, {"filename": filename, "media_type": media_type})
                provider_required = "vision"
            except Exception as exc:
                return self.failure("provider_failed", str(exc), provider_required="vision")
        if not text:
            return self.failure(
                "provider_required",
                "Image text extraction requires a configured OCR or vision adapter",
                provider_required=provider_required,
                metadata={"filename": filename, "media_type": media_type},
            )
        source, artifact, document_id = _ids(self.source_id, self.artifact_id)
        offset = SourceOffset(start=0, end=len(text), unit="character")
        document = CanonicalDocument(
            id=document_id,
            source_id=source,
            artifact_id=artifact,
            media_type=media_type,
            title=filename,
            metadata={"filename": filename},
        )
        document.sections.append(
            Section(
                id=f"{document_id}:section:0",
                type="image_extraction",
                text=text,
                offset=offset,
                lineage=_lineage(source, artifact, offset),
                metadata={"provider": "ocr" if self.ocr else "vision"},
            )
        )
        return self.finalize(document, text)


class AudioProcessor(MediaProcessor):
    name = "audio"

    def process_bytes(
        self,
        data: bytes,
        *,
        filename: str = "audio",
        media_type: str = "audio/*",
    ) -> CanonicalDocument | FailureArtifact:
        if not self.transcription:
            return self.failure(
                "provider_required",
                "Audio transcription requires a configured transcription adapter",
                provider_required="transcription",
                metadata={"filename": filename, "media_type": media_type},
            )
        try:
            text = self.transcription.transcribe(
                data, {"filename": filename, "media_type": media_type}
            )
        except Exception as exc:
            return self.failure("provider_failed", str(exc), provider_required="transcription")
        source, artifact, document_id = _ids(self.source_id, self.artifact_id)
        offset = SourceOffset(start=0, end=len(text), unit="character")
        document = CanonicalDocument(
            id=document_id,
            source_id=source,
            artifact_id=artifact,
            media_type=media_type,
            title=filename,
            metadata={"filename": filename},
        )
        document.sections.append(
            Section(
                id=f"{document_id}:section:0",
                type="transcript",
                text=text,
                offset=offset,
                lineage=_lineage(source, artifact, offset),
                metadata={"provider": "transcription"},
            )
        )
        return self.finalize(document, text)


class VideoProcessor(MediaProcessor):
    name = "video"

    def process_bytes(
        self,
        data: bytes,
        *,
        filename: str = "video",
        media_type: str = "video/*",
    ) -> CanonicalDocument | FailureArtifact:
        if not self.keyframes:
            return self.failure(
                "provider_required",
                "Video processing requires keyframe and/or transcription adapters",
                provider_required="keyframe",
                metadata={"filename": filename, "media_type": media_type},
            )
        try:
            frames = self.keyframes.extract_keyframes(
                data, {"filename": filename, "media_type": media_type}
            )
        except Exception as exc:
            return self.failure("provider_failed", str(exc), provider_required="keyframe")
        transcript = ""
        if self.transcription:
            try:
                transcript = self.transcription.transcribe(
                    data, {"filename": filename, "media_type": media_type}
                )
            except Exception as exc:
                return self.failure("provider_failed", str(exc), provider_required="transcription")
        source, artifact, document_id = _ids(self.source_id, self.artifact_id)
        text = transcript
        offset = SourceOffset(start=0, end=len(text), unit="character")
        document = CanonicalDocument(
            id=document_id,
            source_id=source,
            artifact_id=artifact,
            media_type=media_type,
            title=filename,
            metadata={"filename": filename, "keyframe_count": len(frames)},
        )
        for index, frame in enumerate(frames):
            from .canonical import Figure

            document.figures.append(
                Figure(
                    id=f"{document_id}:figure:{index}",
                    kind="keyframe",
                    text=str(frame.get("description", "")),
                    path=str(frame["path"]) if frame.get("path") else None,
                    lineage=_lineage(source, artifact, offset),
                    metadata=frame,
                )
            )
        if text:
            document.sections.append(
                Section(
                    id=f"{document_id}:section:0",
                    type="transcript",
                    text=text,
                    offset=offset,
                    lineage=_lineage(source, artifact, offset),
                    metadata={"provider": "transcription"},
                )
            )
        if not text and not frames:
            return self.failure(
                "provider_required",
                "Video adapters returned no content",
                provider_required="keyframe",
            )
        return self.finalize(document, text)


class ProcessorRegistry:
    def __init__(self) -> None:
        self._processors: dict[str, type[BaseProcessor] | BaseProcessor] = {}

    def register(self, media_type_or_extension: str, processor: type[BaseProcessor] | BaseProcessor) -> None:
        key = media_type_or_extension.lower()
        self._processors[key] = processor
        if key.startswith("."):
            mimetype = MIME_TYPES.get(key)
            if mimetype:
                self._processors[mimetype] = processor

    def get(self, media_type_or_extension: str) -> type[BaseProcessor] | BaseProcessor | None:
        key = media_type_or_extension.lower()
        if not key.startswith(".") and "/" not in key:
            key = f".{key}"
        return self._processors.get(key)

    def default_registry(
        self,
        classifier: DocumentClassifier | None = None,
        chunking: ChunkingPolicy | dict[str, Any] | None = None,
    ) -> "ProcessorRegistry":
        registry = ProcessorRegistry()
        for extension, processor in (
            (".pdf", PDFProcessor),
            (".docx", DOCXProcessor),
            (".xlsx", XLSXProcessor),
            (".csv", CSVProcessor),
            (".txt", TXTProcessor),
        ):
            registry.register(extension, processor)
        for ext in (".jpg", ".jpeg", ".png", ".gif", ".bmp", ".tiff"):
            registry.register(ext, ImageProcessor)
        for ext in (".mp3", ".wav", ".m4a"):
            registry.register(ext, AudioProcessor)
        for ext in (".mp4", ".mov", ".mkv"):
            registry.register(ext, VideoProcessor)
        return registry


def ProcessorRouter(*args: Any, **kwargs: Any) -> Any:
    """Compatibility constructor for the routing facade."""

    from .router import DocumentProcessorRouter

    return DocumentProcessorRouter(*args, **kwargs)
