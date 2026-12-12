#!/usr/bin/env bash
set -euo pipefail

BASE_URL="${BASE_URL:-http://127.0.0.1:8080}"
WEBHOOK_VERIFY_TOKEN="${WHATSAPP_WEBHOOK_VERIFY_TOKEN:-change-this-webhook-verify-token}"
WEBHOOK_APP_SECRET="${WHATSAPP_APP_SECRET:-change-this-meta-app-secret}"

SUFFIX="$(date +%s)"
PHONE_NUM_ID="phone-e2e-${SUFFIX}"

json_get() {
  python3 -c "import sys,json; d=json.load(sys.stdin); print(eval('d' + sys.argv[1]))" "$1"
}

assert_status() {
  local got="$1" expected="$2" label="$3" body="$4"
  if [[ "$got" != "$expected" ]]; then
    echo "FAIL [$label]: expected HTTP $expected, got $got"
    echo "Body: $body"
    exit 1
  fi
  echo "PASS [$label]: HTTP $got"
}

req() {
  local method="$1" url="$2" token="$3" data="${4:-}"
  local tmp
  tmp="$(mktemp)"
  local code
  if [[ -n "$data" ]]; then
    if [[ -n "$token" ]]; then
      code=$(curl -sS -o "$tmp" -w '%{http_code}' -X "$method" "$url" \
        -H "Authorization: Bearer $token" \
        -H "Content-Type: application/json" \
        -d "$data")
    else
      code=$(curl -sS -o "$tmp" -w '%{http_code}' -X "$method" "$url" \
        -H "Content-Type: application/json" \
        -d "$data")
    fi
  else
    if [[ -n "$token" ]]; then
      code=$(curl -sS -o "$tmp" -w '%{http_code}' -X "$method" "$url" \
        -H "Authorization: Bearer $token")
    else
      code=$(curl -sS -o "$tmp" -w '%{http_code}' -X "$method" "$url")
    fi
  fi
  BODY="$(cat "$tmp")"
  HTTP_CODE="$code"
  rm -f "$tmp"
}

echo "=== Multi-Tenant Salon SaaS Live E2E Smoke Test ==="

# 1. Health check
req GET "$BASE_URL/healthz" ""
assert_status "$HTTP_CODE" "200" "1. GET /healthz" "$BODY"

# 2. Register Tenant A and Tenant B
req POST "$BASE_URL/api/v1/auth/register-tenant" "" "{
  \"salon_name\": \"E2E Salon A\",
  \"slug\": \"e2e-salon-a-${SUFFIX}\",
  \"timezone\": \"Europe/Istanbul\",
  \"owner_full_name\": \"Ayşe Yönetici\",
  \"owner_email\": \"owner-a-${SUFFIX}@example.com\",
  \"password\": \"StrongPassword123!\"
}"
assert_status "$HTTP_CODE" "201" "2a. Register Tenant A" "$BODY"
TOKEN_A="$(printf '%s' "$BODY" | json_get '["access_token"]')"

req POST "$BASE_URL/api/v1/auth/register-tenant" "" "{
  \"salon_name\": \"E2E Salon B\",
  \"slug\": \"e2e-salon-b-${SUFFIX}\",
  \"timezone\": \"Europe/Istanbul\",
  \"owner_full_name\": \"Mehmet Yönetici\",
  \"owner_email\": \"owner-b-${SUFFIX}@example.com\",
  \"password\": \"StrongPassword123!\"
}"
assert_status "$HTTP_CODE" "201" "2b. Register Tenant B" "$BODY"
TOKEN_B="$(printf '%s' "$BODY" | json_get '["access_token"]')"

# 3. Configure encrypted WhatsApp Cloud API credentials for Tenant A
req PUT "$BASE_URL/api/v1/settings/whatsapp" "$TOKEN_A" "{
  \"waba_id\": \"waba-${SUFFIX}\",
  \"phone_number_id\": \"${PHONE_NUM_ID}\",
  \"access_token\": \"EAAG-super-secret-meta-token-${SUFFIX}\",
  \"is_verified\": true
}"
assert_status "$HTTP_CODE" "200" "3a. PUT /settings/whatsapp (AES-256-GCM)" "$BODY"

req GET "$BASE_URL/api/v1/settings/whatsapp" "$TOKEN_A"
assert_status "$HTTP_CODE" "200" "3b. GET /settings/whatsapp (no plaintext leak)" "$BODY"
if [[ "$BODY" == *"EAAG-super-secret"* ]]; then
  echo "FAIL: plaintext access_token leaked in GET /settings/whatsapp"
  exit 1
