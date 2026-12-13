package finance

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
)

// PaymentMethod enumerates supported split payment channels.
type PaymentMethod string

const (
	MethodCash         PaymentMethod = "cash"
	MethodCreditCard   PaymentMethod = "credit_card"
	MethodBankTransfer PaymentMethod = "bank_transfer"
	MethodGiftCard     PaymentMethod = "gift_card"
)

// IsValid verifies a supported payment method.
func (m PaymentMethod) IsValid() bool {
	switch m {
	case MethodCash, MethodCreditCard, MethodBankTransfer, MethodGiftCard:
		return true
	default:
		return false
	}
}

// Domain errors for clean HTTP mapping.
var (
	ErrNotFound            = errors.New("record not found")
	ErrValidation          = errors.New("validation error")
	ErrOverpayment         = errors.New("payment exceeds remaining balance")
	ErrAlreadySettled      = errors.New("package is already cancelled or settled")
	ErrReceivableNotActive = errors.New("receivable is already paid or closed")
)

// Round2 rounds monetary values to 2 decimal places (kuruş precision).
func Round2(v float64) float64 {
	return math.Round(v*100) / 100
}

func toCents(v float64) int64 {
	return int64(math.Round(v * 100))
}

func fromCents(c int64) float64 {
	return float64(c) / 100.0
}

// PaymentSplitInput represents a single leg of a multi-method split payment.
type PaymentSplitInput struct {
	Method    PaymentMethod `json:"method"`
	Amount    float64       `json:"amount"`
	Reference string        `json:"reference,omitempty"`
}

// ValidateSplits ensures all split lines have valid methods and positive amounts,
// returning their exact summed total.
func ValidateSplits(splits []PaymentSplitInput) (float64, error) {
	if len(splits) == 0 {
		return 0, fmt.Errorf("%w: at least one payment split is required", ErrValidation)
	}
	var sumCents int64
	for i, sp := range splits {
		if !sp.Method.IsValid() {
			return 0, fmt.Errorf("%w: split[%d] invalid method %q (allowed: cash, credit_card, bank_transfer, gift_card)", ErrValidation, i, sp.Method)
		}
		c := toCents(sp.Amount)
		if c <= 0 {
			return 0, fmt.Errorf("%w: split[%d] amount must be > 0", ErrValidation, i)
		}
		sumCents += c
	}
	return fromCents(sumCents), nil
}

// ResolveInitialDownPayment validates initial_splits against totalAmount and downPayment,
// ensuring the recorded down payment schedule matches the collected split total exactly.
func ResolveInitialDownPayment(totalAmount, downPayment float64, initialSplits []PaymentSplitInput) (float64, error) {
	if len(initialSplits) == 0 {
		return Round2(downPayment), nil
	}
	splitTotal, err := ValidateSplits(initialSplits)
	if err != nil {
		return 0, err
	}
	if toCents(splitTotal) > toCents(totalAmount) {
		return 0, fmt.Errorf("%w: peşinat toplamı paket tutarını aşamaz", ErrOverpayment)
	}
	if toCents(downPayment) == 0 {
		return splitTotal, nil
	}
	if toCents(downPayment) != toCents(splitTotal) {
		return 0, fmt.Errorf("%w: peşinat tutarı (%.2f) ile parçalı ödeme toplamı (%.2f) eşleşmelidir", ErrValidation, downPayment, splitTotal)
	}
	return splitTotal, nil
}

// PlannedInstallment is a generated installment row prior to persistence.
type PlannedInstallment struct {
	InstallmentNo int
	DueDate       time.Time
	Amount        float64
}

