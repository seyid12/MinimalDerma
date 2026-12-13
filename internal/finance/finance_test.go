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

func TestRollbackPaymentFromInstallments_LIFO(t *testing.T) {
	id1, id2, id3 := uuid.New(), uuid.New(), uuid.New()
	// Passed in reverse order (latest paid installment first)
	paidDesc := []Installment{
		{ID: id3, Amount: 1000, PaidAmount: 500, Status: "partial"},
		{ID: id2, Amount: 1000, PaidAmount: 1000, Status: "paid"},
		{ID: id1, Amount: 1000, PaidAmount: 1000, Status: "paid"},
	}

	// Roll back 1200 -> id3 goes 500->0 (pending), id2 goes 1000->300 (partial), id1 untouched
	allocs := RollbackPaymentFromInstallments(1200, paidDesc)
	if len(allocs) != 2 {
		t.Fatalf("expected 2 rolled-back installments, got %+v", allocs)
	}
	if allocs[0].InstallmentID != id3 || allocs[0].NewPaidAmount != 0 || allocs[0].NewStatus != "pending" {
		t.Fatalf("unexpected rollback on id3: %+v", allocs[0])
	}
	if allocs[1].InstallmentID != id2 || allocs[1].NewPaidAmount != 300 || allocs[1].NewStatus != "partial" {
		t.Fatalf("unexpected rollback on id2: %+v", allocs[1])
	}
}

func TestResolveInitialDownPayment_Splits(t *testing.T) {
	// Multi-method split down payment matching explicit down_payment.
	got, err := ResolveInitialDownPayment(10000, 2500, []PaymentSplitInput{
		{Method: MethodCash, Amount: 1000},
		{Method: MethodCreditCard, Amount: 1000},
		{Method: MethodBankTransfer, Amount: 500},
	})
	if err != nil {
		t.Fatalf("expected valid split down payment, got %v", err)
	}
	if got != 2500 {
		t.Fatalf("got %.2f, want 2500.00", got)
	}

	// Inferring down_payment when down_payment == 0.
	got, err = ResolveInitialDownPayment(10000, 0, []PaymentSplitInput{
		{Method: MethodCash, Amount: 600.25},
		{Method: MethodCreditCard, Amount: 399.75},
	})
	if err != nil || got != 1000 {
		t.Fatalf("expected inferred 1000.00, got %.2f (err=%v)", got, err)
	}

	// Reject mismatch between down_payment and splits total.
	if _, err := ResolveInitialDownPayment(10000, 2000, []PaymentSplitInput{
		{Method: MethodCash, Amount: 1000},
		{Method: MethodCreditCard, Amount: 500},
	}); err == nil {
		t.Fatalf("expected validation error on down_payment / splits mismatch")
	}

	// Reject splits exceeding total package price.
	if _, err := ResolveInitialDownPayment(1000, 1200, []PaymentSplitInput{
		{Method: MethodCash, Amount: 700},
		{Method: MethodBankTransfer, Amount: 500},
	}); err == nil {
		t.Fatalf("expected overpayment error when splits exceed total price")
	}
}

func TestCalculateBundleItemSettlement_PartialAndSequential(t *testing.T) {
	// Bundle: Item1 (8000, 8s, 2 used @ 1200 = 2400) + Item2 (4000) + Product (1000) = 13000 total.
	// Paid 6000 so far, 1 active sibling remains -> newTotal = 5000 + 2400 = 7400 -> rebalance 1400 remaining!
	p1 := CalculateBundleItemSettlement(8, 6, 1200, 8000, 13000, 6000, 1)
	if p1.SettlementType != "rebalance" || p1.BundleOtherItemsTotal != 5000 || p1.BundleNewTotal != 7400 || p1.BalanceDueFromCustomer != 1400 {
		t.Fatalf("Case 1 rebalance mismatch: %+v", p1)
	}

	// Same bundle, customer already paid 10000 -> newTotal = 7400 -> refund 2600!
	p2 := CalculateBundleItemSettlement(8, 6, 1200, 8000, 13000, 10000, 1)
	if p2.SettlementType != "refund" || p2.RefundDueToCustomer != 2600 || p2.BundleNewTotal != 7400 {
		t.Fatalf("Case 2 refund mismatch: %+v", p2)
	}

	// Sequential cancellation: Item2 (4000, 4s, 1 used @ 1000 = 1000) cancelled later when bundleOldTotal = 7400, paid = 6000, 0 active siblings left!
	// otherItems = 7400 - 4000 = 3400 (Item1 2400 + Product 1000); newTotal = 4400 -> refund 1600!
	p3 := CalculateBundleItemSettlement(4, 3, 1000, 4000, 7400, 6000, 0)
	if p3.SettlementType != "refund" || p3.BundleOtherItemsTotal != 3400 || p3.BundleNewTotal != 4400 || p3.RefundDueToCustomer != 1600 {
		t.Fatalf("Case 3 sequential refund mismatch: %+v", p3)
	}

	// Last item cancelled with underpayment -> balance_due (not rebalance)!
	p4 := CalculateBundleItemSettlement(4, 3, 1000, 4000, 7400, 3000, 0)
	if p4.SettlementType != "balance_due" || p4.BundleNewTotal != 4400 || p4.BalanceDueFromCustomer != 1400 {
		t.Fatalf("Case 4 last-item balance_due mismatch: %+v", p4)
	}
}
