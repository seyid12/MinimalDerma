package whatsapp

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"salon-saas/internal/appointment"
	"salon-saas/internal/database"
	"salon-saas/internal/httpx"
)

// EmailFallbackEnqueuer triggers an email reminder job when a WhatsApp delivery fails.
type EmailFallbackEnqueuer interface {
	EnqueueEmailFallback(ctx context.Context, tenantID, appointmentID uuid.UUID, reminderKind, reason string) error
}

// ActionType represents a recognized customer quick-reply button action.
type ActionType string

const (
	ActionConfirm ActionType = "confirm"
	ActionCancel  ActionType = "cancel"
)

// VerifySignature validates Meta's `X-Hub-Signature-256` header (`sha256=<hex>`)
// using constant-time HMAC-SHA256 comparison.
func VerifySignature(appSecret string, body []byte, signatureHeader string) bool {
	if appSecret == "" || !strings.HasPrefix(signatureHeader, "sha256=") {
		return false
	}
	providedHex := strings.TrimPrefix(signatureHeader, "sha256=")
	providedMAC, err := hex.DecodeString(providedHex)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(appSecret))
	_, _ = mac.Write(body)
	expectedMAC := mac.Sum(nil)
	return hmac.Equal(providedMAC, expectedMAC)
}

// ParseButtonAction extracts action type and appointment UUID from quick-reply payloads
// `CONFIRM_APT:<appointment_id>` or `CANCEL_APT:<appointment_id>`.
func ParseButtonAction(payload string) (ActionType, uuid.UUID, bool) {
	payload = strings.TrimSpace(payload)
	switch {
	case strings.HasPrefix(payload, ActionPrefixConfirm):
		idStr := strings.TrimPrefix(payload, ActionPrefixConfirm)
		id, err := uuid.Parse(idStr)
		if err != nil {
			return "", uuid.Nil, false
		}
		return ActionConfirm, id, true
	case strings.HasPrefix(payload, ActionPrefixCancel):
		idStr := strings.TrimPrefix(payload, ActionPrefixCancel)
		id, err := uuid.Parse(idStr)
		if err != nil {
			return "", uuid.Nil, false
		}
		return ActionCancel, id, true
	default:
		return "", uuid.Nil, false
	}
}

// WebhookPayload models Meta WhatsApp Business Cloud API webhook events.
type WebhookPayload struct {
	Object string `json:"object"`
	Entry  []struct {
		ID      string `json:"id"`
		Changes []struct {
			Field string `json:"field"`
			Value struct {
				MessagingProduct string `json:"messaging_product"`
				Metadata         struct {
					DisplayPhoneNumber string `json:"display_phone_number"`
					PhoneNumberID      string `json:"phone_number_id"`
				} `json:"metadata"`
				Messages []WebhookMessage `json:"messages"`
				Statuses []WebhookStatus  `json:"statuses"`
			} `json:"value"`
		} `json:"changes"`
	} `json:"entry"`
}

// WebhookMessage captures incoming interactive / quick-reply button clicks from customers.
type WebhookMessage struct {
	From   string `json:"from"`
	ID     string `json:"id"`
	Type   string `json:"type"`
	Button *struct {
		Payload string `json:"payload"`
		Text    string `json:"text"`
	} `json:"button,omitempty"`
	Interactive *struct {
		Type        string `json:"type"`
		ButtonReply *struct {
			ID    string `json:"id"`
			Title string `json:"title"`
		} `json:"button_reply,omitempty"`
	} `json:"interactive,omitempty"`
}

// ExtractButtonPayload returns the quick-reply or interactive button payload string.
func (m WebhookMessage) ExtractButtonPayload() string {
	if m.Button != nil && m.Button.Payload != "" {
		return m.Button.Payload
	}
	if m.Interactive != nil && m.Interactive.ButtonReply != nil {
		return m.Interactive.ButtonReply.ID
	}
	return ""
}

// WebhookStatus captures asynchronous message delivery/read/failed events from Meta.
type WebhookStatus struct {
	ID          string `json:"id"` // wamid
	Status      string `json:"status"`
	Timestamp   string `json:"timestamp"`
	RecipientID string `json:"recipient_id"`
	Errors      []struct {
		Code    int    `json:"code"`
		Title   string `json:"title"`
		Message string `json:"message"`
	} `json:"errors,omitempty"`
}

