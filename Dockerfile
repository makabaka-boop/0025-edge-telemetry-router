# syntax=docker/dockerfile:1

# Build stage: compiles for the target platform (linux/arm64 or linux/amd64).
FROM --platform=$BUILDPLATFORM golang:1.22-alpine AS build
ARG TARGETOS
ARG TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags="-s -w" -o /out/edgetelemetry ./cmd/edgetelemetry

# Runtime stage: minimal distroless-like base with scratch static binary.
FROM scratch
COPY --from=build /out/edgetelemetry /edgetelemetry
# Created at runtime by the service when TELEMETRY_DB_PATH is not a volume.
WORKDIR /app
EXPOSE 8080
ENTRYPOINT ["/edgetelemetry"]