fi

# 4. Create service (45m duration + 15m buffer = 60m blocked window)
req POST "$BASE_URL/api/v1/services" "$TOKEN_A" '{
  "name": "Diode Lazer Tüm Vücut",
  "duration_min": 45,
  "buffer_min": 15,
  "price": 1500
}'
assert_status "$HTTP_CODE" "201" "4. Create Service (45m + 15m buffer)" "$BODY"
SERVICE_ID="$(printf '%s' "$BODY" | json_get '["id"]')"

# 5. Create resource (laser device)
req POST "$BASE_URL/api/v1/resources" "$TOKEN_A" '{
  "name": "Alexandrite Cihaz 1",
  "role": "device"
}'
assert_status "$HTTP_CODE" "201" "5. Create Resource (device)" "$BODY"
RESOURCE_ID="$(printf '%s' "$BODY" | json_get '["id"]')"

# 6. Create customer (E.164 phone + email opt-in)
req POST "$BASE_URL/api/v1/customers" "$TOKEN_A" '{
  "full_name": "Zeynep Kaya",
  "phone": "+905551234567",
  "email": "zeynep@example.com",
  "skin_type_notes": "Fitzpatrick Tip III - hassas cilt",
  "whatsapp_opt_in": true,
  "email_opt_in": true
}'
assert_status "$HTTP_CODE" "201" "6. Create Customer" "$BODY"
CUSTOMER_ID="$(printf '%s' "$BODY" | json_get '["id"]')"

# 7. Create 6-session package
req POST "$BASE_URL/api/v1/packages" "$TOKEN_A" "{
  \"customer_id\": \"${CUSTOMER_ID}\",
  \"service_id\": \"${SERVICE_ID}\",
  \"total_sessions\": 6
}"
assert_status "$HTTP_CODE" "201" "7. Create 6-Session Package" "$BODY"
PACKAGE_ID="$(printf '%s' "$BODY" | json_get '["id"]')"

# 8. Create Appointment #1 (26 hours from now)
START_1="$(python3 -c 'from datetime import datetime,timedelta,timezone; print((datetime.now(timezone.utc)+timedelta(hours=26)).replace(second=0,microsecond=0).isoformat().replace("+00:00","Z"))')"
START_OVERLAP="$(python3 -c 'from datetime import datetime,timedelta,timezone; print((datetime.now(timezone.utc)+timedelta(hours=26,minutes=50)).replace(second=0,microsecond=0).isoformat().replace("+00:00","Z"))')"
START_2="$(python3 -c 'from datetime import datetime,timedelta,timezone; print((datetime.now(timezone.utc)+timedelta(hours=30)).replace(second=0,microsecond=0).isoformat().replace("+00:00","Z"))')"

req POST "$BASE_URL/api/v1/appointments" "$TOKEN_A" "{
  \"customer_id\": \"${CUSTOMER_ID}\",
  \"service_id\": \"${SERVICE_ID}\",
  \"resource_id\": \"${RESOURCE_ID}\",
  \"package_id\": \"${PACKAGE_ID}\",
  \"start_at\": \"${START_1}\"
}"
assert_status "$HTTP_CODE" "201" "8. Book Appointment #1" "$BODY"
APT_1="$(printf '%s' "$BODY" | json_get '["id"]')"

# 9. Attempt overlapping booking inside 15m buffer window -> expect 409 Conflict
req POST "$BASE_URL/api/v1/appointments" "$TOKEN_A" "{
  \"customer_id\": \"${CUSTOMER_ID}\",
  \"service_id\": \"${SERVICE_ID}\",
  \"resource_id\": \"${RESOURCE_ID}\",
  \"start_at\": \"${START_OVERLAP}\"
}"
assert_status "$HTTP_CODE" "409" "9. Buffer Double-Booking Rejected (409)" "$BODY"

# 10. Multi-tenant RLS isolation: Tenant B attempts to read Tenant A's appointment -> expect 404
req GET "$BASE_URL/api/v1/appointments/${APT_1}" "$TOKEN_B"
assert_status "$HTTP_CODE" "404" "10. Cross-Tenant RLS Isolation (404)" "$BODY"

# 11. WhatsApp Webhook hub.challenge verification
CHALLENGE_RESP="$(curl -sS "${BASE_URL}/webhooks/whatsapp?hub.mode=subscribe&hub.verify_token=${WEBHOOK_VERIFY_TOKEN}&hub.challenge=meta_ok_999")"
if [[ "$CHALLENGE_RESP" != "meta_ok_999" ]]; then
  echo "FAIL [11. Webhook GET verify]: got '$CHALLENGE_RESP'"
  exit 1
