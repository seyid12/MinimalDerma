package whatsapp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	ActionPrefixConfirm = "CONFIRM_APT:"
	ActionPrefixCancel  = "CANCEL_APT:"
)

// Client communicates with the official Meta WhatsApp Business Cloud API.
type Client struct {
	baseURL      string
	apiVersion   string
	templateName string
	templateLang string
	httpClient   *http.Client
}

// NewClient initializes a Meta WhatsApp Business Cloud API HTTP client.
func NewClient(baseURL, apiVersion, templateName, templateLang string, timeout time.Duration) *Client {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	return &Client{
		baseURL:      strings.TrimRight(baseURL, "/"),
		apiVersion:   apiVersion,
		templateName: templateName,
		templateLang: templateLang,
		httpClient:   &http.Client{Timeout: timeout},
	}
}

// ReminderParams contains all template values for an appointment reminder.
type ReminderParams struct {
	PhoneNumberID  string
	AccessToken    string
	RecipientPhone string // E.164 format (e.g. +905551234567) or digits only
	AppointmentID  uuid.UUID
	CustomerName   string
	SalonName      string
	ServiceName    string
	AppointmentAt  string // Localized date/time string in tenant timezone
	TemplateName   string // Optional override
	TemplateLang   string // Optional override
}

// SendResult represents the accepted Meta Cloud API message response.
type SendResult struct {
	MessageID string
	WAID      string
}

// APIError captures structured errors returned by Meta Graph API.
type APIError struct {
	HTTPStatus int
	Code       int
	Subcode    int
	Message    string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("whatsapp api error (http=%d code=%d subcode=%d): %s", e.HTTPStatus, e.Code, e.Subcode, e.Message)
}

// IsNonRetryable reports whether retrying the same WhatsApp send will not succeed
// (e.g., recipient is not on WhatsApp, invalid phone, unauthorized token, template error)
// and therefore should fail fast and trigger email fallback.
func (e *APIError) IsNonRetryable() bool {
	if e.HTTPStatus >= 400 && e.HTTPStatus < 500 && e.HTTPStatus != http.StatusTooManyRequests {
		return true
	}
	switch e.Code {
	case 131026, // Message undeliverable / recipient not on WhatsApp
		131030, // Recipient phone number not in allowed list
		131047, // Re-engagement message error
		132000, // Template parameter count mismatch
		132001, // Template does not exist
		190:    // Invalid OAuth access token
		return true
	default:
		return false
	}
}

type templateMessageRequest struct {
	MessagingProduct string          `json:"messaging_product"`
	RecipientType    string          `json:"recipient_type"`
	To               string          `json:"to"`
	Type             string          `json:"type"`
	Template         templatePayload `json:"template"`
}

type templatePayload struct {
	Name       string              `json:"name"`
	Language   templateLanguage    `json:"language"`
	Components []templateComponent `json:"components"`
}

type templateLanguage struct {
	Code string `json:"code"`
}

type templateComponent struct {
	Type       string              `json:"type"`
	SubType    string              `json:"sub_type,omitempty"`
	Index      string              `json:"index,omitempty"`
	Parameters []templateParameter `json:"parameters"`
}

type templateParameter struct {
	Type    string `json:"type"`
	Text    string `json:"text,omitempty"`
	Payload string `json:"payload,omitempty"`
}

type graphMessagesResponse struct {
	Contacts []struct {
		Input string `json:"input"`
		WAID  string `json:"wa_id"`
	} `json:"contacts"`
	Messages []struct {
		ID string `json:"id"`
	} `json:"messages"`
	Error *struct {
		Message      string `json:"message"`
		Type         string `json:"type"`
		Code         int    `json:"code"`
		ErrorSubcode int    `json:"error_subcode"`
	} `json:"error,omitempty"`
}

// BuildReminderPayload constructs the official Meta Utility template JSON payload
// including interactive quick-reply buttons:
//   - index 0 ("Geliyorum"): CONFIRM_APT:<appointment_id>
//   - index 1 ("İptal Et"):  CANCEL_APT:<appointment_id>
func (c *Client) BuildReminderPayload(p ReminderParams) templateMessageRequest {
	tplName := p.TemplateName
	if tplName == "" {
		tplName = c.templateName
	}
	tplLang := p.TemplateLang
	if tplLang == "" {
		tplLang = c.templateLang
	}
	to := strings.TrimPrefix(strings.TrimSpace(p.RecipientPhone), "+")

	return templateMessageRequest{
		MessagingProduct: "whatsapp",
		RecipientType:    "individual",
		To:               to,
		Type:             "template",
		Template: templatePayload{
			Name:     tplName,
			Language: templateLanguage{Code: tplLang},
			Components: []templateComponent{
				{
					Type: "body",
					Parameters: []templateParameter{
						{Type: "text", Text: p.CustomerName},
						{Type: "text", Text: p.SalonName},
						{Type: "text", Text: p.ServiceName},
						{Type: "text", Text: p.AppointmentAt},
					},
				},
				{
					Type:    "button",
					SubType: "quick_reply",
					Index:   "0",
					Parameters: []templateParameter{
						{Type: "payload", Payload: ActionPrefixConfirm + p.AppointmentID.String()},
					},
				},
				{
					Type:    "button",
					SubType: "quick_reply",
					Index:   "1",
					Parameters: []templateParameter{
						{Type: "payload", Payload: ActionPrefixCancel + p.AppointmentID.String()},
					},
				},
			},
		},
	}
}

// SendAppointmentReminder dispatches an approved Utility template message via Meta Cloud API.
func (c *Client) SendAppointmentReminder(ctx context.Context, p ReminderParams) (*SendResult, error) {
	if strings.TrimSpace(p.PhoneNumberID) == "" || strings.TrimSpace(p.AccessToken) == "" {
		return nil, &APIError{HTTPStatus: http.StatusBadRequest, Message: "missing tenant phone_number_id or access_token"}
	}

	payload := c.BuildReminderPayload(p)
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal whatsapp template payload: %w", err)
	}

	endpoint := fmt.Sprintf("%s/%s/%s/messages", c.baseURL, c.apiVersion, p.PhoneNumberID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, fmt.Errorf("build whatsapp request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+p.AccessToken)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("whatsapp http call: %w", err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("read whatsapp response: %w", err)
	}

	var parsed graphMessagesResponse
	_ = json.Unmarshal(respBytes, &parsed)

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		apiErr := &APIError{
			HTTPStatus: resp.StatusCode,
			Message:    strings.TrimSpace(string(respBytes)),
		}
		if parsed.Error != nil {
			apiErr.Code = parsed.Error.Code
			apiErr.Subcode = parsed.Error.ErrorSubcode
			apiErr.Message = parsed.Error.Message
		}
		return nil, apiErr
	}

	res := &SendResult{}
	if len(parsed.Messages) > 0 {
		res.MessageID = parsed.Messages[0].ID
	}
	if len(parsed.Contacts) > 0 {
		res.WAID = parsed.Contacts[0].WAID
	}
	if res.MessageID == "" {
		return nil, fmt.Errorf("whatsapp api returned empty message id")
	}
	return res, nil
}
