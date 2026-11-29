# Build stage: compile a fully static binary.
FROM golang:1.26-alpine AS build

WORKDIR /src

# Cache module downloads separately from source changes.
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -trimpath -ldflags="-s -w" -o /out/hisab-bot ./cmd/hisab-bot

# Final stage: minimal distroless image running as a non-root user.
FROM gcr.io/distroless/static-debian12:nonroot

# CA certificates are required for HTTPS calls to api.telegram.org.
# distroless/static ships its own copy, but copy the build stage's bundle
# explicitly so the image never depends on that assumption.
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt

COPY --from=build /out/hisab-bot /hisab-bot

USER nonroot:nonroot

ENTRYPOINT ["/hisab-bot"]

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
    CMD ["/hisab-bot", "healthcheck"]
