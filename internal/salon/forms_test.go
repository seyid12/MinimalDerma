package salon

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestIsValidFormType(t *testing.T) {
	valid := []string{
		"installment_contract",
		"general_consent",
		"skincare_risk_consent",
		"epilation_risk_consent",
		"pmu_consent",
		"skincare_tracking",
		"laser_tracking",
	}
	for _, ft := range valid {
		if !IsValidFormType(ft) {
			t.Fatalf("expected %q to be valid form type", ft)
		}
	}
	for _, bad := range []string{"", "unknown", "xss_form", "installment_contract; DROP TABLE"} {
		if IsValidFormType(bad) {
			t.Fatalf("expected %q to be rejected", bad)
		}
	}
}

func TestValidateSignatureDataURL(t *testing.T) {
	if err := ValidateSignatureDataURL(""); err != nil {
		t.Fatalf("empty signature should be allowed, got: %v", err)
	}

	// Valid minimal PNG header + bytes.
	pngBytes := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d}
	validSig := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)
	if err := ValidateSignatureDataURL(validSig); err != nil {
		t.Fatalf("expected valid PNG data URL to pass, got: %v", err)
	}

	// Reject SVG XSS payload.
	svgSig := "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte("<svg onload=alert(1)>"))
	if err := ValidateSignatureDataURL(svgSig); err == nil {
		t.Fatal("expected SVG data URL to be rejected")
	}

	// Reject PNG prefix with non-PNG payload.
	spoofedSig := "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("<script>alert(1)</script>"))
	if err := ValidateSignatureDataURL(spoofedSig); err == nil {
		t.Fatal("expected spoofed PNG header to be rejected")
	}

	// Reject oversized payload.
	huge := "data:image/png;base64," + strings.Repeat("A", maxSignatureDataURLLen+10)
	if err := ValidateSignatureDataURL(huge); err == nil {
		t.Fatal("expected oversized signature to be rejected")
	}
}

func TestMaskCustomerForSpecialistRedactsFormPII(t *testing.T) {
	bd := "1995-04-12"
	c := customerDTO{
		FullName:      "Ayşe Yılmaz",
		Phone:         "+905551234567",
		TCKimlikNo:    "12345678901",
		BirthDate:     &bd,
		Address:       "Ankara Çankaya",
		Occupation:    "Mimar",
		SkinTypeNotes: "Tip III",
		HairType:      "Orta",
		SkinConcern:   "Nem",
	}
	maskCustomerForSpecialist(&c)
	if c.TCKimlikNo != "" || c.Address != "" || c.Occupation != "" || c.BirthDate != nil {
		t.Fatalf("expected sensitive form PII to be redacted for specialist: %+v", c)
	}
	if c.SkinTypeNotes != "Tip III" || c.HairType != "Orta" || c.SkinConcern != "Nem" {
		t.Fatalf("expected clinical notes to remain visible for specialist: %+v", c)
	}
}
