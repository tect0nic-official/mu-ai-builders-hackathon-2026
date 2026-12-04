# Build context: repo root
FROM golang:alpine AS build
WORKDIR /src/services/core
COPY services/core/go.mod services/core/go.sum ./
RUN go mod download
COPY services/core ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/ ./cmd/api ./cmd/worker ./cmd/seed

FROM gcr.io/distroless/static:nonroot
COPY --from=build /out/api /out/worker /out/seed /
COPY --from=build /src/services/core/config /config
COPY fixtures/corrected /fixtures
# Code resolves FIXTURES_DIR/../{advanced,agentic,llm-recordings} (scenarios I-R, fault replay, offline AI replay)
COPY fixtures/advanced /advanced
COPY fixtures/agentic /agentic
COPY fixtures/llm-recordings /llm-recordings
ENV CONFIG_DIR=/config FIXTURES_DIR=/fixtures
USER nonroot:nonroot
EXPOSE 8080
# The worker image reuses this one: command ["/worker"].
ENTRYPOINT ["/api"]