// BuildInstallmentSchedule constructs an exact kuruş-accurate payment schedule:
// optional down payment on startDate plus N remaining installments spaced by intervalDays.
func BuildInstallmentSchedule(
	totalAmount float64,
	downPayment float64,
	installmentCount int,
	startDate time.Time,
	firstDueDate time.Time,
	intervalDays int,
) ([]PlannedInstallment, error) {
	totalCents := toCents(totalAmount)
	downCents := toCents(downPayment)
	if totalCents <= 0 {
		return nil, fmt.Errorf("%w: total_amount must be > 0", ErrValidation)
	}
	if downCents < 0 || downCents > totalCents {
		return nil, fmt.Errorf("%w: down_payment must be between 0 and total_amount", ErrValidation)
	}
	if intervalDays <= 0 {
		intervalDays = 30
	}
	if startDate.IsZero() {
		startDate = time.Now().UTC()
	}
	if firstDueDate.IsZero() {
		firstDueDate = startDate.AddDate(0, 0, intervalDays)
	}

	remainingCents := totalCents - downCents
	schedule := make([]PlannedInstallment, 0, installmentCount+1)
	seq := 1

	if downCents > 0 {
		schedule = append(schedule, PlannedInstallment{
			InstallmentNo: seq,
			DueDate:       startDate,
			Amount:        fromCents(downCents),
		})
		seq++
	}

	if remainingCents > 0 {
		if installmentCount <= 0 {
			installmentCount = 1
		}
		base := remainingCents / int64(installmentCount)
		rem := remainingCents % int64(installmentCount)
		for i := 0; i < installmentCount; i++ {
			amt := base
			if i == installmentCount-1 {
				amt += rem
			}
			due := firstDueDate.AddDate(0, 0, i*intervalDays)
			schedule = append(schedule, PlannedInstallment{
				InstallmentNo: seq,
				DueDate:       due,
				Amount:        fromCents(amt),
			})
			seq++
		}
	}

	return schedule, nil
}

// Installment represents a stored installment line on a receivable.
type Installment struct {
	ID            uuid.UUID  `json:"id"`
	ReceivableID  uuid.UUID  `json:"receivable_id"`
	InstallmentNo int        `json:"installment_no"`
	DueDate       string     `json:"due_date"` // YYYY-MM-DD
	Amount        float64    `json:"amount"`
	PaidAmount    float64    `json:"paid_amount"`
	Remaining     float64    `json:"remaining"`
	Status        string     `json:"status"` // pending, partial, paid, cancelled
	IsOverdue     bool       `json:"is_overdue"`
	PaidAt        *time.Time `json:"paid_at,omitempty"`
}

// InstallmentAllocation describes how much of a collection goes to an installment.
type InstallmentAllocation struct {
	InstallmentID uuid.UUID
	NewPaidAmount float64
	NewStatus     string
}

// AllocatePaymentToInstallments distributes paymentAmount FIFO across open installments.
func AllocatePaymentToInstallments(paymentAmount float64, open []Installment) []InstallmentAllocation {
	leftCents := toCents(paymentAmount)
	allocs := make([]InstallmentAllocation, 0, len(open))

	for _, inst := range open {
		if leftCents <= 0 {
			break
		}
		needCents := toCents(inst.Amount) - toCents(inst.PaidAmount)
		if needCents <= 0 {
			continue
		}
		apply := needCents
		if leftCents < apply {
			apply = leftCents
		}
		newPaidCents := toCents(inst.PaidAmount) + apply
		status := "partial"
		if newPaidCents >= toCents(inst.Amount) {
			status = "paid"
		}
		allocs = append(allocs, InstallmentAllocation{
			InstallmentID: inst.ID,
			NewPaidAmount: fromCents(newPaidCents),
			NewStatus:     status,
		})
		leftCents -= apply
	}
	return allocs
}

