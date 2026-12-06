"""Provider adapter boundaries. Ollama is the default local model adapter."""

from __future__ import annotations

import json
from abc import ABC, abstractmethod
from typing import Any
from urllib.error import HTTPError, URLError
from urllib.request import Request, urlopen


class OCRAdapter(ABC):
    @abstractmethod
    def extract_text(self, image: bytes, metadata: dict[str, Any] | None = None) -> str:
        raise NotImplementedError


class VisionAdapter(ABC):
    @abstractmethod
    def describe(self, image: bytes, metadata: dict[str, Any] | None = None) -> str:
        raise NotImplementedError


class TranscriptionAdapter(ABC):
    @abstractmethod
    def transcribe(self, audio: bytes, metadata: dict[str, Any] | None = None) -> str:
        raise NotImplementedError


class KeyframeAdapter(ABC):
    @abstractmethod
    def extract_keyframes(
        self, video: bytes, metadata: dict[str, Any] | None = None
    ) -> list[dict[str, Any]]:
        raise NotImplementedError


class OllamaModelAdapter:
    """Small, local Ollama HTTP adapter (no customer content leaves the host)."""

    def __init__(
        self,
        base_url: str = "http://127.0.0.1:11434",
        model: str = "llama3.2",
        timeout: float = 30.0,
    ) -> None:
        self.base_url = base_url.rstrip("/")
        self.model = model
        self.timeout = timeout

    def generate(self, prompt: str, system: str | None = None) -> str:
        payload: dict[str, Any] = {
            "model": self.model,
            "prompt": prompt,
            "stream": False,
        }
        if system:
            payload["system"] = system
        request = Request(
            f"{self.base_url}/api/generate",
            data=json.dumps(payload).encode("utf-8"),
            headers={"Content-Type": "application/json"},
            method="POST",
        )
        try:
            with urlopen(request, timeout=self.timeout) as response:
                body = json.loads(response.read().decode("utf-8"))
            return str(body.get("response", ""))
        except (HTTPError, URLError, TimeoutError, OSError) as exc:
            raise RuntimeError(f"Ollama is unavailable: {exc}") from exc

    def classify(self, text: str) -> str:
        prompt = (
            "Classify this document into one of: invoice, meeting_minutes, financial, "
            "vendor, resident, maintenance, legal, report, general. Respond with only "
            f"the category.\n\n{text[:12000]}"
        )
        return self.generate(prompt).strip().lower().replace(" ", "_")
