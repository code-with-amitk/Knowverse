FROM python:3.12.8-slim-bookworm

ENV PYTHONDONTWRITEBYTECODE=1 \
    PYTHONUNBUFFERED=1 \
    PYTHONPATH=/app/src

WORKDIR /app
COPY src/ /app/src/

RUN groupadd --system --gid 10001 knowverse \
    && useradd --system --uid 10001 --gid knowverse --home-dir /nonexistent knowverse

USER 10001:10001
ENTRYPOINT ["python", "-m", "knowverse_document_processing"]
CMD ["--help"]
