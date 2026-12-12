package email

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBuildAppointmentReminderEmail(t *testing.T) {
	msg := BuildAppointmentReminderEmail("musteri@example.com", ReminderData{
		SalonName:     "Aura <Güzellik>",
		CustomerName:  "Zeynep Kaya",
		ServiceName:   "Alexandrite Lazer",
		AppointmentAt: "08.12.2026 11:30",
		ReminderKind:  "reminder_2h",
	})

	if !strings.Contains(msg.Subject, "2 Saat Sonraki") {
		t.Fatalf("expected 2h subject label, got %q", msg.Subject)
	}
	if !strings.Contains(msg.TextBody, "Zeynep Kaya") || !strings.Contains(msg.TextBody, "08.12.2026 11:30") {
		t.Fatalf("text body missing expected fields: %s", msg.TextBody)
	}
	if strings.Contains(msg.HTMLBody, "<Güzellik>") {
		t.Fatalf("expected HTML escaping of salon name, got %s", msg.HTMLBody)
	}
}

func TestRESTSender_Send(t *testing.T) {
	var authHeader string
	var body map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader = r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"id":"re_12345"}`))
	}))
	defer srv.Close()

	sender, err := NewSender(Config{
		Provider:     "rest",
		FromName:     "Salon SaaS",
		FromAddress:  "no-reply@salon.example.com",
		RESTEndpoint: srv.URL,
		RESTAPIKey:   "re_secret_key",
	}, nil)
	if err != nil {
		t.Fatalf("NewSender: %v", err)
	}

	id, err := sender.Send(context.Background(), Message{
		To:       "client@example.com",
		Subject:  "Hatırlatma",
		TextBody: "Randevunuz yaklaşıyor",
		HTMLBody: "<p>Randevunuz yaklaşıyor</p>",
	})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if id != "re_12345" {
		t.Fatalf("expected message id re_12345, got %s", id)
	}
	if authHeader != "Bearer re_secret_key" {
		t.Fatalf("unexpected auth header: %s", authHeader)
	}
	if body["subject"] != "Hatırlatma" {
		t.Fatalf("unexpected subject in payload: %v", body["subject"])
	}
}

func TestEmail_RejectsCRLFHeaderInjection(t *testing.T) {
	smtpSender, err := NewSender(Config{
		Provider:    "smtp",
		FromName:    "Salon",
		FromAddress: "no-reply@salon.example.com",
		SMTPHost:    "127.0.0.1",
		SMTPPort:    2525,
	}, nil)
	if err != nil {
		t.Fatalf("NewSender: %v", err)
	}

	if _, err := smtpSender.Send(context.Background(), Message{
		To:       "victim@example.com\r\nBcc: evil@example.com",
		Subject:  "Test",
		TextBody: "Body",
	}); err == nil {
		t.Fatalf("expected SMTP Send to reject CRLF in recipient email")
	}

	raw := string(buildMIMEMessage("Salon\r\nBcc: evil@test", "from@test.com", "to@test.com\r\nCc: x@y.com", "Sub\r\nInjected: 1", "<id>", "text", "<p>html</p>"))
	if strings.Contains(raw, "\r\nBcc:") || strings.Contains(raw, "\r\nCc:") || strings.Contains(raw, "\r\nInjected:") {
		t.Fatalf("MIME message allowed header injection:\n%s", raw)
	}
}
