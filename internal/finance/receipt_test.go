package finance

import (
	"encoding/base64"
	"testing"
)

func TestValidateReceiptDataURL(t *testing.T) {
	if mime, err := ValidateReceiptDataURL(""); err != nil || mime != "" {
		t.Fatalf("empty receipt should pass, got mime=%q err=%v", mime, err)
	}

	cases := []struct {
		name     string
		prefix   string
		payload  []byte
		wantMIME string
		wantErr  bool
	}{
		{"valid png", "data:image/png;base64,", []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 1, 2}, "image/png", false},
		{"valid jpeg", "data:image/jpeg;base64,", []byte{0xFF, 0xD8, 0xFF, 0xE0, 0, 16, 'J', 'F', 'I', 'F'}, "image/jpeg", false},
		{"valid webp", "data:image/webp;base64,", []byte("RIFF\x24\x00\x00\x00WEBPVP8 "), "image/webp", false},
		{"valid pdf", "data:application/pdf;base64,", []byte("%PDF-1.7\n1 0 obj\n"), "application/pdf", false},
		{"reject svg xss", "data:image/svg+xml;base64,", []byte("<svg onload=alert(1)>"), "", true},
		{"reject html", "data:text/html;base64,", []byte("<html><script>alert(1)</script></html>"), "", true},
		{"reject spoofed pdf", "data:application/pdf;base64,", []byte("<script>alert(1)</script>"), "", true},
		{"reject spoofed jpeg", "data:image/jpeg;base64,", []byte("not-a-jpeg-header"), "", true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			url := tc.prefix + base64.StdEncoding.EncodeToString(tc.payload)
			mime, err := ValidateReceiptDataURL(url)
			if tc.wantErr && err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
			if !tc.wantErr && (err != nil || mime != tc.wantMIME) {
				t.Fatalf("expected mime=%q err=nil, got mime=%q err=%v", tc.wantMIME, mime, err)
			}
		})
	}
}

func TestRebalanceOpenInstallments(t *testing.T) {
	// 1) Increase total from 8000 to 9500 with 2000 down payment and 3 open installments.
	open := []Installment{
		{Amount: 2000, PaidAmount: 0, Status: "pending"},
		{Amount: 2000, PaidAmount: 0, Status: "pending"},
		{Amount: 2000, PaidAmount: 0, Status: "pending"},
	}
	ups, extra, err := RebalanceOpenInstallments(9500, 2000, open)
	if err != nil || extra != 0 || len(ups) != 3 {
		t.Fatalf("unexpected rebalance result: ups=%+v extra=%v err=%v", ups, extra, err)
	}
	for i, u := range ups {
		if u.NewAmount != 2500 || u.NewStatus != "pending" {
			t.Fatalf("inst %d expected 2500 pending, got %+v", i, u)
		}
	}

	// 2) Partial installment keeps amount >= paid_amount while sum of remaining equals newTotal - netPaid.
	openPartial := []Installment{
		{Amount: 2000, PaidAmount: 500, Status: "partial"},
		{Amount: 2000, PaidAmount: 0, Status: "pending"},
	}
	ups2, _, err := RebalanceOpenInstallments(5500, 2500, openPartial)
	if err != nil || len(ups2) != 2 {
		t.Fatalf("unexpected partial rebalance: ups=%+v err=%v", ups2, err)
	}
	if ups2[0].NewAmount != 2000 || ups2[0].NewStatus != "partial" || ups2[1].NewAmount != 1500 || ups2[1].NewStatus != "pending" {
		t.Fatalf("unexpected partial rebalance amounts: %+v", ups2)
	}

	// 3) Setting price equal to already-paid closes partial and deletes unpaid open installments.
	ups3, _, err := RebalanceOpenInstallments(2500, 2500, openPartial)
	if err != nil || ups3[0].NewAmount != 500 || ups3[0].NewStatus != "paid" || !ups3[1].Delete {
		t.Fatalf("expected full close on zero remaining, got %+v err=%v", ups3, err)
	}

	// 4) Reject price lower than already-paid amount.
	if _, _, err := RebalanceOpenInstallments(1000, 2500, openPartial); err == nil {
		t.Fatal("expected error when newTotal < netPaid")
	}
}
