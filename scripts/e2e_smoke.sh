#!/usr/bin/env bash
set -euo pipefail

GATEWAY_URL="${GATEWAY_URL:-http://localhost:8080}"
JWT_SECRET="${JWT_SECRET:-dev-only-replace-with-gcp-secret-manager}"
RUN_ID="$(date +%s)-$$"

sign_jwt() {
  local payload_json="$1"
  python3 - "$JWT_SECRET" "$payload_json" <<'PY'
import base64, hashlib, hmac, sys
secret, payload = sys.argv[1].encode(), sys.argv[2].encode()
b64 = lambda b: base64.urlsafe_b64encode(b).rstrip(b'=').decode()
msg = f"{b64(b'{\"alg\":\"HS256\",\"typ\":\"JWT\"}')}.{b64(payload)}".encode()
sig = hmac.new(secret, msg, hashlib.sha256).digest()
print(f"{msg.decode()}.{b64(sig)}")
PY
}

echo "==> 1. Checking gateway health at ${GATEWAY_URL}/healthz"
for i in $(seq 1 20); do
  if curl -fsS "${GATEWAY_URL}/healthz" >/dev/null 2>&1; then
    break
  fi
  echo "Waiting for gateway (${i}/20)..."
  sleep 2
done
curl -fsS "${GATEWAY_URL}/healthz" | grep -q '"status":"ok"'

echo "==> 2. Verifying security & rate-limit headers"
HEADERS="$(curl -fsSI "${GATEWAY_URL}/healthz")"
echo "${HEADERS}" | grep -qi "X-Content-Type-Options: nosniff"
echo "${HEADERS}" | grep -qi "X-Frame-Options: DENY"

echo "==> 3. Registering unique user for E2E run ${RUN_ID}"
USER_RESP="$(curl -fsS -X POST "${GATEWAY_URL}/api/v1/auth/register" \
  -H "Content-Type: application/json" \
  -d "{\"email\":\"e2e-${RUN_ID}@khata.in\",\"phone\":\"99${RUN_ID: -8}\",\"password\":\"StrongPass#1\"}")"
USER_ID="$(python3 -c 'import json,sys; print(json.loads(sys.stdin.read())["user_id"])' <<< "${USER_RESP}")"

EXP_TS=$(( $(date +%s) + 600 ))
SM_JWT="$(sign_jwt "{\"sub\":\"sm_ci\",\"tid\":\"platform\",\"prole\":\"SOFTWARE_MANAGER\",\"role\":\"SOFTWARE_MANAGER\",\"perms\":[\"*\"],\"iat\":1,\"exp\":${EXP_TS}}")"

echo "==> 4. Onboarding tenant workspace via Gateway"
TEN_RESP="$(curl -fsS -X POST "${GATEWAY_URL}/api/v1/platform/tenants" \
  -H "Authorization: Bearer ${SM_JWT}" \
  -H "Content-Type: application/json" \
  -d "{\"company_name\":\"E2E Traders ${RUN_ID}\",\"state_code\":\"27\",\"gstin\":\"27ABCDE1234F1Z5\"}")"
TENANT_ID="$(python3 -c 'import json,sys; print(json.loads(sys.stdin.read())["tenant_id"])' <<< "${TEN_RESP}")"
TENANT_CODE="$(python3 -c 'import json,sys; print(json.loads(sys.stdin.read())["tenant_code"])' <<< "${TEN_RESP}")"

ADMIN_JWT="$(sign_jwt "{\"sub\":\"bootstrap\",\"tid\":\"${TENANT_ID}\",\"tcode\":\"${TENANT_CODE}\",\"bid\":\"default\",\"role\":\"TENANT_ADMIN\",\"perms\":[\"*\"],\"iat\":1,\"exp\":${EXP_TS}}")"

echo "==> 5. Assigning TENANT_ADMIN membership via Gateway"
curl -fsS -X POST "${GATEWAY_URL}/api/v1/iam/members" \
  -H "Authorization: Bearer ${SM_JWT}" \
  -H "Content-Type: application/json" \
  -d "{\"tenant_id\":\"${TENANT_ID}\",\"tenant_code\":\"${TENANT_CODE}\",\"user_id\":\"${USER_ID}\",\"company_name\":\"E2E Traders ${RUN_ID}\",\"role_name\":\"TENANT_ADMIN\",\"branch_ids\":[\"*\"]}" >/dev/null

echo "==> 6. Logging in via Gateway"
LOGIN_RESP="$(curl -fsS -X POST "${GATEWAY_URL}/api/v1/auth/login" \
  -H "Content-Type: application/json" \
  -d "{\"identifier\":\"e2e-${RUN_ID}@khata.in\",\"password\":\"StrongPass#1\",\"tenant_code\":\"${TENANT_CODE}\",\"device_id\":\"ci-e2e\"}")"