// RollbackPaymentFromInstallments reverses a payment/refund amount LIFO across installments
// that currently have paid_amount > 0 (caller passes installments ordered newest/last first).
func RollbackPaymentFromInstallments(amount float64, paidInstsDesc []Installment) []InstallmentAllocation {
	leftCents := toCents(amount)
	if leftCents <= 0 {
		return nil
	}
	allocs := make([]InstallmentAllocation, 0, len(paidInstsDesc))
	for _, inst := range paidInstsDesc {
		if leftCents <= 0 {
			break
		}
		paidCents := toCents(inst.PaidAmount)
		if paidCents <= 0 {
			continue
		}
		reduce := paidCents
		if leftCents < reduce {
			reduce = leftCents
		}
		newPaidCents := paidCents - reduce
		status := "pending"
		if newPaidCents >= toCents(inst.Amount) {
			status = "paid"
		} else if newPaidCents > 0 {
			status = "partial"
		}
		allocs = append(allocs, InstallmentAllocation{
			InstallmentID: inst.ID,
			NewPaidAmount: fromCents(newPaidCents),
			NewStatus:     status,
		})
		leftCents -= reduce
	}
	return allocs
}

// RebalancedInstallment describes the updated amount/status (or deletion) of an
// open installment after a package price change.
type RebalancedInstallment struct {
	InstallmentID uuid.UUID
	NewAmount     float64
	NewStatus     string // pending | partial | paid
	Delete        bool
}

// RebalanceOpenInstallments redistributes (newTotal - netPaid) evenly in cents
// across open (pending/partial) installments so every open installment keeps
// amount >= paid_amount and the total remaining matches newTotal - netPaid exactly.
// If newTotal < netPaid, ErrValidation is returned.
// If remaining > 0 and there are zero open installments, needsExtraAmount > 0 is returned.
func RebalanceOpenInstallments(newTotal, netPaid float64, open []Installment) (updates []RebalancedInstallment, needsExtraAmount float64, err error) {
	newTotalCents := toCents(newTotal)
	netPaidCents := toCents(netPaid)
	if newTotalCents < netPaidCents {
		return nil, 0, fmt.Errorf("%w: paket fiyatı şimdiye kadar ödenen tutardan (%.2f ₺) düşük olamaz", ErrValidation, fromCents(netPaidCents))
	}

	remNeededCents := newTotalCents - netPaidCents
	if len(open) == 0 {
		if remNeededCents > 0 {
			return nil, fromCents(remNeededCents), nil
		}
		return nil, 0, nil
	}

	updates = make([]RebalancedInstallment, 0, len(open))
	if remNeededCents == 0 {
		for _, inst := range open {
			paidCents := toCents(inst.PaidAmount)
			if paidCents > 0 {
				updates = append(updates, RebalancedInstallment{
					InstallmentID: inst.ID,
					NewAmount:     fromCents(paidCents),
					NewStatus:     "paid",
				})
			} else {
				updates = append(updates, RebalancedInstallment{
					InstallmentID: inst.ID,
					Delete:        true,
				})
			}
		}
		return updates, 0, nil
	}

	n := int64(len(open))
	baseRem := remNeededCents / n
	leftover := remNeededCents % n

	for i, inst := range open {
		addRem := baseRem
		if int64(i) == n-1 {
			addRem += leftover
		}
		paidCents := toCents(inst.PaidAmount)
		newAmtCents := paidCents + addRem
		if newAmtCents <= 0 {
			updates = append(updates, RebalancedInstallment{
				InstallmentID: inst.ID,
				Delete:        true,
			})
			continue
		}
		st := "pending"
		if paidCents >= newAmtCents {
			st = "paid"
		} else if paidCents > 0 {
			st = "partial"
		}
		updates = append(updates, RebalancedInstallment{
			InstallmentID: inst.ID,
			NewAmount:     fromCents(newAmtCents),
			NewStatus:     st,
		})
	}
	return updates, 0, nil
}

