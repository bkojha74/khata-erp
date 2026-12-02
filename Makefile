.PHONY: test-backend vet-backend build-backend

SERVICES := gateway-bff tenant-service iam-service inventory-service sales-service khatabook-service reporting-service audit-service

test-backend:
	cd backend && go test -v ./pkg/... ./services/gateway-bff/... ./services/tenant-service/... ./services/iam-service/... ./services/inventory-service/... ./services/sales-service/... ./services/khatabook-service/... ./services/reporting-service/... ./services/audit-service/... ./tests/...

vet-backend:
	cd backend && go vet ./pkg/... ./services/gateway-bff/... ./services/tenant-service/... ./services/iam-service/... ./services/inventory-service/... ./services/sales-service/... ./services/khatabook-service/... ./services/reporting-service/... ./services/audit-service/... ./tests/...

build-backend:
	@mkdir -p backend/bin
	@for s in $(SERVICES); do (cd backend && go build -o bin/$$s ./services/$$s/cmd/server); done
