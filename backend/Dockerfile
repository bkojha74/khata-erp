# syntax=docker/dockerfile:1.7
ARG GO_VERSION=1.24
ARG SERVICE=gateway-bff

FROM golang:${GO_VERSION}-alpine AS builder
WORKDIR /src

# Copy workspace & module files first for efficient Docker layer caching
COPY go.work ./
COPY pkg/go.mod ./pkg/
COPY services/gateway-bff/go.mod ./services/gateway-bff/
COPY services/tenant-service/go.mod ./services/tenant-service/
COPY services/iam-service/go.mod ./services/iam-service/
COPY services/inventory-service/go.mod ./services/inventory-service/
COPY services/sales-service/go.mod ./services/sales-service/
COPY services/khatabook-service/go.mod ./services/khatabook-service/
COPY services/reporting-service/go.mod ./services/reporting-service/
COPY services/audit-service/go.mod ./services/audit-service/

COPY pkg ./pkg
COPY services ./services

ARG SERVICE
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -trimpath -ldflags="-s -w" -o /out/app ./services/${SERVICE}/cmd/server

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=builder /out/app /app
USER nonroot:nonroot
ENTRYPOINT ["/app"]