// SettlementPreview contains exact cancellation / refund / offset math when a customer
// abandons a package mid-way.
type SettlementPreview struct {
	PackageID              uuid.UUID  `json:"package_id"`
	BundleID               *uuid.UUID `json:"bundle_id,omitempty"`
	IsBundleItem           bool       `json:"is_bundle_item,omitempty"`
	BundleActiveSiblings   int        `json:"bundle_active_siblings,omitempty"`
	BundleOtherItemsTotal  float64    `json:"bundle_other_items_total,omitempty"`
	BundleOldTotal         float64    `json:"bundle_old_total,omitempty"`
	BundleNewTotal         float64    `json:"bundle_new_total,omitempty"`
	ReceivableID           *uuid.UUID `json:"receivable_id,omitempty"`
	CustomerID             uuid.UUID  `json:"customer_id"`
	CustomerName           string     `json:"customer_name"`
	ServiceName            string     `json:"service_name"`
	PackageStatus          string     `json:"package_status"`
	TotalSessions          int        `json:"total_sessions"`
	UsedSessions           int        `json:"used_sessions"`
	RemainingSessions      int        `json:"remaining_sessions"`
	PackagePrice           float64    `json:"package_price"`
	UnitListPrice          float64    `json:"unit_list_price"`
	RawUsedListValue       float64    `json:"raw_used_list_value"`
	ChargeableAmount       float64    `json:"chargeable_amount"`
	NetPaidAmount          float64    `json:"net_paid_amount"`
	RefundDueToCustomer    float64    `json:"refund_due_to_customer"`
	BalanceDueFromCustomer float64    `json:"balance_due_from_customer"`
	SettlementType         string     `json:"settlement_type"` // "refund", "balance_due", "rebalance", "even"
}

// BundleSettlementItemPreview represents one service line inside a full-bundle cancellation settlement.
type BundleSettlementItemPreview struct {
	PackageID         uuid.UUID `json:"package_id"`
	ServiceName       string    `json:"service_name"`
	SubType           string    `json:"sub_type,omitempty"`
	PackageStatus     string    `json:"package_status"`
	TotalSessions     int       `json:"total_sessions"`
	UsedSessions      int       `json:"used_sessions"`
	RemainingSessions int       `json:"remaining_sessions"`
	PackagePrice      float64   `json:"package_price"`
	UnitListPrice     float64   `json:"unit_list_price"`
	RawUsedListValue  float64   `json:"raw_used_list_value"`
	ChargeableAmount  float64   `json:"chargeable_amount"`
}

// BundleSettlementPreview contains full-bundle cancellation / refund / offset math.
type BundleSettlementPreview struct {
	BundleID               uuid.UUID                     `json:"bundle_id"`
	ReceivableID           *uuid.UUID                    `json:"receivable_id,omitempty"`
	CustomerID             uuid.UUID                     `json:"customer_id"`
	CustomerName           string                        `json:"customer_name"`
	Items                  []BundleSettlementItemPreview `json:"items"`
	ProductsTotal          float64                       `json:"products_total"`
	IncludeProductsCharge  bool                          `json:"include_products_charge"`
	PriorSettledTotal      float64                       `json:"prior_settled_total"`
	BundleOldTotal         float64                       `json:"bundle_old_total"`
	TotalChargeableAmount  float64                       `json:"total_chargeable_amount"`
	NetPaidAmount          float64                       `json:"net_paid_amount"`
	RefundDueToCustomer    float64                       `json:"refund_due_to_customer"`
	BalanceDueFromCustomer float64                       `json:"balance_due_from_customer"`
	SettlementType         string                        `json:"settlement_type"` // "refund", "balance_due", "even"
}

// BundleSettlementOverride overrides unit list price for a single package inside a bundle settlement.
type BundleSettlementOverride struct {
	PackageID     uuid.UUID `json:"package_id"`
	UnitListPrice float64   `json:"unit_list_price"`
}

