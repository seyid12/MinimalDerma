package whatsapp

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestVerifySignature(t *testing.T) {
	secret := "meta-app-secret-xyz"
	body := []byte(`{"object":"whatsapp_business_account","entry":[]}`)

	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	validSig := "sha256=" + hex.EncodeToString(mac.Sum(nil))

	if !VerifySignature(secret, body, validSig) {
		t.Fatalf("expected valid signature to pass")
	}
	if VerifySignature(secret, append(body, ' '), validSig) {
		t.Fatalf("expected tampered body to fail")
	}
	if VerifySignature("wrong-secret", body, validSig) {
		t.Fatalf("expected wrong secret to fail")
	}
	if VerifySignature(secret, body, "invalid-header") {
		t.Fatalf("expected malformed header to fail")
	}
}

func TestParseButtonAction(t *testing.T) {
	id := uuid.New()

	action, gotID, ok := ParseButtonAction("CONFIRM_APT:" + id.String())
	if !ok || action != ActionConfirm || gotID != id {
		t.Fatalf("confirm parse failed: action=%s id=%s ok=%v", action, gotID, ok)
	}

	action, gotID, ok = ParseButtonAction("CANCEL_APT:" + id.String())
	if !ok || action != ActionCancel || gotID != id {
		t.Fatalf("cancel parse failed: action=%s id=%s ok=%v", action, gotID, ok)
	}

	if _, _, ok := ParseButtonAction("CONFIRM_APT:not-a-uuid"); ok {
		t.Fatalf("expected invalid uuid to fail")
	}
	if _, _, ok := ParseButtonAction("UNKNOWN:" + id.String()); ok {
		t.Fatalf("expected unknown prefix to fail")
	}
}

func TestClient_SendAppointmentReminder(t *testing.T) {
	aptID := uuid.New()
	var capturedAuth string
	var capturedBody templateMessageRequest

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedAuth = r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &capturedBody)

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"messaging_product": "whatsapp",
			"contacts": [{"input": "905551112233", "wa_id": "905551112233"}],
			"messages": [{"id": "wamid.HBgMOTA1NTUxMTEyMjMzFQIAERgSNjM1"}]
		}`))
	}))
	defer srv.Close()

	client := NewClient(srv.URL, "v22.0", "appointment_reminder_tr", "tr", 5*time.Second)
	res, err := client.SendAppointmentReminder(context.Background(), ReminderParams{
		PhoneNumberID:  "10987654321",
		AccessToken:    "decrypted-token",
		RecipientPhone: "+905551112233",
		AppointmentID:  aptID,
		CustomerName:   "Ayşe Yılmaz",
		SalonName:      "Lumina Estetik",
		ServiceName:    "Diode Lazer",
		AppointmentAt:  "07.12.2026 14:00",
	})
	if err != nil {
		t.Fatalf("SendAppointmentReminder: %v", err)
	}
	if capturedAuth != "Bearer decrypted-token" {
		t.Fatalf("unexpected auth header: %s", capturedAuth)
	}
	if capturedBody.To != "905551112233" {
		t.Fatalf("expected stripped '+' phone, got %s", capturedBody.To)
	}
	if len(capturedBody.Template.Components) != 3 {
		t.Fatalf("expected 3 template components (body + 2 buttons), got %d", len(capturedBody.Template.Components))
	}
	confirmPayload := capturedBody.Template.Components[1].Parameters[0].Payload
	cancelPayload := capturedBody.Template.Components[2].Parameters[0].Payload
	if confirmPayload != "CONFIRM_APT:"+aptID.String() {
		t.Fatalf("unexpected confirm payload: %s", confirmPayload)
	}
	if cancelPayload != "CANCEL_APT:"+aptID.String() {
		t.Fatalf("unexpected cancel payload: %s", cancelPayload)
	}
	if res.MessageID != "wamid.HBgMOTA1NTUxMTEyMjMzFQIAERgSNjM1" || res.WAID != "905551112233" {
		t.Fatalf("unexpected SendResult: %+v", res)
	}
}

func TestClient_NonRetryableMetaError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"message":"Recipient not on WhatsApp","code":131026}}`))
	}))
	defer srv.Close()

	client := NewClient(srv.URL, "v22.0", "appointment_reminder_tr", "tr", 5*time.Second)
	_, err := client.SendAppointmentReminder(context.Background(), ReminderParams{
		PhoneNumberID:  "10987654321",
		AccessToken:    "tok",
		RecipientPhone: "+905551112233",
		AppointmentID:  uuid.New(),
	})
	if err == nil {
		t.Fatalf("expected error")
	}
	apiErr, ok := err.(*APIError)
	if !ok {
		t.Fatalf("expected *APIError, got %T", err)
	}
	if !apiErr.IsNonRetryable() {
		t.Fatalf("expected 131026 to be marked non-retryable for immediate email fallback")
	}
}

func TestWebhookHandler_VerifyAndInvalidSignature(t *testing.T) {
	h := NewWebhookHandler(nil, nil, nil, "verify-tok-123", "app-secret-456", slog.New(slog.NewTextHandler(io.Discard, nil)))

	// Valid hub.challenge verification.
	req := httptest.NewRequest(http.MethodGet, "/webhooks/whatsapp?hub.mode=subscribe&hub.verify_token=verify-tok-123&hub.challenge=987654", nil)
	rec := httptest.NewRecorder()
	h.Verify(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "987654" {
		t.Fatalf("expected 200 with challenge '987654', got %d %q", rec.Code, rec.Body.String())
	}

	// Wrong verify token -> 403.
	req = httptest.NewRequest(http.MethodGet, "/webhooks/whatsapp?hub.mode=subscribe&hub.verify_token=wrong&hub.challenge=987654", nil)
	rec = httptest.NewRecorder()
	h.Verify(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d", rec.Code)
	}

	// POST with invalid HMAC -> 401.
	postReq := httptest.NewRequest(http.MethodPost, "/webhooks/whatsapp", strings.NewReader(`{}`))
	postReq.Header.Set("X-Hub-Signature-256", "sha256=deadbeef")
	rec = httptest.NewRecorder()
	h.Receive(rec, postReq)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for bad signature, got %d", rec.Code)
	}
}

func TestClaimWebhookEvent_GracefulWhenNilDBOrEmptyID(t *testing.T) {
	h := NewWebhookHandler(nil, nil, nil, "v", "s", slog.New(slog.NewTextHandler(io.Discard, nil)))
	ok, err := h.claimWebhookEvent(context.Background(), uuid.New(), "msg:wamid.12345")
	if err != nil || !ok {
		t.Fatalf("expected (true, nil) when db is nil, got (%v, %v)", ok, err)
	}
	ok, err = h.claimWebhookEvent(context.Background(), uuid.New(), "")
	if err != nil || !ok {
		t.Fatalf("expected (true, nil) when eventID is empty, got (%v, %v)", ok, err)
	}
}
