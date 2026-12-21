FROM golang:1.24.0-alpine AS build

WORKDIR /src
COPY go.mod go.sum ./
COPY cmd/ ./cmd/
COPY internal/ ./internal/
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -o /out/knowverse-web ./cmd/knowverse-web && \
    CGO_ENABLED=0 GOOS=linux go build -trimpath -o /out/knowverse-gateway ./cmd/knowverse-gateway && \
    CGO_ENABLED=0 GOOS=linux go build -trimpath -o /out/knowverse-edge ./cmd/knowverse-edge

FROM gcr.io/distroless/static-debian12:nonroot AS knowverse-gateway

COPY --from=build /out/knowverse-gateway /knowverse-gateway
EXPOSE 8080
USER 65532:65532
ENTRYPOINT ["/knowverse-gateway"]

FROM gcr.io/distroless/static-debian12:nonroot AS knowverse-edge

COPY --from=build /out/knowverse-edge /knowverse-edge
EXPOSE 8443
USER 65532:65532
ENTRYPOINT ["/knowverse-edge"]

FROM gcr.io/distroless/static-debian12:nonroot AS knowverse-web

COPY --from=build /out/knowverse-web /knowverse-web
COPY configs/logging.container.json /configs/logging.json

ENV KNOWVERSE_LOG_CONFIG=/configs/logging.json
EXPOSE 8093
USER 65532:65532
ENTRYPOINT ["/knowverse-web"]