// SettleCancelBundleInput confirms full cancellation and refund/balance settlement of a multi-service bundle.
type SettleCancelBundleInput struct {
	ItemOverrides         []BundleSettlementOverride `json:"item_overrides,omitempty"`
	IncludeProductsCharge *bool                      `json:"include_products_charge,omitempty"`
	RefundMethod          PaymentMethod              `json:"refund_method,omitempty"`
	IssueRefundNow        bool                       `json:"issue_refund_now"`
	BalanceSplits         []PaymentSplitInput        `json:"balance_splits,omitempty"`
	Note                  string                     `json:"note,omitempty"`
}

// CalculatePackageSettlement computes used_sessions * unit_list_price (capped at package_price
// when package_price > 0) compared against net_paid_amount.
func CalculatePackageSettlement(
	totalSessions, remainingSessions int,
	unitListPrice, packagePrice, netPaid float64,
) SettlementPreview {
	used := totalSessions - remainingSessions
	if used < 0 {
		used = 0
	}

	rawUsedCents := int64(used) * toCents(unitListPrice)
	chargeableCents := rawUsedCents
	pkgCents := toCents(packagePrice)
	if pkgCents > 0 && chargeableCents > pkgCents {
		chargeableCents = pkgCents
	}

	paidCents := toCents(netPaid)
	diffCents := paidCents - chargeableCents

	out := SettlementPreview{
		TotalSessions:     totalSessions,
		UsedSessions:      used,
		RemainingSessions: remainingSessions,
		PackagePrice:      fromCents(pkgCents),
		UnitListPrice:     fromCents(toCents(unitListPrice)),
		RawUsedListValue:  fromCents(rawUsedCents),
		ChargeableAmount:  fromCents(chargeableCents),
		NetPaidAmount:     fromCents(paidCents),
		SettlementType:    "even",
	}

	if diffCents > 0 {
		out.RefundDueToCustomer = fromCents(diffCents)
		out.SettlementType = "refund"
	} else if diffCents < 0 {
		out.BalanceDueFromCustomer = fromCents(-diffCents)
		out.SettlementType = "balance_due"
	}
	return out
}

// CalculateBundleItemSettlement computes exact settlement math when cancelling ONE service item
// inside a multi-service bundle that shares a single receivable.
func CalculateBundleItemSettlement(
	totalSessions, remainingSessions int,
	unitListPrice, itemPackagePrice float64,
	bundleOldTotal, netPaid float64,
	activeSiblings int,
) SettlementPreview {
	used := totalSessions - remainingSessions
	if used < 0 {
		used = 0
	}

	rawUsedCents := int64(used) * toCents(unitListPrice)
	chargeableCents := rawUsedCents
	pkgCents := toCents(itemPackagePrice)
	if pkgCents > 0 && chargeableCents > pkgCents {
		chargeableCents = pkgCents
	}

	oldTotalCents := toCents(bundleOldTotal)
	otherItemsCents := oldTotalCents - pkgCents
	if otherItemsCents < 0 {
		otherItemsCents = 0
	}
	newTotalCents := otherItemsCents + chargeableCents

	paidCents := toCents(netPaid)
	diffCents := paidCents - newTotalCents

	out := SettlementPreview{
		IsBundleItem:          true,
		BundleActiveSiblings:  activeSiblings,
		BundleOtherItemsTotal: fromCents(otherItemsCents),
		BundleOldTotal:        fromCents(oldTotalCents),
		BundleNewTotal:        fromCents(newTotalCents),
		TotalSessions:         totalSessions,
		UsedSessions:          used,
		RemainingSessions:     remainingSessions,
		PackagePrice:          fromCents(pkgCents),
		UnitListPrice:         fromCents(toCents(unitListPrice)),
		RawUsedListValue:      fromCents(rawUsedCents),
		ChargeableAmount:      fromCents(chargeableCents),
		NetPaidAmount:         fromCents(paidCents),
		SettlementType:        "even",
	}

	if diffCents > 0 {
		out.RefundDueToCustomer = fromCents(diffCents)
		out.SettlementType = "refund"
	} else if diffCents < 0 {
		out.BalanceDueFromCustomer = fromCents(-diffCents)
		if activeSiblings > 0 {
			out.SettlementType = "rebalance"
		} else {
			out.SettlementType = "balance_due"
		}
	}
	return out
}