// WebhookHandler handles Meta webhook challenge verification and inbound events.
type WebhookHandler struct {
	db             *database.DB
	appointmentSvc *appointment.Service
	emailFallback  EmailFallbackEnqueuer
	verifyToken    string
	appSecret      string
	logger         *slog.Logger
}

// NewWebhookHandler creates a WhatsApp webhook HTTP handler.
func NewWebhookHandler(
	db *database.DB,
	appointmentSvc *appointment.Service,
	emailFallback EmailFallbackEnqueuer,
	verifyToken string,
	appSecret string,
	logger *slog.Logger,
) *WebhookHandler {
	return &WebhookHandler{
		db:             db,
		appointmentSvc: appointmentSvc,
		emailFallback:  emailFallback,
		verifyToken:    verifyToken,
		appSecret:      appSecret,
		logger:         logger,
	}
}

// Verify handles GET /webhooks/whatsapp for Meta hub.challenge verification.
func (h *WebhookHandler) Verify(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	mode := q.Get("hub.mode")
	token := q.Get("hub.verify_token")
	challenge := q.Get("hub.challenge")

	if mode == "subscribe" &&
		h.verifyToken != "" &&
		subtle.ConstantTimeCompare([]byte(token), []byte(h.verifyToken)) == 1 {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(challenge))
		return
	}

	httpx.WriteError(w, http.StatusForbidden, "webhook_verification_failed", "invalid hub.verify_token or hub.mode")
}

// Receive handles POST /webhooks/whatsapp with HMAC-SHA256 verification,
// multi-tenant phone_number_id routing, two-way confirm/cancel button handling,
// and delivery status updates with automatic email fallback on failures.
func (h *WebhookHandler) Receive(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "read_error", "failed to read request body")
		return
	}

	sig := r.Header.Get("X-Hub-Signature-256")
	if !VerifySignature(h.appSecret, body, sig) {
		h.logger.Warn("whatsapp webhook invalid hmac signature")
		httpx.WriteError(w, http.StatusUnauthorized, "invalid_signature", "X-Hub-Signature-256 verification failed")
		return
	}

	var payload WebhookPayload
	if err := json.Unmarshal(body, &payload); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", "malformed webhook payload")
		return
	}

	ctx := r.Context()
	for _, entry := range payload.Entry {
		for _, change := range entry.Changes {
			phoneNumberID := strings.TrimSpace(change.Value.Metadata.PhoneNumberID)
			if phoneNumberID == "" {
				continue
			}

			tenantID, err := h.resolveTenantByPhoneNumberID(ctx, phoneNumberID)
			if err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					h.logger.Warn("whatsapp webhook unknown phone_number_id", "phone_number_id", phoneNumberID)
					continue
				}
				h.logger.Error("resolve tenant for whatsapp webhook failed", "phone_number_id", phoneNumberID, "error", err)
				continue
			}

			for _, msg := range change.Value.Messages {
				h.processInboundMessage(ctx, tenantID, msg)
			}
			for _, st := range change.Value.Statuses {
				h.processStatusUpdate(ctx, tenantID, st)
			}
		}
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *WebhookHandler) resolveTenantByPhoneNumberID(ctx context.Context, phoneNumberID string) (uuid.UUID, error) {
	var tenantID *uuid.UUID
	err := h.db.Pool.QueryRow(ctx, `SELECT sys_resolve_tenant_by_phone_id($1)`, phoneNumberID).Scan(&tenantID)
	if err != nil {
		return uuid.Nil, err
	}
	if tenantID == nil {
		return uuid.Nil, pgx.ErrNoRows
	}
	return *tenantID, nil
}

