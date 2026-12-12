package salon

import "testing"

func TestMaskCustomerForSpecialist(t *testing.T) {
	email := "ayse@example.com"
	waID := "905551234567"
	notes := "Fitzpatrick Tip 3"

	c := customerDTO{
		FullName:         "Ayşe Yılmaz",
		Phone:            "+905551234567",
		WAID:             &waID,
		Email:            &email,
		SkinTypeNotes:     notes,
		RemainingBalance: 4500.50,
		TotalSessions:    8,
		RemainingSessions: 5,
	}

	maskCustomerForSpecialist(&c)

	if c.Phone != "*** ***67" {
		t.Fatalf("expected masked phone '*** ***67', got %q", c.Phone)
	}
	if c.Email != nil {
		t.Fatalf("expected email to be nil for specialist, got %v", *c.Email)
	}
	if c.WAID != nil {
		t.Fatalf("expected wa_id to be nil for specialist, got %v", *c.WAID)
	}
	if c.RemainingBalance != 0 {
		t.Fatalf("expected remaining_balance=0 for specialist, got %v", c.RemainingBalance)
	}
	if c.FullName != "Ayşe Yılmaz" || c.SkinTypeNotes != notes || c.RemainingSessions != 5 {
		t.Fatalf("clinical fields should remain intact for specialist")
	}
}
