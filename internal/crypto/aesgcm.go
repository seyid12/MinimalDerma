package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
)

// Encryptor provides authenticated AES-256-GCM encryption for sensitive tenant
// secrets such as Meta WhatsApp Business Cloud API access tokens.
type Encryptor struct {
	aead cipher.AEAD
}

// NewEncryptor initializes an AES-256-GCM cipher from a 32-byte key.
func NewEncryptor(key []byte) (*Encryptor, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("aes-256-gcm key must be exactly 32 bytes, got %d", len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("create aes cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("create gcm: %w", err)
	}
	return &Encryptor{aead: aead}, nil
}

// Encrypt seals plaintext with a fresh random 12-byte nonce and optional AAD
// (pass tenantID so ciphertext cannot be transplanted across tenants).
// Output layout: nonce || ciphertext || auth_tag.
func (e *Encryptor) Encrypt(plaintext string, aad string) ([]byte, error) {
	if plaintext == "" {
		return nil, errors.New("plaintext cannot be empty")
	}
	nonce := make([]byte, e.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("generate nonce: %w", err)
	}
	var additionalData []byte
	if aad != "" {
		additionalData = []byte(aad)
	}
	sealed := e.aead.Seal(nonce, nonce, []byte(plaintext), additionalData)
	return sealed, nil
}

// Decrypt verifies the GCM authentication tag and decrypts ciphertext.
func (e *Encryptor) Decrypt(ciphertext []byte, aad string) (string, error) {
	nonceSize := e.aead.NonceSize()
	if len(ciphertext) <= nonceSize {
		return "", errors.New("ciphertext too short")
	}
	nonce := ciphertext[:nonceSize]
	encrypted := ciphertext[nonceSize:]

	var additionalData []byte
	if aad != "" {
		additionalData = []byte(aad)
	}
	plain, err := e.aead.Open(nil, nonce, encrypted, additionalData)
	if err != nil {
		return "", fmt.Errorf("decrypt token: %w", err)
	}
	return string(plain), nil
}
