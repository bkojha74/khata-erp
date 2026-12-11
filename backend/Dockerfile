# syntax=docker/dockerfile:1.7
ARG GO_VERSION=1.27.5
ARG SERVICE=gateway-bff

FROM golang:${GO_VERSION}-alpine AS builder
WORKDIR /src

# Copy workspace & module files first for efficient Docker layer caching
COPY go.work* ./
COPY pkg/go.mod pkg/go.sum* ./pkg/
COPY services/gateway-bff/go.mod services/gateway-bff/go.sum* ./services/gateway-bff/
COPY services/tenant-service/go.mod services/tenant-service/go.sum* ./services/tenant-service/
COPY services/iam-service/go.mod services/iam-service/go.sum* ./services/iam-service/
COPY services/inventory-service/go.mod services/inventory-service/go.sum* ./services/inventory-service/
COPY services/sales-service/go.mod services/sales-service/go.sum* ./services/sales-service/
COPY services/khatabook-service/go.mod services/khatabook-service/go.sum* ./services/khatabook-service/
COPY services/reporting-service/go.mod services/reporting-service/go.sum* ./services/reporting-service/
COPY services/audit-service/go.mod services/audit-service/go.sum* ./services/audit-service/
COPY tests/go.mod tests/go.sum* ./tests/

COPY pkg ./pkg
COPY services ./services
COPY tests ./tests

ARG SERVICE
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -trimpath -ldflags="-s -w" -o /out/app ./services/${SERVICE}/cmd/server

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=builder /out/app /app
USER nonroot:nonroot
ENTRYPOINT ["/app"]
