package email

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/mail"
	"net/smtp"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Message represents a transactional email to be delivered as fallback or secondary notice.
type Message struct {
	To       string
	Subject  string
	TextBody string
	HTMLBody string
}

// Sender abstracts SMTP, REST API (Resend/Postmark), or Noop transactional email providers.
type Sender interface {
	Send(ctx context.Context, msg Message) (string, error)
}

// Config configures transactional email delivery.
type Config struct {
	Provider     string // "smtp", "rest", or "noop"
	FromName     string
	FromAddress  string
	SMTPHost     string
	SMTPPort     int
	SMTPUsername string
	SMTPPassword string
	SMTPUseTLS   bool
	RESTEndpoint string
	RESTAPIKey   string
	HTTPTimeout  time.Duration
}

// NewSender constructs the configured transactional email sender.
func NewSender(cfg Config, logger *slog.Logger) (Sender, error) {
	switch strings.ToLower(strings.TrimSpace(cfg.Provider)) {
	case "smtp", "":
		return &SMTPSender{
			fromName:    cfg.FromName,
			fromAddress: cfg.FromAddress,
			host:        cfg.SMTPHost,
			port:        cfg.SMTPPort,
			username:    cfg.SMTPUsername,
			password:    cfg.SMTPPassword,
			useTLS:      cfg.SMTPUseTLS,
		}, nil
	case "rest":
		if cfg.RESTEndpoint == "" || cfg.RESTAPIKey == "" {
			return nil, errors.New("EMAIL_REST_ENDPOINT and EMAIL_REST_API_KEY are required when EMAIL_PROVIDER=rest")
		}
		timeout := cfg.HTTPTimeout
		if timeout <= 0 {
			timeout = 15 * time.Second
		}
		return &RESTSender{
			fromName:    cfg.FromName,
			fromAddress: cfg.FromAddress,
			endpoint:    cfg.RESTEndpoint,
			apiKey:      cfg.RESTAPIKey,
			httpClient:  &http.Client{Timeout: timeout},
		}, nil
	case "noop":
		return &NoopSender{logger: logger}, nil
	default:
		return nil, fmt.Errorf("unsupported email provider: %s", cfg.Provider)
	}
}

// ReminderData contains data for rendering a Turkish salon reminder email.
type ReminderData struct {
	SalonName     string
	CustomerName  string
	ServiceName   string
	AppointmentAt string
	ReminderKind  string // "reminder_24h" or "reminder_2h"
}

// BuildAppointmentReminderEmail produces both plain-text and HTML versions of a reminder email.
func BuildAppointmentReminderEmail(to string, data ReminderData) Message {
	whenLabel := "Yaklaşan"
	if data.ReminderKind == "reminder_2h" {
		whenLabel = "2 Saat Sonraki"
	} else if data.ReminderKind == "reminder_24h" {
		whenLabel = "Yarınki"
	}

	subject := fmt.Sprintf("%s Randevu Hatırlatması — %s", whenLabel, data.SalonName)

	textBody := fmt.Sprintf(
		"Merhaba %s,\n\n%s salonundaki %s randevunuzu hatırlatmak isteriz.\n\nTarih ve Saat: %s\n\nHerhangi bir değişiklik veya iptal talebiniz için lütfen salonumuzla iletişime geçiniz.\n\nİyi günler dileriz,\n%s",
		data.CustomerName, data.SalonName, data.ServiceName, data.AppointmentAt, data.SalonName,
	)

	htmlBody := fmt.Sprintf(
		`<!DOCTYPE html><html lang="tr"><body style="font-family:sans-serif;color:#222;line-height:1.5;">
<h2>%s — Randevu Hatırlatması</h2>
<p>Merhaba <strong>%s</strong>,</p>
<p><strong>%s</strong> hizmeti için yaklaşan randevunuzun bilgilerini paylaşmak isteriz:</p>
<ul>
  <li><strong>Salon:</strong> %s</li>
  <li><strong>Hizmet:</strong> %s</li>
  <li><strong>Tarih / Saat:</strong> %s</li>
</ul>
<p>Randevunuzda değişiklik veya iptal talebiniz olursa salonumuzla iletişime geçebilirsiniz.</p>
<p>Sağlıklı ve güzel günler dileriz.</p>
</body></html>`,
		html.EscapeString(data.SalonName),
		html.EscapeString(data.CustomerName),
		html.EscapeString(data.ServiceName),
		html.EscapeString(data.SalonName),
		html.EscapeString(data.ServiceName),
		html.EscapeString(data.AppointmentAt),
	)

	return Message{
		To:       to,
		Subject:  subject,
		TextBody: textBody,
		HTMLBody: htmlBody,
	}
}

