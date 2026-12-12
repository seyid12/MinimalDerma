package crypto

import (
	"bytes"
	"crypto/rand"
	"testing"
)

func TestEncryptor_RoundTripAndTenantAAD(t *testing.T) {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatalf("generate key: %v", err)
	}

	enc, err := NewEncryptor(key)
	if err != nil {
		t.Fatalf("NewEncryptor: %v", err)
	}

	secretToken := "EAAGm0PX4ZCpsBA-example-meta-whatsapp-token-123456"
	tenantA := "11111111-1111-1111-1111-111111111111"
	tenantB := "22222222-2222-2222-2222-222222222222"

	ct1, err := enc.Encrypt(secretToken, tenantA)
	if err != nil {
		t.Fatalf("Encrypt #1: %v", err)
	}
	ct2, err := enc.Encrypt(secretToken, tenantA)
	if err != nil {
		t.Fatalf("Encrypt #2: %v", err)
	}

	// Distinct random nonces must yield distinct ciphertexts.
	if bytes.Equal(ct1, ct2) {
		t.Fatalf("expected different ciphertexts for identical plaintext due to random nonces")
	}

	// Decrypt with matching tenant AAD must succeed.
	plain, err := enc.Decrypt(ct1, tenantA)
	if err != nil {
		t.Fatalf("Decrypt with matching AAD failed: %v", err)
	}
	if plain != secretToken {
		t.Fatalf("expected %q, got %q", secretToken, plain)
	}

	// Cross-tenant ciphertext transplant must fail GCM verification.
	if _, err := enc.Decrypt(ct1, tenantB); err == nil {
		t.Fatalf("expected decryption to fail when AAD tenant does not match")
	}

	// Tampering with ciphertext must fail GCM authentication.
	tampered := append([]byte(nil), ct1...)
	tampered[len(tampered)-1] ^= 0xff
	if _, err := enc.Decrypt(tampered, tenantA); err == nil {
		t.Fatalf("expected decryption to fail on tampered ciphertext")
	}
}

func TestNewEncryptor_InvalidKeySize(t *testing.T) {
	if _, err := NewEncryptor([]byte("short-key")); err == nil {
		t.Fatalf("expected error for non-32-byte key")
	}
}