fi
echo "PASS [11. Webhook GET hub.challenge]: echoed meta_ok_999"

# Helper to send signed WhatsApp webhook payload
send_wa_webhook() {
  local payload="$1"
  local secret="$2"
  local sig
  sig="$(python3 -c 'import hmac,hashlib,sys; print("sha256=" + hmac.new(sys.argv[1].encode(), sys.argv[2].encode(), hashlib.sha256).hexdigest())' "$secret" "$payload")"
  local tmp
  tmp="$(mktemp)"
  HTTP_CODE=$(curl -sS -o "$tmp" -w '%{http_code}' -X POST "$BASE_URL/webhooks/whatsapp" \
    -H "Content-Type: application/json" \
    -H "X-Hub-Signature-256: $sig" \
    -d "$payload")
  BODY="$(cat "$tmp")"
  rm -f "$tmp"
}

CONFIRM_PAYLOAD="{\"object\":\"whatsapp_business_account\",\"entry\":[{\"id\":\"waba\",\"changes\":[{\"field\":\"messages\",\"value\":{\"messaging_product\":\"whatsapp\",\"metadata\":{\"phone_number_id\":\"${PHONE_NUM_ID}\"},\"messages\":[{\"from\":\"905551234567\",\"id\":\"wamid.in1\",\"type\":\"button\",\"button\":{\"payload\":\"CONFIRM_APT:${APT_1}\",\"text\":\"Geliyorum\"}}]}}]}]}"

# 12a. Reject invalid HMAC signature
send_wa_webhook "$CONFIRM_PAYLOAD" "wrong-secret"
assert_status "$HTTP_CODE" "401" "12a. Webhook Invalid HMAC Rejected (401)" "$BODY"

# 12b. Accept valid HMAC signature -> auto-confirm appointment
send_wa_webhook "$CONFIRM_PAYLOAD" "$WEBHOOK_APP_SECRET"
assert_status "$HTTP_CODE" "200" "12b. Webhook Valid HMAC CONFIRM_APT" "$BODY"

req GET "$BASE_URL/api/v1/appointments/${APT_1}" "$TOKEN_A"
APT_STATUS="$(printf '%s' "$BODY" | json_get '["status"]')"
if [[ "$APT_STATUS" != "confirmed" ]]; then
  echo "FAIL [12c. Appointment auto-confirmed]: expected confirmed, got $APT_STATUS"
  exit 1
fi
echo "PASS [12c. Appointment #1 status]: pending -> confirmed via WhatsApp button"

# 13. Complete Appointment #1 -> verify atomic package session deduction (6 -> 5)
req PATCH "$BASE_URL/api/v1/appointments/${APT_1}/status" "$TOKEN_A" '{"status":"completed"}'
assert_status "$HTTP_CODE" "200" "13a. Mark Appointment #1 Completed" "$BODY"

req GET "$BASE_URL/api/v1/packages?customer_id=${CUSTOMER_ID}" "$TOKEN_A"
REMAINING="$(printf '%s' "$BODY" | json_get '["items"][0]["remaining_sessions"]')"
if [[ "$REMAINING" != "5" ]]; then
  echo "FAIL [13b. Package deduction]: expected 5 remaining_sessions, got $REMAINING"
  exit 1
fi
echo "PASS [13b. Atomic Package Session Deduction]: 6 -> 5"

req GET "$BASE_URL/api/v1/customers" "$TOKEN_A"
CUST_TOTAL="$(printf '%s' "$BODY" | json_get '["items"][0]["total_sessions"]')"
CUST_REM="$(printf '%s' "$BODY" | json_get '["items"][0]["remaining_sessions"]')"
CUST_DONE="$(printf '%s' "$BODY" | json_get '["items"][0]["completed_sessions"]')"
if [[ "$CUST_TOTAL" != "6" || "$CUST_REM" != "5" || "$CUST_DONE" != "1" ]]; then
  echo "FAIL [13c. Customer session summary]: expected total=6 rem=5 done=1, got total=$CUST_TOTAL rem=$CUST_REM done=$CUST_DONE"
  exit 1
fi
echo "PASS [13c. Customer List Session Summary]: remaining=$CUST_REM / total=$CUST_TOTAL (completed=$CUST_DONE)"