// ============================================================================
// SMTP Sender
// ============================================================================

// SMTPSender delivers MIME multipart emails via SMTP (with optional STARTTLS & auth).
type SMTPSender struct {
	fromName    string
	fromAddress string
	host        string
	port        int
	username    string
	password    string
	useTLS      bool
}

// validateEmailAddress enforces a single bare RFC 5322 email address free of
// CRLF / header injection characters.
func validateEmailAddress(raw string) (string, error) {
	cleaned := strings.TrimSpace(raw)
	if cleaned == "" {
		return "", errors.New("email address is empty")
	}
	if strings.ContainsAny(cleaned, "\r\n<>") {
		return "", errors.New("email address contains illegal header characters")
	}
	parsed, err := mail.ParseAddress(cleaned)
	if err != nil || parsed.Address != cleaned || !strings.Contains(cleaned, "@") {
		return "", errors.New("invalid email address format")
	}
	return cleaned, nil
}

func stripHeaderCRLF(s string) string {
	return strings.NewReplacer("\r", "", "\n", "").Replace(s)
}

// Send connects to the SMTP server and transmits a multipart/alternative message.
func (s *SMTPSender) Send(ctx context.Context, msg Message) (string, error) {
	toAddr, err := validateEmailAddress(msg.To)
	if err != nil {
		return "", fmt.Errorf("invalid recipient email: %w", err)
	}
	fromAddr, err := validateEmailAddress(s.fromAddress)
	if err != nil {
		return "", fmt.Errorf("invalid sender email: %w", err)
	}

	msgID := fmt.Sprintf("<%s@salon-saas>", uuid.NewString())
	raw := buildMIMEMessage(s.fromName, fromAddr, toAddr, msg.Subject, msgID, msg.TextBody, msg.HTMLBody)

	addr := net.JoinHostPort(s.host, fmt.Sprintf("%d", s.port))
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return "", fmt.Errorf("smtp dial %s: %w", addr, err)
	}

	client, err := smtp.NewClient(conn, s.host)
	if err != nil {
		_ = conn.Close()
		return "", fmt.Errorf("smtp new client: %w", err)
	}
	defer func() {
		_ = client.Quit()
	}()

	if s.useTLS {
		if ok, _ := client.Extension("STARTTLS"); ok {
			if err := client.StartTLS(&tls.Config{ServerName: s.host, MinVersion: tls.VersionTLS12}); err != nil {
				return "", fmt.Errorf("smtp starttls: %w", err)
			}
		}
	}

	if s.username != "" {
		auth := smtp.PlainAuth("", s.username, s.password, s.host)
		if err := client.Auth(auth); err != nil {
			return "", fmt.Errorf("smtp auth: %w", err)
		}
	}

	if err := client.Mail(fromAddr); err != nil {
		return "", fmt.Errorf("smtp MAIL FROM: %w", err)
	}
	if err := client.Rcpt(toAddr); err != nil {
		return "", fmt.Errorf("smtp RCPT TO: %w", err)
	}

	wc, err := client.Data()
	if err != nil {
		return "", fmt.Errorf("smtp DATA: %w", err)
	}
	if _, err := wc.Write(raw); err != nil {
		_ = wc.Close()
		return "", fmt.Errorf("smtp write body: %w", err)
	}
	if err := wc.Close(); err != nil {
		return "", fmt.Errorf("smtp close data: %w", err)
	}

	return msgID, nil
}

