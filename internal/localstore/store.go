package localstore

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

var (
	ErrNotFound = errors.New("not found")
	ErrConflict = errors.New("already exists")
)

// AuthConfig stores the local desktop password hash & session revocation counter.
type AuthConfig struct {
	SalonName    string `json:"salon_name"`
	PasswordHash string `json:"password_hash"`
	TokenVersion int    `json:"token_version"`
	SessionKey   string `json:"session_key"`
}

// TenantProfile stores salon branding for printable A4 forms.
type TenantProfile struct {
	DisplayName string `json:"display_name"`
	Tagline     string `json:"tagline"`
	Address     string `json:"address"`
	Phone       string `json:"phone"`
	IBAN        string `json:"iban"`
	CourtCity   string `json:"court_city"`
}

// Customer represents a salon client.
type Customer struct {
	ID            uuid.UUID `json:"id"`
	FullName      string    `json:"full_name"`
	Phone         string    `json:"phone"`
	Email         *string   `json:"email,omitempty"`
	SkinTypeNotes string    `json:"skin_type_notes"`
	TCKimlikNo    string    `json:"tc_kimlik_no,omitempty"`
	BirthDate     *string   `json:"birth_date,omitempty"`
	Address       string    `json:"address,omitempty"`
	Occupation    string    `json:"occupation,omitempty"`
	HairType      string    `json:"hair_type,omitempty"`
	SkinConcern   string    `json:"skin_concern,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
}

// Service represents a salon service catalog entry.
type Service struct {
	ID            uuid.UUID `json:"id"`
	Name          string    `json:"name"`
	Category      string    `json:"category"`
	SupportsZones bool      `json:"supports_zones"`
	PricingMode   string    `json:"pricing_mode"`
	DurationMin   int       `json:"duration_min"`
	BufferMin     int       `json:"buffer_min"`
	Price         float64   `json:"price"`
	CreatedAt     time.Time `json:"created_at"`
}

// BodyZone represents an epilation/treatment body zone.
type BodyZone struct {
	ID                      uuid.UUID `json:"id"`
	Name                    string    `json:"name"`
	BodyGroup               string    `json:"body_group"`
	DurationMin             int       `json:"duration_min"`
	Price                   float64   `json:"price"`
	RecommendedIntervalDays int       `json:"recommended_interval_days"`
	CreatedAt               time.Time `json:"created_at"`
}

// Package represents a customer session package.
type Package struct {
	ID                uuid.UUID `json:"id"`
	CustomerID        uuid.UUID `json:"customer_id"`
	ServiceID         uuid.UUID `json:"service_id"`
	ZoneNames         []string  `json:"zone_names"`
	TotalSessions     int       `json:"total_sessions"`
	RemainingSessions int       `json:"remaining_sessions"`
	PackagePrice      float64   `json:"package_price"`
	Status            string    `json:"status"` // active, completed, cancelled_settled
	CreatedAt         time.Time `json:"created_at"`
}

// SessionEvent records a completed 1-click session deduction.
type SessionEvent struct {
	ID          uuid.UUID `json:"id"`
	PackageID   uuid.UUID `json:"package_id"`
	CustomerID  uuid.UUID `json:"customer_id"`
	ServiceName string    `json:"service_name"`
	SessionNo   int       `json:"session_no"`
	TotalSess   int       `json:"total_sessions"`
	ZoneNames   []string  `json:"zone_names"`
	Note        string    `json:"note"`
	PerformedAt time.Time `json:"performed_at"`
}

// Receivable tracks total amount, paid amount, and installment schedule for a package/sale.
type Receivable struct {
	ID             uuid.UUID     `json:"id"`
	CustomerID     uuid.UUID     `json:"customer_id"`
	PackageID      *uuid.UUID    `json:"package_id,omitempty"`
	Description    string        `json:"description"`
	TotalAmount    float64       `json:"total_amount"`
	PaidAmount     float64       `json:"paid_amount"`
	RefundedAmount float64       `json:"refunded_amount"`
	Status         string        `json:"status"` // open, partial, paid, cancelled
	Installments   []Installment `json:"installments"`
	CreatedAt      time.Time     `json:"created_at"`
	UpdatedAt      time.Time     `json:"updated_at"`
}

// Installment tracks one scheduled installment row under a Receivable.
type Installment struct {
	ID            uuid.UUID  `json:"id"`
	ReceivableID  uuid.UUID  `json:"receivable_id"`
	InstallmentNo int        `json:"installment_no"`
	DueDate       string     `json:"due_date"` // YYYY-MM-DD
	Amount        float64    `json:"amount"`
	PaidAmount    float64    `json:"paid_amount"`
	Status        string     `json:"status"` // pending, partial, paid, cancelled
	PaidAt        *time.Time `json:"paid_at,omitempty"`
}

// PaymentSplit records a payment method breakdown.
type PaymentSplit struct {
	Method    string  `json:"method"`
	Amount    float64 `json:"amount"`
	Reference string  `json:"reference,omitempty"`
}

// PaymentTransaction logs a collection or refund event.
type PaymentTransaction struct {
	ID           uuid.UUID      `json:"id"`
	ReceivableID uuid.UUID      `json:"receivable_id"`
	CustomerID   uuid.UUID      `json:"customer_id"`
	TxType       string         `json:"tx_type"` // payment | refund
	TotalAmount  float64        `json:"total_amount"`
	Splits       []PaymentSplit `json:"splits"`
	Note         string         `json:"note"`
	ReceiptName  string         `json:"receipt_name,omitempty"`
	ReceiptMime  string         `json:"receipt_mime,omitempty"`
	ReceiptData  string         `json:"receipt_data,omitempty"`
	CreatedAt    time.Time      `json:"created_at"`
}

// CustomerForm stores a filled/signed salon form (contracts, consents, tracking sheets).
type CustomerForm struct {
	ID                uuid.UUID       `json:"id"`
	CustomerID        uuid.UUID       `json:"customer_id"`
	FormType          string          `json:"form_type"`
	Title             string          `json:"title"`
	Status            string          `json:"status"` // draft | signed
	Payload           json.RawMessage `json:"payload"`
	HandwrittenAck    string          `json:"handwritten_ack"`
	CustomerSignature string          `json:"customer_signature"`
	StaffSignature    string          `json:"staff_signature"`
	SignedAt          *time.Time      `json:"signed_at,omitempty"`
	CreatedAt         time.Time       `json:"created_at"`
	UpdatedAt         time.Time       `json:"updated_at"`
}

// Snapshot is the complete persisted local database state.
type Snapshot struct {
	Version      int                  `json:"version"`
	UpdatedAt    time.Time            `json:"updated_at"`
	Auth         AuthConfig           `json:"auth"`
	Profile      TenantProfile        `json:"profile"`
	Customers    []Customer           `json:"customers"`
	Services     []Service            `json:"services"`
	Zones        []BodyZone           `json:"zones"`
	Packages     []Package            `json:"packages"`
	Sessions     []SessionEvent       `json:"sessions"`
	Receivables  []Receivable         `json:"receivables"`
	Transactions []PaymentTransaction `json:"transactions"`
	Forms        []CustomerForm       `json:"forms"`
}

// Store provides thread-safe atomic JSON file storage with automatic daily backups.
type Store struct {
	mu             sync.RWMutex
	dir            string
	filePath       string
	lastBackupDate string
	data           Snapshot
}

// DefaultDataDir picks a clean, user-visible folder for local salon data.
// Preserves any existing legacy SalonTakip directory so upgrades never lose data.
func DefaultDataDir() (string, error) {
	if custom := strings.TrimSpace(os.Getenv("SALON_DATA_DIR")); custom != "" {
		return custom, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory: %w", err)
	}
	docs := filepath.Join(home, "Documents")
	hasDocs := false
	if info, err := os.Stat(docs); err == nil && info.IsDir() {
		hasDocs = true
	}

	// Preserve existing data if user already ran an earlier SalonTakip build.
	for _, legacy := range []string{filepath.Join(docs, "SalonTakip"), filepath.Join(home, "SalonTakip")} {
		if _, err := os.Stat(filepath.Join(legacy, "salon_data.json")); err == nil {
			return legacy, nil
		}
	}

	if hasDocs {
		return filepath.Join(docs, "MinimalDerma"), nil
	}
	return filepath.Join(home, "MinimalDerma"), nil
}

// Open loads an existing local store from dir or initializes a fresh empty one.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create data directory: %w", err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "backups"), 0o700); err != nil {
		return nil, fmt.Errorf("create backups directory: %w", err)
	}

	fp := filepath.Join(dir, "salon_data.json")
	st := &Store{
		dir:      dir,
		filePath: fp,
		data:     newEmptySnapshot(),
	}

	raw, err := os.ReadFile(fp)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("read local data: %w", err)
		}
		if err := st.saveLocked(); err != nil {
			return nil, err
		}
		return st, nil
	}

	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &st.data); err != nil {
			return nil, fmt.Errorf("parse local data: %w", err)
		}
		st.normalizeLocked()
	}
	st.maybeDailyBackupLocked()
	return st, nil
}

func newEmptySnapshot() Snapshot {
	return Snapshot{
		Version:      1,
		UpdatedAt:    time.Now().UTC(),
		Auth:         AuthConfig{TokenVersion: 1},
		Customers:    []Customer{},
		Services:     []Service{},
		Zones:        []BodyZone{},
		Packages:     []Package{},
		Sessions:     []SessionEvent{},
		Receivables:  []Receivable{},
		Transactions: []PaymentTransaction{},
		Forms:        []CustomerForm{},
	}
}

func (s *Store) normalizeLocked() {
	if s.data.Version == 0 {
		s.data.Version = 1
	}
	if s.data.Auth.TokenVersion <= 0 {
		s.data.Auth.TokenVersion = 1
	}
	if s.data.Customers == nil {
		s.data.Customers = []Customer{}
	}
	if s.data.Services == nil {
		s.data.Services = []Service{}
	}
	if s.data.Zones == nil {
		s.data.Zones = []BodyZone{}
	}
	if s.data.Packages == nil {
		s.data.Packages = []Package{}
	}
	if s.data.Sessions == nil {
		s.data.Sessions = []SessionEvent{}
	}
	if s.data.Receivables == nil {
		s.data.Receivables = []Receivable{}
	}
	if s.data.Transactions == nil {
		s.data.Transactions = []PaymentTransaction{}
	}
	if s.data.Forms == nil {
		s.data.Forms = []CustomerForm{}
	}
}

// Dir returns the absolute data directory path.
func (s *Store) Dir() string {
	return s.dir
}

// Read executes fn under a shared read lock.
func (s *Store) Read(fn func(snap *Snapshot) error) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return fn(&s.data)
}

// Update executes fn under an exclusive write lock and atomically persists changes to disk.
func (s *Store) Update(fn func(snap *Snapshot) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	// Snapshot backup in memory before mutating so failed transactions roll back cleanly.
	prevRaw, err := json.Marshal(&s.data)
	if err != nil {
		return err
	}

	if err := fn(&s.data); err != nil {
		var restored Snapshot
		if uErr := json.Unmarshal(prevRaw, &restored); uErr == nil {
			s.data = restored
			s.normalizeLocked()
		}
		return err
	}

	s.data.UpdatedAt = time.Now().UTC()
	if err := s.saveLocked(); err != nil {
		var restored Snapshot
		if uErr := json.Unmarshal(prevRaw, &restored); uErr == nil {
			s.data = restored
			s.normalizeLocked()
		}
		return err
	}
	s.maybeDailyBackupLocked()
	return nil
}

// ExportBackupJSON returns a clean JSON backup of all business data (excluding local password hash / session key).
func (s *Store) ExportBackupJSON() ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	copySnap := s.data
	copySnap.Auth = AuthConfig{SalonName: s.data.Auth.SalonName}
	return json.MarshalIndent(copySnap, "", "  ")
}

// RestoreBackupJSON replaces business data from a JSON backup while preserving the current local password & session key.
func (s *Store) RestoreBackupJSON(raw []byte) error {
	var incoming Snapshot
	if err := json.Unmarshal(raw, &incoming); err != nil {
		return fmt.Errorf("geçersiz yedek dosyası: %w", err)
	}
	if incoming.Version == 0 && len(incoming.Customers) == 0 && len(incoming.Services) == 0 && len(incoming.Packages) == 0 {
		return errors.New("yedek dosyası boş veya tanınmayan biçimde")
	}

	return s.Update(func(snap *Snapshot) error {
		curAuth := snap.Auth
		if strings.TrimSpace(incoming.Auth.SalonName) != "" && strings.TrimSpace(curAuth.SalonName) == "" {
			curAuth.SalonName = incoming.Auth.SalonName
		}
		incoming.Auth = curAuth
		*snap = incoming
		s.normalizeLocked()
		return nil
	})
}

// Reset wipes all salon data, credentials, and local backup files, returning the
// store to a clean first-run setup state while preserving the session signing key
// and bumping TokenVersion to invalidate all existing sessions.
func (s *Store) Reset() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	sessionKey := s.data.Auth.SessionKey
	nextTokenVer := s.data.Auth.TokenVersion + 1
	if nextTokenVer <= 1 {
		nextTokenVer = 2
	}

	s.data = newEmptySnapshot()
	s.data.Auth.SessionKey = sessionKey
	s.data.Auth.TokenVersion = nextTokenVer
	s.lastBackupDate = ""

	if err := s.saveLocked(); err != nil {
		return err
	}

	// Remove old daily backup snapshots so no previous salon data remains on disk.
	backupDir := filepath.Join(s.dir, "backups")
	if entries, err := os.ReadDir(backupDir); err == nil {
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
				_ = os.Remove(filepath.Join(backupDir, e.Name()))
			}
		}
	}
	return nil
}

func (s *Store) saveLocked() error {
	raw, err := json.MarshalIndent(&s.data, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal local data: %w", err)
	}
	tmpPath := s.filePath + ".tmp"
	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("open temp data file: %w", err)
	}
	if _, err := f.Write(raw); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("write temp data file: %w", err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("sync temp data file: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("close temp data file: %w", err)
	}
	if err := os.Rename(tmpPath, s.filePath); err != nil {
		return fmt.Errorf("commit data file: %w", err)
	}
	return nil
}

func (s *Store) maybeDailyBackupLocked() {
	today := time.Now().Format("2006-01-02")
	if s.lastBackupDate == today {
		return
	}
	backupDir := filepath.Join(s.dir, "backups")
	dst := filepath.Join(backupDir, fmt.Sprintf("salon-yedek-%s.json", today))
	copySnap := s.data
	copySnap.Auth = AuthConfig{SalonName: s.data.Auth.SalonName}
	raw, err := json.MarshalIndent(copySnap, "", "  ")
	if err != nil {
		return
	}
	if err := os.WriteFile(dst, raw, 0o600); err == nil {
		s.lastBackupDate = today
		pruneOldBackups(backupDir, 30)
	}
}

func pruneOldBackups(backupDir string, keep int) {
	entries, err := os.ReadDir(backupDir)
	if err != nil || len(entries) <= keep {
		return
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), "salon-yedek-") && strings.HasSuffix(e.Name(), ".json") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	for len(names) > keep {
		_ = os.Remove(filepath.Join(backupDir, names[0]))
		names = names[1:]
	}
}