// ============================================================================
// Request & Response DTOs
// ============================================================================

// PackageSaleItemInput represents one service line inside a single- or multi-service package sale.
type PackageSaleItemInput struct {
	ServiceID         uuid.UUID `json:"service_id"`
	SubType           string    `json:"sub_type,omitempty"`
	TotalSessions     int       `json:"total_sessions"`
	PackagePrice      float64   `json:"package_price"`
	ZoneNames         []string  `json:"zone_names,omitempty"`
	AssignedStaffName string    `json:"assigned_staff_name,omitempty"`
}

// ProductSaleItem represents a retail product included inside a package sale.
type ProductSaleItem struct {
	Name       string  `json:"name"`
	Qty        int     `json:"qty"`
	UnitPrice  float64 `json:"unit_price"`
	TotalPrice float64 `json:"total_price"`
}

// NormalizeProductItems trims names, enforces qty >= 1 & non-negative prices, and computes grand total.
func NormalizeProductItems(in []ProductSaleItem) ([]ProductSaleItem, float64) {
	if len(in) == 0 {
		return []ProductSaleItem{}, 0
	}
	out := make([]ProductSaleItem, 0, len(in))
	var sumCents int64
	for _, raw := range in {
		name := strings.TrimSpace(raw.Name)
		if name == "" {
			continue
		}
		qty := raw.Qty
		if qty <= 0 {
			qty = 1
		}
		unit := Round2(math.Max(0, raw.UnitPrice))
		line := Round2(unit * float64(qty))
		if unit <= 0 && raw.TotalPrice > 0 {
			line = Round2(raw.TotalPrice)
			unit = Round2(line / float64(qty))
		}
		sumCents += toCents(line)
		out = append(out, ProductSaleItem{
			Name:       name,
			Qty:        qty,
			UnitPrice:  unit,
			TotalPrice: line,
		})
	}
	return out, fromCents(sumCents)
}

// UnmarshalProductItems safely decodes JSONB product_items column.
func UnmarshalProductItems(raw []byte) []ProductSaleItem {
	if len(raw) == 0 {
		return []ProductSaleItem{}
	}
	var out []ProductSaleItem
	if err := json.Unmarshal(raw, &out); err != nil || out == nil {
		return []ProductSaleItem{}
	}
	return out
}

// FormatProductItemsDescription formats product items for receivable descriptions.
func FormatProductItemsDescription(items []ProductSaleItem) string {
	if len(items) == 0 {
		return ""
	}
	parts := make([]string, 0, len(items))
	for _, it := range items {
		if it.Qty > 1 {
			parts = append(parts, fmt.Sprintf("%s × %d", it.Name, it.Qty))
		} else {
			parts = append(parts, it.Name)
		}
	}
	return "Ürün: " + strings.Join(parts, " + ")
}

// PackageSaleInput creates one or more packages + a single unified receivable + installment schedule + optional initial payment.
type PackageSaleInput struct {
	CustomerID       uuid.UUID              `json:"customer_id"`
	ServiceID        uuid.UUID              `json:"service_id,omitempty"`
	SubType          string                 `json:"sub_type,omitempty"`
	TotalSessions    int                    `json:"total_sessions,omitempty"`
	PackagePrice      float64                `json:"package_price,omitempty"`
	ZoneNames         []string               `json:"zone_names,omitempty"`
	AssignedStaffName string                 `json:"assigned_staff_name,omitempty"`
	Items             []PackageSaleItemInput `json:"items,omitempty"`
	ProductItems     []ProductSaleItem      `json:"product_items,omitempty"`
	DownPayment      float64                `json:"down_payment"`
	InstallmentCount int                    `json:"installment_count"`
	FirstDueDate     string                 `json:"first_due_date,omitempty"` // YYYY-MM-DD
	IntervalDays     int                    `json:"interval_days,omitempty"`
	InitialSplits    []PaymentSplitInput    `json:"initial_splits,omitempty"`
	Note             string                 `json:"note,omitempty"`
	ReceiptName      string                 `json:"receipt_name,omitempty"`
	ReceiptData      string                 `json:"receipt_data,omitempty"`
}