func buildMIMEMessage(fromName, fromAddr, toAddr, subject, msgID, textBody, htmlBody string) []byte {
	boundary := "salon-saas-" + uuid.NewString()
	safeFromName := stripHeaderCRLF(fromName)
	safeFromAddr := stripHeaderCRLF(fromAddr)
	safeToAddr := stripHeaderCRLF(toAddr)
	safeSubject := stripHeaderCRLF(subject)
	safeMsgID := stripHeaderCRLF(msgID)

	fromHeader := safeFromAddr
	if safeFromName != "" {
		fromHeader = fmt.Sprintf("%s <%s>", mime.QEncoding.Encode("utf-8", safeFromName), safeFromAddr)
	}

	var buf bytes.Buffer
	fmt.Fprintf(&buf, "From: %s\r\n", fromHeader)
	fmt.Fprintf(&buf, "To: %s\r\n", safeToAddr)
	fmt.Fprintf(&buf, "Subject: %s\r\n", mime.QEncoding.Encode("utf-8", safeSubject))
	fmt.Fprintf(&buf, "Message-ID: %s\r\n", safeMsgID)
	fmt.Fprintf(&buf, "Date: %s\r\n", time.Now().UTC().Format(time.RFC1123Z))
	fmt.Fprintf(&buf, "MIME-Version: 1.0\r\n")
	fmt.Fprintf(&buf, "Content-Type: multipart/alternative; boundary=%q\r\n\r\n", boundary)

	fmt.Fprintf(&buf, "--%s\r\n", boundary)
	fmt.Fprintf(&buf, "Content-Type: text/plain; charset=utf-8\r\n\r\n%s\r\n\r\n", textBody)

	fmt.Fprintf(&buf, "--%s\r\n", boundary)
	fmt.Fprintf(&buf, "Content-Type: text/html; charset=utf-8\r\n\r\n%s\r\n\r\n", htmlBody)

	fmt.Fprintf(&buf, "--%s--\r\n", boundary)
	return buf.Bytes()
}

// ============================================================================
// REST API Email Sender (Resend / Postmark-compatible JSON API)
// ============================================================================

// RESTSender sends transactional emails via an HTTPS REST endpoint.
type RESTSender struct {
	fromName    string
	fromAddress string
	endpoint    string
	apiKey      string
	httpClient  *http.Client
}

// Send posts a JSON email request to the configured REST API.
func (r *RESTSender) Send(ctx context.Context, msg Message) (string, error) {
	toAddr, err := validateEmailAddress(msg.To)
	if err != nil {
		return "", fmt.Errorf("invalid recipient email: %w", err)
	}
	fromAddr, err := validateEmailAddress(r.fromAddress)
	if err != nil {
		return "", fmt.Errorf("invalid sender email: %w", err)
	}

	from := fromAddr
	if r.fromName != "" {
		from = fmt.Sprintf("%s <%s>", stripHeaderCRLF(r.fromName), fromAddr)
	}

	payload := map[string]any{
		"from":    from,
		"to":      []string{toAddr},
		"subject": stripHeaderCRLF(msg.Subject),
		"text":    msg.TextBody,
		"html":    msg.HTMLBody,
	}
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("marshal email rest payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return "", fmt.Errorf("build email rest request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+r.apiKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := r.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("email rest http call: %w", err)
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("email rest api error (http=%d): %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}

	var parsed struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(respBody, &parsed)
	if parsed.ID == "" {
		parsed.ID = "rest-" + uuid.NewString()
	}
	return parsed.ID, nil
}

// ============================================================================
// Noop Sender (Local Development / Tests)
// ============================================================================

// NoopSender logs outbound emails without making network calls.
type NoopSender struct {
	logger *slog.Logger
}

// Send logs the email metadata and returns a synthetic message ID.
func (n *NoopSender) Send(_ context.Context, msg Message) (string, error) {
	id := "noop-" + uuid.NewString()
	if n.logger != nil {
		n.logger.Info("noop_email_sent", "id", id, "to", msg.To, "subject", msg.Subject)
	}
	return id, nil
}
