"""Housing-society extraction templates."""

from __future__ import annotations

import re
from typing import Any


TEMPLATES: dict[str, tuple[str, ...]] = {
    "invoice": ("invoice_number", "invoice_date", "vendor", "amount", "gst"),
    "meeting_minutes": ("meeting_date", "attendees", "agenda", "resolution"),
    "financial": ("period", "total", "balance", "currency"),
    "vendor": ("vendor", "quotation_number", "valid_until", "amount"),
    "resident": ("resident_name", "flat_number", "email", "phone"),
    "maintenance": ("ticket_id", "location", "issue", "assignee", "status"),
    "legal": ("notice_date", "party", "subject"),
    "report": ("period", "summary", "auditor"),
    "general": (),
}


def extract_housing_fields(
    text: str,
    document_type: str = "general",
) -> dict[str, Any]:
    """Extract bounded template fields with regex; unknown fields remain absent."""

    fields: dict[str, Any] = {}
    patterns = {
        "invoice_number": r"\b(?:invoice|bill)\s*(?:number|no\.?|#)?\s*:?\s*([A-Za-z0-9-]+)",
        "invoice_date": r"\b(?:invoice|bill)\s+date\s*:?\s*([0-9]{1,2}[-/][0-9]{1,2}[-/][0-9]{2,4})",
        "amount": r"\b(?:amount|total|due)\s*:?\s*[^\d]*([0-9][0-9,]*(?:\.[0-9]+)?)",
        "gst": r"\bGST\s*(?:IN|number)?\s*:?\s*([A-Z0-9]{15})",
        "meeting_date": r"\b(?:meeting|minutes)\s+date\s*:?\s*([0-9]{1,2}[-/][0-9]{1,2}[-/][0-9]{2,4})",
        "flat_number": r"\b(?:flat|apartment)\s*(?:number|no\.?|#)?\s*:?\s*([A-Za-z0-9/-]+)",
        "ticket_id": r"\b(?:ticket|work order)\s*(?:id|number|no\.?|#)?\s*:?\s*([A-Za-z0-9-]+)",
        "vendor": r"\b(?:vendor|contractor)\s*:?\s*([A-Za-z][A-Za-z0-9 .,&-]{1,80})",
    }
    for field in TEMPLATES.get(document_type, TEMPLATES["general"]):
        pattern = patterns.get(field)
        if not pattern:
            continue
        match = re.search(pattern, text, re.IGNORECASE)
        if match:
            fields[field] = match.group(1).strip()
    return fields