// NormalizedItems returns the list of service items in this package sale,
// falling back to the legacy single-service fields when Items is empty.
func (in PackageSaleInput) NormalizedItems() []PackageSaleItemInput {
	if len(in.Items) > 0 {
		return in.Items
	}
	if in.ServiceID == uuid.Nil && in.TotalSessions == 0 {
		return nil
	}
	return []PackageSaleItemInput{
		{
			ServiceID:         in.ServiceID,
			SubType:           in.SubType,
			TotalSessions:     in.TotalSessions,
			PackagePrice:      in.PackagePrice,
			ZoneNames:         in.ZoneNames,
			AssignedStaffName: in.AssignedStaffName,
		},
	}
}

// ReceivableInput creates a standalone customer debt (e.g., single-session or product).
type ReceivableInput struct {
	CustomerID       uuid.UUID           `json:"customer_id"`
	AppointmentID    *uuid.UUID          `json:"appointment_id,omitempty"`
	Description      string              `json:"description"`
	TotalAmount      float64             `json:"total_amount"`
	ProductItems     []ProductSaleItem   `json:"product_items,omitempty"`
	DownPayment      float64             `json:"down_payment"`
	InstallmentCount int                 `json:"installment_count"`
	FirstDueDate     string              `json:"first_due_date,omitempty"`
	IntervalDays     int                 `json:"interval_days,omitempty"`
	InitialSplits    []PaymentSplitInput `json:"initial_splits,omitempty"`
	Note             string              `json:"note,omitempty"`
	ReceiptName      string              `json:"receipt_name,omitempty"`
	ReceiptData      string              `json:"receipt_data,omitempty"`
}

// RecordPaymentInput posts a split multi-method collection against an existing receivable.
type RecordPaymentInput struct {
	ReceivableID uuid.UUID           `json:"receivable_id"`
	Splits       []PaymentSplitInput `json:"splits"`
	Note         string              `json:"note,omitempty"`
	ReceiptName  string              `json:"receipt_name,omitempty"`
	ReceiptData  string              `json:"receipt_data,omitempty"`
}

// UploadReceiptInput attaches or replaces a bank transfer receipt on an existing payment.
type UploadReceiptInput struct {
	FileName string `json:"file_name,omitempty"`
	DataURL  string `json:"data_url"`
}

// PaymentReceiptDTO returns an attached bank transfer receipt.
type PaymentReceiptDTO struct {
	TransactionID uuid.UUID `json:"transaction_id"`
	FileName      string    `json:"file_name"`
	MimeType      string    `json:"mime_type"`
	DataURL       string    `json:"data_url"`
	CreatedAt     time.Time `json:"created_at"`
}

// SettleCancelPackageInput confirms cancellation and refund/balance settlement of a package.
type SettleCancelPackageInput struct {
	OverrideUnitListPrice *float64            `json:"override_unit_list_price,omitempty"`
	RefundMethod          PaymentMethod       `json:"refund_method,omitempty"` // required when refund_due > 0 & issue_refund=true
	IssueRefundNow        bool                `json:"issue_refund_now"`
	BalanceSplits         []PaymentSplitInput `json:"balance_splits,omitempty"` // optional immediate payment if balance_due > 0
	Note                  string              `json:"note,omitempty"`
}

