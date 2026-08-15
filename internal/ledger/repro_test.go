package ledger

import (
	"errors"
	"testing"
	"time"
)

// TestFailedSpendAcrossMultipleBatchesIsAtomic verifies that a spend which
// exceeds the total of several batches leaves every batch, the balance and the
// transaction history untouched. This is the regression test for the bug where
// an 11-point spend on an account holding 10 points across multiple batches
// drained all batches to zero while still returning ErrInsufficient.
func TestFailedSpendAcrossMultipleBatchesIsAtomic(t *testing.T) {
	value := New(&fakeClock{now: time.Date(2032, 1, 1, 0, 0, 0, 0, time.UTC)})
	_, _ = value.Credit("member", "grant-a", "event", 4, nil)
	_, _ = value.Credit("member", "grant-b", "event", 6, nil)
	if got := value.Balance("member"); got != 10 {
		t.Fatalf("initial balance = %d, want 10", got)
	}
	if _, err := value.Spend("member", "too-large", 11); !errors.Is(err, ErrInsufficient) {
		t.Fatalf("error = %v, want ErrInsufficient", err)
	}
	if got := value.Balance("member"); got != 10 {
		t.Fatalf("balance after failed spend = %d, want 10", got)
	}
	// The original 10 points must remain usable.
	if _, err := value.Spend("member", "reuse", 10); err != nil {
		t.Fatalf("reuse spend error = %v", err)
	}
	if got := value.Balance("member"); got != 0 {
		t.Fatalf("balance after reuse = %d, want 0", got)
	}
	// No spend transaction should have been recorded for the failed attempt.
	items, total, err := value.Transactions("member", 0, 100)
	if err != nil || total != 3 || len(items) != 3 {
		t.Fatalf("transactions = %d/%d, %v", len(items), total, err)
	}
	for _, tx := range items {
		if tx.ID == "too-large" {
			t.Fatalf("failed spend left a transaction record: %#v", tx)
		}
	}
}