func (h *WebhookHandler) claimWebhookEvent(ctx context.Context, tenantID uuid.UUID, eventID string) (bool, error) {
	eventID = strings.TrimSpace(eventID)
	if eventID == "" || h.db == nil {
		return true, nil
	}
	var claimed bool
	err := h.db.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			INSERT INTO webhook_processed_events (tenant_id, event_id)
			VALUES ($1, $2)
			ON CONFLICT (tenant_id, event_id) DO NOTHING
		`, tenantID, eventID)
		if err != nil {
			return err
		}
		claimed = tag.RowsAffected() == 1
		return nil
	})
	return claimed, err
}

func (h *WebhookHandler) processInboundMessage(ctx context.Context, tenantID uuid.UUID, msg WebhookMessage) {
	rawPayload := msg.ExtractButtonPayload()
	if rawPayload == "" {
		return
	}

	if msg.ID != "" {
		claimed, err := h.claimWebhookEvent(ctx, tenantID, "msg:"+msg.ID)
		if err != nil {
			h.logger.Error("whatsapp webhook dedup check failed", "tenant_id", tenantID, "wamid", msg.ID, "error", err)
			return
		}
		if !claimed {
			h.logger.Info("whatsapp webhook duplicate inbound message ignored", "tenant_id", tenantID, "wamid", msg.ID)
			return
		}
	}

	action, aptID, ok := ParseButtonAction(rawPayload)
	if !ok {
		h.logger.Debug("ignoring unrecognized whatsapp button payload", "tenant_id", tenantID, "payload", rawPayload)
		return
	}

	targetStatus := appointment.StatusConfirmed
	if action == ActionCancel {
		targetStatus = appointment.StatusCancelled
	}

	updated, err := h.appointmentSvc.HandleWhatsAppAction(ctx, tenantID, aptID, msg.From, targetStatus)
	if err != nil {
		h.logger.Warn("whatsapp appointment action failed",
			"tenant_id", tenantID,
			"appointment_id", aptID,
			"action", action,
			"from", msg.From,
			"error", err,
		)
		return
	}

	h.logger.Info("whatsapp appointment action processed",
		"tenant_id", tenantID,
		"appointment_id", aptID,
		"new_status", targetStatus,
		"changed", updated,
	)
}

func (h *WebhookHandler) processStatusUpdate(ctx context.Context, tenantID uuid.UUID, st WebhookStatus) {
	mappedStatus := normalizeWebhookStatus(st.Status)
	if mappedStatus == "" || st.ID == "" {
		return
	}

	claimed, err := h.claimWebhookEvent(ctx, tenantID, "st:"+st.ID+":"+mappedStatus)
	if err != nil {
		h.logger.Error("whatsapp webhook status dedup check failed", "tenant_id", tenantID, "wamid", st.ID, "status", mappedStatus, "error", err)
		return
	}
	if !claimed {
		h.logger.Debug("whatsapp webhook duplicate status ignored", "tenant_id", tenantID, "wamid", st.ID, "status", mappedStatus)
		return
	}

	var errDetail *string
	if len(st.Errors) > 0 {
		var parts []string
		for _, e := range st.Errors {
			parts = append(parts, fmt.Sprintf("[%d] %s: %s", e.Code, e.Title, e.Message))
		}
		joined := strings.Join(parts, "; ")
		errDetail = &joined
	}

	var (
		appointmentID  uuid.UUID
		idempotencyKey string
		found          bool
	)

	err = h.db.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			UPDATE notification_logs
			SET status = $1,
			    error_detail = COALESCE($2, error_detail)
			WHERE tenant_id = $3 AND provider_message_id = $4
			RETURNING appointment_id, idempotency_key
		`, mappedStatus, errDetail, tenantID, st.ID).Scan(&appointmentID, &idempotencyKey)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		found = true
		return nil
	})
	if err != nil {
		h.logger.Error("update notification_logs from webhook failed",
			"tenant_id", tenantID,
			"wamid", st.ID,
			"status", mappedStatus,
			"error", err,
		)
		return
	}

	if found && mappedStatus == "failed" && h.emailFallback != nil {
		reason := "whatsapp delivery failed"
		if errDetail != nil {
			reason = *errDetail
		}
		kind := extractReminderKind(idempotencyKey)
		if err := h.emailFallback.EnqueueEmailFallback(ctx, tenantID, appointmentID, kind, reason); err != nil {
			h.logger.Error("enqueue email fallback after whatsapp webhook failure failed",
				"tenant_id", tenantID,
				"appointment_id", appointmentID,
				"error", err,
			)
		}
	}
}

func normalizeWebhookStatus(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "sent":
		return "sent"
	case "delivered":
		return "delivered"
	case "read":
		return "read"
	case "failed":
		return "failed"
	default:
		return ""
	}
}

func extractReminderKind(idempotencyKey string) string {
	if strings.Contains(idempotencyKey, "reminder_2h") {
		return "reminder_2h"
	}
	return "reminder_24h"
}