// ReceivableDTO is a full cari account entry with its installment schedule.
type ReceivableDTO struct {
	ID               uuid.UUID     `json:"id"`
	CustomerID       uuid.UUID     `json:"customer_id"`
	CustomerName     string        `json:"customer_name"`
	PackageID        *uuid.UUID    `json:"package_id,omitempty"`
	BundleID         *uuid.UUID    `json:"bundle_id,omitempty"`
	PackageIDs       []uuid.UUID   `json:"package_ids,omitempty"`
	AppointmentID    *uuid.UUID    `json:"appointment_id,omitempty"`
	Description      string        `json:"description"`
	TotalAmount      float64       `json:"total_amount"`
	PaidAmount       float64       `json:"paid_amount"`
	RefundedAmount   float64       `json:"refunded_amount"`
	RemainingBalance float64       `json:"remaining_balance"`
	Status           string            `json:"status"`
	CreatedAt        time.Time         `json:"created_at"`
	ProductItems     []ProductSaleItem `json:"product_items,omitempty"`
	Installments     []Installment     `json:"installments"`
}

// PaymentSplitDTO represents a stored split leg.
type PaymentSplitDTO struct {
	Method    PaymentMethod `json:"method"`
	Amount    float64       `json:"amount"`
	Reference string        `json:"reference,omitempty"`
}

// RefundPaymentInput records a partial or full refund against an existing collection transaction.
type RefundPaymentInput struct {
	Amount float64       `json:"amount"`
	Method PaymentMethod `json:"method"`
	Note   string        `json:"note,omitempty"`
}

// PaymentTransactionDTO represents a recorded cash register entry.
type PaymentTransactionDTO struct {
	ID           uuid.UUID         `json:"id"`
	ReceivableID uuid.UUID         `json:"receivable_id"`
	CustomerID   uuid.UUID         `json:"customer_id"`
	CustomerName string            `json:"customer_name"`
	TxType       string            `json:"tx_type"` // collection | refund
	TotalAmount  float64           `json:"total_amount"`
	Note         string            `json:"note"`
	HasReceipt   bool              `json:"has_receipt"`
	ReceiptName  string            `json:"receipt_name,omitempty"`
	CreatedAt    time.Time         `json:"created_at"`
	Splits       []PaymentSplitDTO `json:"splits"`
}

// CustomerLedgerDTO summarizes a customer's complete financial standing.
type CustomerLedgerDTO struct {
	CustomerID       uuid.UUID               `json:"customer_id"`
	CustomerName     string                  `json:"customer_name"`
	TotalDebt        float64                 `json:"total_debt"`
	TotalPaid        float64                 `json:"total_paid"`
	TotalRefunded    float64                 `json:"total_refunded"`
	RemainingBalance float64                 `json:"remaining_balance"`
	OverdueAmount    float64                 `json:"overdue_amount"`
	Receivables      []ReceivableDTO         `json:"receivables"`
	Transactions     []PaymentTransactionDTO `json:"transactions"`
}

// MethodSummary breaks down collections, refunds, and net cash per payment method.
type MethodSummary struct {
	Method      PaymentMethod `json:"method"`
	Collections float64       `json:"collections"`
	Refunds     float64       `json:"refunds"`
	Net         float64       `json:"net"`
}

// CashRegisterReport summarizes cash flow and open receivables for a date range.
type CashRegisterReport struct {
	FromDate             string                  `json:"from_date"`
	ToDate               string                  `json:"to_date"`
	Timezone             string                  `json:"timezone"`
	TotalCollections     float64                 `json:"total_collections"`
	TotalRefunds         float64                 `json:"total_refunds"`
	NetCashIn            float64                 `json:"net_cash_in"`
	TotalOpenReceivables float64                 `json:"total_open_receivables"`
	TotalOverdueAmount   float64                 `json:"total_overdue_amount"`
	ByMethod             []MethodSummary         `json:"by_method"`
	RecentTransactions   []PaymentTransactionDTO `json:"recent_transactions"`
}
