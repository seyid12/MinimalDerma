package localstore

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestStorePersistenceRollbackAndBackup(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}

	custID := uuid.New()
	if err := st.Update(func(snap *Snapshot) error {
		snap.Auth.SalonName = "Test Salon"
		snap.Auth.PasswordHash = "$2a$12$fakehash"
		snap.Customers = append(snap.Customers, Customer{
			ID:        custID,
			FullName:  "Ayşe Yılmaz",
			Phone:     "+905551234567",
			CreatedAt: time.Now().UTC(),
		})
		return nil
	}); err != nil {
		t.Fatalf("Update failed: %v", err)
	}

	// Verify rollback on error leaves state untouched.
	errBoom := errors.New("boom")
	if err := st.Update(func(snap *Snapshot) error {
		snap.Customers = nil
		return errBoom
	}); !errors.Is(err, errBoom) {
		t.Fatalf("expected boom error, got %v", err)
	}

	// Re-open from disk and confirm customer survived atomically.
	st2, err := Open(dir)
	if err != nil {
		t.Fatalf("re-open failed: %v", err)
	}
	var count int
	_ = st2.Read(func(snap *Snapshot) error {
		count = len(snap.Customers)
		return nil
	})
	if count != 1 {
		t.Fatalf("expected 1 persisted customer, got %d", count)
	}

	// Verify backup export redacts password hash and restores cleanly.
	bkp, err := st2.ExportBackupJSON()
	if err != nil {
		t.Fatalf("ExportBackupJSON failed: %v", err)
	}
	if strings.Contains(string(bkp), "$2a$12$fakehash") {
		t.Fatal("backup JSON must not leak password hash")
	}

	// Wipe customers then restore backup, confirming local password hash is preserved.
	_ = st2.Update(func(snap *Snapshot) error {
		snap.Customers = nil
		return nil
	})
	if err := st2.RestoreBackupJSON(bkp); err != nil {
		t.Fatalf("RestoreBackupJSON failed: %v", err)
	}
	_ = st2.Read(func(snap *Snapshot) error {
		if len(snap.Customers) != 1 || snap.Customers[0].ID != custID {
			t.Fatalf("expected restored customer, got %+v", snap.Customers)
		}
		if snap.Auth.PasswordHash != "$2a$12$fakehash" {
			t.Fatalf("expected local password hash preserved, got %q", snap.Auth.PasswordHash)
		}
		return nil
	})

	// Verify automatic daily backup file created.
	entries, err := os.ReadDir(filepath.Join(dir, "backups"))
	if err != nil || len(entries) == 0 {
		t.Fatalf("expected daily backup in backups/, err=%v entries=%d", err, len(entries))
	}
}
