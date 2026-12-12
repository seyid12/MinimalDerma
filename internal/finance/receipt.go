package finance

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

const (
	// MaxReceiptRawBytes limits decoded bank receipt attachments to 4 MiB.
	MaxReceiptRawBytes = 4 << 20
	// MaxReceiptJSONBodyBytes allows a 4 MiB base64 receipt + JSON wrapper (~6 MiB).
	MaxReceiptJSONBodyBytes = 7 << 20
)

// ValidateReceiptDataURL verifies that an optional bank receipt attachment is a
// valid, bounded PNG, JPEG, WebP, or PDF data URL with matching binary magic bytes.
// Returns the detected canonical MIME type (empty string when dataURL is empty).
func ValidateReceiptDataURL(dataURL string) (string, error) {
	dataURL = strings.TrimSpace(dataURL)
	if dataURL == "" {
		return "", nil
	}
	const base64Marker = ";base64,"
	idx := strings.Index(dataURL, base64Marker)
	if !strings.HasPrefix(dataURL, "data:") || idx <= 5 {
		return "", errors.New("dekont verisi geçersiz formatta")
	}

	mimeType := strings.ToLower(strings.TrimSpace(dataURL[5:idx]))
	b64 := dataURL[idx+len(base64Marker):]
	if len(b64) > (MaxReceiptRawBytes*4/3)+64 {
		return "", errors.New("dekont dosyası en fazla 4 MB olabilir")
	}

	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || len(raw) < 8 {
		return "", errors.New("dekont dosyası okunamadı")
	}
	if len(raw) > MaxReceiptRawBytes {
		return "", errors.New("dekont dosyası en fazla 4 MB olabilir")
	}

	switch mimeType {
	case "image/png":
		pngMagic := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}
		if !bytes.HasPrefix(raw, pngMagic) {
			return "", errors.New("geçersiz PNG dekont dosyası")
		}
		return "image/png", nil
	case "image/jpeg", "image/jpg":
		if len(raw) < 3 || raw[0] != 0xFF || raw[1] != 0xD8 || raw[2] != 0xFF {
			return "", errors.New("geçersiz JPEG dekont dosyası")
		}
		return "image/jpeg", nil
	case "image/webp":
		if len(raw) < 12 || !bytes.Equal(raw[0:4], []byte("RIFF")) || !bytes.Equal(raw[8:12], []byte("WEBP")) {
			return "", errors.New("geçersiz WebP dekont dosyası")
		}
		return "image/webp", nil
	case "application/pdf":
		if !bytes.HasPrefix(raw, []byte("%PDF-")) {
			return "", errors.New("geçersiz PDF dekont dosyası")
		}
		return "application/pdf", nil
	default:
		return "", fmt.Errorf("desteklenmeyen dekont türü (%s); yalnızca PNG, JPG, WebP veya PDF yüklenebilir", mimeType)
	}
}

// SanitizeReceiptFileName cleans user-supplied filenames for safe storage & display.
func SanitizeReceiptFileName(name, mimeType string) string {
	name = strings.TrimSpace(filepath.Base(strings.ReplaceAll(name, "\\", "/")))
	name = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 || r == '"' || r == '\'' || r == '<' || r == '>' {
			return -1
		}
		return r
	}, name)
	if name == "" || name == "." || name == "/" {
		ext := ".png"
		switch mimeType {
		case "image/jpeg":
			ext = ".jpg"
		case "image/webp":
			ext = ".webp"
		case "application/pdf":
			ext = ".pdf"
		}
		return "dekont" + ext
	}
	if len(name) > 120 {
		name = name[:120]
	}
	return name
}