TOKEN="$(python3 -c 'import json,sys; print(json.loads(sys.stdin.read())["access_token"])' <<< "${LOGIN_RESP}")"

echo "==> 7. Creating Inventory Item & Khatabook Customer"
ITEM_RESP="$(curl -fsS -X POST "${GATEWAY_URL}/api/v1/inventory/items" \
  -H "Authorization: Bearer ${TOKEN}" \
  -H "Content-Type: application/json" \
  -d "{\"sku\":\"RICE-${RUN_ID}\",\"name\":\"Basmati Rice 5kg\",\"hsn_code\":\"1006\",\"gst_rate_bps\":500,\"opening_stock_milli\":10000,\"opening_cost_paise\":38000,\"selling_price_paise\":50000}")"
ITEM_ID="$(python3 -c 'import json,sys; print(json.loads(sys.stdin.read())["item_id"])' <<< "${ITEM_RESP}")"

CUST_RESP="$(curl -fsS -X POST "${GATEWAY_URL}/api/v1/khatabook/customers" \
  -H "Authorization: Bearer ${TOKEN}" \
  -H "Content-Type: application/json" \
  -d "{\"name\":\"Ramesh Kirana\",\"phone\":\"98${RUN_ID: -8}\",\"state_code\":\"27\",\"credit_limit_paise\":200000}")"
CUSTOMER_ID="$(python3 -c 'import json,sys; print(json.loads(sys.stdin.read())["customer_id"])' <<< "${CUST_RESP}")"

echo "==> 8. Executing Cross-Service Split Sale Saga + Idempotent Replay"
SALE_PAYLOAD="{\"customer_id\":\"${CUSTOMER_ID}\",\"seller_state_code\":\"27\",\"lines\":[{\"item_id\":\"${ITEM_ID}\",\"qty_milli\":2000,\"unit_price_paise\":50000,\"gst_rate_bps\":500}],\"payments\":{\"cash_paise\":50000,\"digital_paise\":0,\"credit_to_khata_paise\":55000}}"
curl -fsS -X POST "${GATEWAY_URL}/api/v1/sales" \
  -H "Authorization: Bearer ${TOKEN}" \
  -H "Idempotency-Key: e2e-sale-${RUN_ID}" \
  -H "Content-Type: application/json" \
  -d "${SALE_PAYLOAD}" | grep -q '"grand_total_paise":105000'

REPLAY_HEADERS="$(curl -fsSi -X POST "${GATEWAY_URL}/api/v1/sales" \
  -H "Authorization: Bearer ${TOKEN}" \
  -H "Idempotency-Key: e2e-sale-${RUN_ID}" \
  -H "Content-Type: application/json" \
  -d "${SALE_PAYLOAD}")"
echo "${REPLAY_HEADERS}" | grep -qi "X-Idempotent-Replay: true"

echo "==> 9. Verifying Inventory Stock (8000) & Khata Balance (55000)"
curl -fsS "${GATEWAY_URL}/api/v1/inventory/items" -H "Authorization: Bearer ${TOKEN}" | grep -q '"current_stock_milli":8000'
curl -fsS "${GATEWAY_URL}/api/v1/khatabook/customers/${CUSTOMER_ID}/ledger" -H "Authorization: Bearer ${TOKEN}" | grep -q '"current_balance_paise":55000'

echo "==> 10. Closing EOD & Exporting CSV"
curl -fsS -X POST "${GATEWAY_URL}/api/v1/reports/eod/close" \
  -H "Authorization: Bearer ${TOKEN}" \
  -H "Content-Type: application/json" \
  -d "{\"business_date\":\"2026-12-02\",\"sales_summary\":{\"invoice_count\":1,\"gross_sales_paise\":105000,\"net_sales_paise\":105000,\"tax_collected_paise\":5000,\"cash_paise\":50000,\"credit_to_khata_paise\":55000},\"cogs_paise\":76000,\"inventory_snapshot\":[{\"item_id\":\"${ITEM_ID}\",\"sku\":\"RICE-${RUN_ID}\",\"name\":\"Basmati Rice 5kg\",\"opening_milli\":10000,\"sold_out_milli\":2000,\"closing_milli\":8000,\"closing_value_paise\":304000}]}" >/dev/null
curl -fsS "${GATEWAY_URL}/api/v1/reports/eod/export.csv?business_date=2026-12-02" -H "Authorization: Bearer ${TOKEN}" | grep -q "RICE-${RUN_ID}"

echo "ALL E2E CHECKS PASSED!"
