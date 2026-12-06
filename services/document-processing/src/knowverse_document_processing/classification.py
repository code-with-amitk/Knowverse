"""Document classification and housing-society domain packs."""

from __future__ import annotations

import re
from typing import Any

from .adapters import OllamaModelAdapter


HOUSING_TYPES = (
    "invoice",
    "meeting_minutes",
    "financial",
    "vendor",
    "resident",
    "maintenance",
    "legal",
    "report",
    "general",
)

KEYWORDS = {
    "invoice": ("invoice", "gst", "bill", "tax", "amount due"),
    "meeting_minutes": ("meeting minutes", "agenda", "minutes of meeting", "resolution"),
    "financial": ("balance sheet", "profit and loss", "ledger", "budget", "receipt"),
    "vendor": ("vendor", "quotation", "contractor", "purchase order"),
    "resident": ("resident", "member", "flat", "apartment", "occupant"),
    "maintenance": ("maintenance", "repair", "work order", "common area"),
    "legal": ("agreement", "notice", "bylaws", "by-laws", "compliance"),
    "report": ("annual report", "audit report", "inspection report", "summary"),
}


class DocumentClassifier:
    def __init__(
        self,
        model_adapter: OllamaModelAdapter | None = None,
        use_model: bool = False,
        domain_pack: str = "general",
    ) -> None:
        self.model_adapter = model_adapter
        self.use_model = use_model
        self.domain_pack = domain_pack

    def classify(self, text: str, metadata: dict[str, Any] | None = None) -> dict[str, Any]:
        if self.use_model:
            adapter = self.model_adapter or OllamaModelAdapter()
            try:
                category = adapter.classify(text)
                if category in HOUSING_TYPES:
                    return {"document_type": category, "confidence": 0.8, "method": "ollama"}
            except RuntimeError:
                pass
        return classify_document(text, domain_pack=self.domain_pack)


def classify_document(text: str, domain_pack: str = "general") -> dict[str, Any]:
    """Deterministic keyword classification with a general fallback."""

    normalized = re.sub(r"\s+", " ", text).lower()
    matches: list[tuple[int, str]] = []
    for category, terms in KEYWORDS.items():
        score = sum(normalized.count(term) for term in terms)
        if score:
            matches.append((score, category))
    if matches:
        matches.sort(reverse=True)
        score, category = matches[0]
        confidence = min(0.95, 0.5 + 0.1 * score)
        return {
            "document_type": category,
            "confidence": confidence,
            "method": "heuristic",
            "domain_pack": domain_pack,
        }
    return {
        "document_type": "general",
        "confidence": 0.5,
        "method": "heuristic",
        "domain_pack": domain_pack,
    }
