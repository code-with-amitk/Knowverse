import contextlib
import json
import unittest
import zipfile
from io import BytesIO
from io import StringIO
from pathlib import Path
from unittest.mock import patch

from knowverse_document_processing import (
    ChunkingPolicy,
    DocumentProcessorRouter,
    OllamaModelAdapter,
    __version__,
)
from knowverse_document_processing.chunking import chunk_canonical_document
from knowverse_document_processing.classification import classify_document
from knowverse_document_processing.cli import main as cli_main
from knowverse_document_processing.extraction import extract_housing_fields
from knowverse_document_processing.processors import (
    CSVProcessor,
    DOCXProcessor,
    XLSXProcessor,
)


class PackageTests(unittest.TestCase):
    def test_package_version_is_defined(self) -> None:
        self.assertEqual(__version__, "0.0.0")


class ProcessingTests(unittest.TestCase):
    def test_cli_emits_canonical_json_and_accepts_source_metadata(self) -> None:
        stdout = StringIO()
        stderr = StringIO()
        with (
            patch.object(Path, "read_bytes", return_value=b"Sample document"),
            contextlib.redirect_stdout(stdout),
            contextlib.redirect_stderr(stderr),
        ):
            status = cli_main([
                str(Path(__file__).with_suffix(".txt")),
                "--source-id",
                "cli-source",
                "--artifact-id",
                "cli-artifact",
                "--source-metadata-json",
                '{"connector":"upload","workspace":"w-1"}',
            ])
        self.assertEqual(status, 0)
        self.assertEqual(stderr.getvalue(), "")
        canonical = json.loads(stdout.getvalue())
        self.assertEqual(canonical["schema"], "knowverse.canonical-document.v1")
        self.assertEqual(canonical["source_id"], "cli-source")
        self.assertEqual(canonical["artifact_id"], "cli-artifact")
        self.assertEqual(
            canonical["metadata"]["source_metadata"],
            {"connector": "upload", "workspace": "w-1"},
        )

    def test_cli_reports_processing_failures_to_stderr_only(self) -> None:
        stdout = StringIO()
        stderr = StringIO()
        with contextlib.redirect_stdout(stdout), contextlib.redirect_stderr(stderr):
            status = cli_main([__file__])
        self.assertEqual(status, 1)
        self.assertEqual(stdout.getvalue(), "")
        self.assertIn("unsupported_format", stderr.getvalue())
        self.assertNotIn("import unittest", stderr.getvalue())

    def test_txt_routes_serializes_and_chunks(self) -> None:
        router = DocumentProcessorRouter()
        document = router.process(
            b"First line\nSecond line",
            filename="notes.txt",
            source_id="source-1",
            artifact_id="artifact-1",
        )
        self.assertNotIn("error_code", document.to_dict())
        self.assertEqual(document.media_type, "text/plain")
        self.assertEqual(document.sections[0].text, "First line\nSecond line")
        self.assertEqual(document.sections[0].lineage.source_id, "source-1")
        self.assertTrue(document.chunks)
        parent = next(chunk for chunk in document.chunks if chunk.kind == "parent")
        child = next(chunk for chunk in document.chunks if chunk.kind == "child")
        self.assertEqual(child.parent_id, parent.id)
        self.assertIn(child.id, parent.child_ids)
        payload = document.to_dict()
        self.assertEqual(payload["schema"], "knowverse.canonical-document.v1")

    def test_csv_creates_table_with_header_and_rows(self) -> None:
        result = CSVProcessor().process_bytes(
            b"name,amount\nLift,120\nGarden,80\n",
            filename="society.csv",
        )
        self.assertEqual(result.tables[0].headers, ["name", "amount"])
        self.assertEqual(result.tables[0].rows, [["Lift", "120"], ["Garden", "80"]])
        self.assertEqual(result.classification["document_type"], "general")

    def test_docx_processor_uses_openxml_parts(self) -> None:
        buffer = BytesIO()
        with zipfile.ZipFile(buffer, "w") as archive:
            archive.writestr(
                "word/document.xml",
                '<?xml version="1.0"?>'
                '<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">'
                "<w:body><w:p><w:r><w:t>Meeting minutes</w:t></w:r></w:p>"
                "<w:p><w:r><w:t>Resolution approved</w:t></w:r></w:p></w:body></w:document>",
            )
        result = DOCXProcessor().process_bytes(
            buffer.getvalue(), filename="minutes.docx"
        )
        self.assertEqual(len(result.sections), 2)
        self.assertEqual(result.classification["document_type"], "meeting_minutes")

    def test_xlsx_processor_reads_sheet_and_table(self) -> None:
        buffer = BytesIO()
        with zipfile.ZipFile(buffer, "w") as archive:
            archive.writestr(
                "xl/workbook.xml",
                '<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" '
                'xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">'
                '<sheets><sheet name="Budget" sheetId="1" r:id="rId1"/></sheets></workbook>',
            )
            archive.writestr(
                "xl/_rels/workbook.xml.rels",
                '<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">'
                '<Relationship Id="rId1" Target="worksheets/sheet1.xml"/></Relationships>',
            )
            archive.writestr(
                "xl/worksheets/sheet1.xml",
                '<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">'
                "<sheetData><row><c><v>A</v></c><c><v>100</v></c></row>"
                "<row><c><v>B</v></c><c><v>200</v></c></row></sheetData></worksheet>",
            )
        result = XLSXProcessor().process_bytes(buffer.getvalue(), filename="budget.xlsx")
        self.assertEqual(result.tables[0].name, "Budget")
        self.assertEqual(result.tables[0].rows, [["B", "200"]])

    def test_media_adapters_return_explicit_failures(self) -> None:
        router = DocumentProcessorRouter()
        image = router.process(b"not real bytes", filename="photo.png")
        self.assertEqual(image.error_code, "provider_required")
        self.assertEqual(image.provider_required, "ocr")
        audio = router.process(b"not real bytes", filename="call.mp3")
        self.assertEqual(audio.provider_required, "transcription")
        video = router.process(b"not real bytes", filename="meeting.mp4")
        self.assertEqual(video.provider_required, "keyframe")

    def test_unsupported_format_is_failure_artifact(self) -> None:
        result = DocumentProcessorRouter().process(b"data", filename="archive.bin")
        self.assertEqual(result.error_code, "unsupported_format")

    def test_configurable_chunking_and_overlap_validation(self) -> None:
        router = DocumentProcessorRouter(chunking={"parent_chars": 20, "child_chars": 8, "overlap_chars": 2})
        document = router.process(b"abcdefghijklmnopqrstuvwxyz0123456789", filename="long.txt")
        parent = next(chunk for chunk in document.chunks if chunk.kind == "parent")
        self.assertLessEqual(parent.offset.end - parent.offset.start, 20)
        with self.assertRaises(ValueError):
            ChunkingPolicy(child_chars=5, overlap_chars=5)

    def test_classification_supports_housing_types(self) -> None:
        result = classify_document("Vendor quotation and purchase order")
        self.assertEqual(result["document_type"], "vendor")

    def test_housing_invoice_extraction_template(self) -> None:
        fields = extract_housing_fields(
            "Invoice Number: INV-42\nInvoice Date: 12/10/2026\nAmount: Rs. 1,250",
            document_type="invoice",
        )
        self.assertEqual(fields["invoice_number"], "INV-42")
        self.assertEqual(fields["amount"], "1,250")


if __name__ == "__main__":
    unittest.main()
