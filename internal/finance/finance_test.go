package finance

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestBuildInstallmentSchedule_KurusExact(t *testing.T) {
	start := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	firstDue := time.Date(2027, 1, 5, 0, 0, 0, 0, time.UTC)

	// Total 2500 TRY, down payment 1500 TRY, remaining 1000 TRY across 3 installments
	// => 1500.00 + 333.33 + 333.33 + 333.34 = 2500.00 exactly.
	sched, err := BuildInstallmentSchedule(2500, 1500, 3, start, firstDue, 30)
	if err != nil {
		t.Fatalf("BuildInstallmentSchedule: %v", err)
	}
	if len(sched) != 4 {
		t.Fatalf("expected 4 installments (1 down + 3 monthly), got %d", len(sched))
	}

	wantAmts := []float64{1500.00, 333.33, 333.33, 333.34}
	var sumCents int64
	for i, w := range wantAmts {
		if sched[i].Amount != w {
			t.Errorf("installment[%d] amount = %.2f, want %.2f", i, sched[i].Amount, w)
		}
		sumCents += toCents(sched[i].Amount)
	}
	if sumCents != 250000 {
		t.Fatalf("total cents mismatch: got %d, want 250000", sumCents)
	}
}

func TestValidateSplits_MultiMethod(t *testing.T) {
	total, err := ValidateSplits([]PaymentSplitInput{
		{Method: MethodCash, Amount: 1000},
		{Method: MethodCreditCard, Amount: 1250.50},
		{Method: MethodBankTransfer, Amount: 500},
		{Method: MethodGiftCard, Amount: 249.50},
	})
	if err != nil {
		t.Fatalf("ValidateSplits valid: %v", err)
	}
	if total != 3000.00 {
		t.Fatalf("expected 3000.00, got %.2f", total)
	}

	if _, err := ValidateSplits([]PaymentSplitInput{{Method: "crypto", Amount: 100}}); err == nil {
		t.Fatalf("expected error for invalid method")
	}
	if _, err := ValidateSplits([]PaymentSplitInput{{Method: MethodCash, Amount: 0}}); err == nil {
		t.Fatalf("expected error for zero amount")
	}
}

func TestAllocatePaymentToInstallments_FIFO(t *testing.T) {
	id1, id2, id3 := uuid.New(), uuid.New(), uuid.New()
	open := []Installment{
		{ID: id1, Amount: 1000, PaidAmount: 400, Status: "partial"}, // needs 600
		{ID: id2, Amount: 1000, PaidAmount: 0, Status: "pending"},   // needs 1000
		{ID: id3, Amount: 1000, PaidAmount: 0, Status: "pending"},   // untouched
	}

	// Paying 1100 -> finishes id1 (+600 -> 1000 paid), partially pays id2 (+500 -> 500 partial).
	allocs := AllocatePaymentToInstallments(1100, open)
	if len(allocs) != 2 {
		t.Fatalf("expected 2 allocations, got %d", len(allocs))
	}
	if allocs[0].InstallmentID != id1 || allocs[0].NewPaidAmount != 1000 || allocs[0].NewStatus != "paid" {
		t.Fatalf("unexpected alloc[0]: %+v", allocs[0])
	}
	if allocs[1].InstallmentID != id2 || allocs[1].NewPaidAmount != 500 || allocs[1].NewStatus != "partial" {
		t.Fatalf("unexpected alloc[1]: %+v", allocs[1])
	}
}

func TestCalculatePackageSettlement_RefundAndOffset(t *testing.T) {
	// Case 1: 6-session package sold for 6000 TRY (list price 1500/session).
	// Customer attended 2 sessions (3000 TRY) and paid 4000 TRY -> 1000 TRY refund.
	res := CalculatePackageSettlement(6, 4, 1500, 6000, 4000)
	if res.SettlementType != "refund" || res.RefundDueToCustomer != 1000 || res.ChargeableAmount != 3000 {
		t.Fatalf("Case 1 refund mismatch: %+v", res)
	}

	// Case 2: Same package, customer attended 2 sessions (3000 TRY) but only paid 1500 TRY -> 1500 TRY balance due.
	res = CalculatePackageSettlement(6, 4, 1500, 6000, 1500)
	if res.SettlementType != "balance_due" || res.BalanceDueFromCustomer != 1500 || res.ChargeableAmount != 3000 {
		t.Fatalf("Case 2 balance_due mismatch: %+v", res)
	}

	// Case 3: Customer attended 5 of 6 sessions (5 * 1500 = 7500 > 6000 package price) and paid 6000 -> capped at 6000, even.
	res = CalculatePackageSettlement(6, 1, 1500, 6000, 6000)
	if res.SettlementType != "even" || res.ChargeableAmount != 6000 || res.RawUsedListValue != 7500 {
		t.Fatalf("Case 3 capped even mismatch: %+v", res)
	}

	// Case 4: Cancelled before any session used (0 used), paid 2000 TRY -> full 2000 TRY refund.
	res = CalculatePackageSettlement(6, 6, 1500, 6000, 2000)
	if res.SettlementType != "refund" || res.RefundDueToCustomer != 2000 || res.ChargeableAmount != 0 {
		t.Fatalf("Case 4 full refund mismatch: %+v", res)
	}
}