req GET "$BASE_URL/api/v1/appointments/${APT_1}/slip" "$TOKEN_A"
assert_status "$HTTP_CODE" "200" "13d. GET /appointments/{id}/slip (printable receipt)" "$BODY"

# 14. Book Appointment #2 and cancel via WhatsApp CANCEL_APT button
req POST "$BASE_URL/api/v1/appointments" "$TOKEN_A" "{
  \"customer_id\": \"${CUSTOMER_ID}\",
  \"service_id\": \"${SERVICE_ID}\",
  \"resource_id\": \"${RESOURCE_ID}\",
  \"start_at\": \"${START_2}\"
}"
assert_status "$HTTP_CODE" "201" "14a. Book Appointment #2" "$BODY"
APT_2="$(printf '%s' "$BODY" | json_get '["id"]')"

CANCEL_PAYLOAD="{\"object\":\"whatsapp_business_account\",\"entry\":[{\"id\":\"waba\",\"changes\":[{\"field\":\"messages\",\"value\":{\"messaging_product\":\"whatsapp\",\"metadata\":{\"phone_number_id\":\"${PHONE_NUM_ID}\"},\"messages\":[{\"from\":\"905551234567\",\"id\":\"wamid.in2\",\"type\":\"button\",\"button\":{\"payload\":\"CANCEL_APT:${APT_2}\",\"text\":\"İptal Et\"}}]}}]}]}"
send_wa_webhook "$CANCEL_PAYLOAD" "$WEBHOOK_APP_SECRET"
assert_status "$HTTP_CODE" "200" "14b. Webhook Valid HMAC CANCEL_APT" "$BODY"

req GET "$BASE_URL/api/v1/appointments/${APT_2}" "$TOKEN_A"
APT2_STATUS="$(printf '%s' "$BODY" | json_get '["status"]')"
if [[ "$APT2_STATUS" != "cancelled" ]]; then
  echo "FAIL [14c. Appointment auto-cancelled]: expected cancelled, got $APT2_STATUS"
  exit 1
fi
echo "PASS [14c. Appointment #2 status]: pending -> cancelled via WhatsApp button"

# 15. Working hours + Availability slot calculator + Revenue report + Docs + Frontend
req GET "$BASE_URL/api/v1/settings/working-hours" "$TOKEN_A"
assert_status "$HTTP_CODE" "200" "15a. GET /settings/working-hours" "$BODY"

AVAIL_DATE="$(python3 -c 'from datetime import datetime,timedelta,timezone; d=datetime.now(timezone.utc)+timedelta(days=2); d=d+timedelta(days=1) if d.weekday()==6 else d; print(d.strftime("%Y-%m-%d"))')"
req GET "$BASE_URL/api/v1/availability?service_id=${SERVICE_ID}&date=${AVAIL_DATE}" "$TOKEN_A"
assert_status "$HTTP_CODE" "200" "15b. GET /availability (slot calculator)" "$BODY"

REPORT_FROM="$(python3 -c 'from datetime import datetime,timedelta,timezone; print((datetime.now(timezone.utc)-timedelta(days=1)).strftime("%Y-%m-%d"))')"
REPORT_TO="$(python3 -c 'from datetime import datetime,timedelta,timezone; print((datetime.now(timezone.utc)+timedelta(days=5)).strftime("%Y-%m-%d"))')"
req GET "$BASE_URL/api/v1/reports/summary?from=${REPORT_FROM}&to=${REPORT_TO}" "$TOKEN_A"
assert_status "$HTTP_CODE" "200" "15c. GET /reports/summary (revenue & ops)" "$BODY"
COMPLETED_REV="$(printf '%s' "$BODY" | json_get '["completed_revenue"]')"
if [[ "$COMPLETED_REV" == "0" || "$COMPLETED_REV" == "0.0" ]]; then
  echo "FAIL [15d. Report completed_revenue]: expected > 0, got $COMPLETED_REV"
  exit 1
fi
echo "PASS [15d. Report completed_revenue]: ${COMPLETED_REV} TRY"

req GET "$BASE_URL/openapi.yaml" ""
assert_status "$HTTP_CODE" "200" "15e. GET /openapi.yaml" "$BODY"

req GET "$BASE_URL/docs" ""
assert_status "$HTTP_CODE" "200" "15f. GET /docs (Swagger UI)" "$BODY"

req GET "$BASE_URL/" ""
assert_status "$HTTP_CODE" "200" "15g. GET / (Embedded Web Panel)" "$BODY"

echo "=== ALL E2E CHECKS PASSED ==="
