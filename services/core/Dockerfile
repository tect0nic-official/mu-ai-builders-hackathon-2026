# Build context: repo root
FROM golang:alpine AS build
WORKDIR /src/services/core
COPY services/core/go.mod services/core/go.sum ./
RUN go mod download
COPY services/core ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/core ./cmd/core

FROM gcr.io/distroless/static:nonroot
COPY --from=build /out/core /core
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/core"]
