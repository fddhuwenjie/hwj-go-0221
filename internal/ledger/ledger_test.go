package ledger

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakeClock struct{ now time.Time }

func (c *fakeClock) Now() time.Time { return c.now }

func TestSpendUsesEarliestExpiringBatchAndReplayIsIdempotent(t *testing.T) {
	clock := &fakeClock{now: time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)}
	value := New(clock)
	later := clock.now.Add(48 * time.Hour)
	sooner := clock.now.Add(24 * time.Hour)
	if _, err := value.Credit("member", "grant-later", "campaign", 50, &later); err != nil {
		t.Fatal(err)
	}
	if _, err := value.Credit("member", "grant-never", "purchase", 50, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := value.Credit("member", "grant-sooner", "event", 40, &sooner); err != nil {
		t.Fatal(err)
	}
	tx, err := value.Spend("member", "spend-1", 70)
	if err != nil {
		t.Fatal(err)
	}
	want := []Allocation{{BatchID: "grant-sooner", Points: 40}, {BatchID: "grant-later", Points: 30}}
	if fmt.Sprint(tx.Allocations) != fmt.Sprint(want) {
		t.Fatalf("allocations = %#v, want %#v", tx.Allocations, want)
	}
	replayed, err := value.Spend("member", "spend-1", 70)
	if err != nil || replayed.Sequence != tx.Sequence {
		t.Fatalf("replay = %#v, %v", replayed, err)
	}
	if got := value.Balance("member"); got != 70 {
		t.Fatalf("balance = %d, want 70", got)
	}
	if _, err := value.Spend("member", "spend-1", 71); !errors.Is(err, ErrConflict) {
		t.Fatalf("conflicting replay error = %v", err)
	}
}

func TestExpiryAndReversal(t *testing.T) {
	clock := &fakeClock{now: time.Date(2031, 2, 3, 4, 5, 6, 0, time.UTC)}
	value := New(clock)
	expires := clock.now.Add(time.Hour)
	_, _ = value.Credit("member", "expiring", "event", 30, &expires)
	_, _ = value.Credit("member", "durable", "purchase", 30, nil)
	if _, err := value.Spend("member", "spend", 40); err != nil {
		t.Fatal(err)
	}
	if _, err := value.Reverse("member", "undo-spend", "spend"); err != nil {
		t.Fatal(err)
	}
	if got := value.Balance("member"); got != 60 {
		t.Fatalf("balance after reversal = %d", got)
	}
	clock.now = expires
	if got := value.Balance("member"); got != 30 {
		t.Fatalf("balance at expiry = %d, want 30", got)
	}
	if _, err := value.Reverse("member", "undo-credit", "durable"); err != nil {
		t.Fatal(err)
	}
	if got := value.Balance("member"); got != 0 {
		t.Fatalf("balance after credit reversal = %d", got)
	}
	if _, err := value.Reverse("member", "undo-again", "durable"); !errors.Is(err, ErrCannotUndo) {
		t.Fatalf("second reversal error = %v", err)
	}
}

func TestExpiredCreditReplayReturnsOriginalTransaction(t *testing.T) {
	clock := &fakeClock{now: time.Date(2031, 3, 4, 5, 6, 7, 0, time.UTC)}
	value := New(clock)
	expires := clock.now.Add(time.Hour)
	original, err := value.Credit("member", "expiring", "event", 30, &expires)
	if err != nil {
		t.Fatal(err)
	}
	clock.now = expires.Add(time.Minute)
	replayed, err := value.Credit("member", "expiring", "event", 30, &expires)
	if err != nil {
		t.Fatalf("expired replay returned error: %v", err)
	}
	if replayed.Sequence != original.Sequence || !replayed.CreatedAt.Equal(original.CreatedAt) {
		t.Fatalf("replayed transaction = %#v, want original %#v", replayed, original)
	}
}

func TestFailedSpendIsAtomic(t *testing.T) {
	value := New(&fakeClock{now: time.Date(2032, 1, 1, 0, 0, 0, 0, time.UTC)})
	_, _ = value.Credit("member", "grant", "event", 10, nil)
	if _, err := value.Spend("member", "too-large", 11); !errors.Is(err, ErrInsufficient) {
		t.Fatalf("error = %v", err)
	}
	if got := value.Balance("member"); got != 10 {
		t.Fatalf("balance = %d", got)
	}
	items, total, err := value.Transactions("member", 0, 100)
	if err != nil || total != 1 || len(items) != 1 {
		t.Fatalf("transactions = %d/%d, %v", len(items), total, err)
	}
}

func TestConcurrentSpendsDoNotOverspend(t *testing.T) {
	value := New(&fakeClock{now: time.Date(2033, 1, 1, 0, 0, 0, 0, time.UTC)})
	_, _ = value.Credit("member", "grant", "event", 100, nil)
	var successes atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			if _, err := value.Spend("member", fmt.Sprintf("spend-%02d", index), 10); err == nil {
				successes.Add(1)
			} else if !errors.Is(err, ErrInsufficient) {
				t.Errorf("unexpected spend error: %v", err)
			}
		}(i)
	}
	wg.Wait()
	if got := successes.Load(); got != 10 {
		t.Fatalf("successful spends = %d, want 10", got)
	}
	if got := value.Balance("member"); got != 0 {
		t.Fatalf("balance = %d", got)
	}
}

func TestSpendWithSameExpiryUsesEarlierBatchFirst(t *testing.T) {
	clock := &fakeClock{now: time.Date(2030, 6, 15, 12, 0, 0, 0, time.UTC)}
	value := New(clock)
	expires := clock.now.Add(24 * time.Hour)
	if _, err := value.Credit("member", "grant-early", "campaign", 50, &expires); err != nil {
		t.Fatal(err)
	}
	if _, err := value.Credit("member", "grant-late", "campaign", 50, &expires); err != nil {
		t.Fatal(err)
	}
	tx, err := value.Spend("member", "spend-1", 50)
	if err != nil {
		t.Fatal(err)
	}
	want := []Allocation{{BatchID: "grant-early", Points: 50}}
	if fmt.Sprint(tx.Allocations) != fmt.Sprint(want) {
		t.Fatalf("allocations = %#v, want %#v", tx.Allocations, want)
	}
	tx2, err := value.Spend("member", "spend-2", 50)
	if err != nil {
		t.Fatal(err)
	}
	want2 := []Allocation{{BatchID: "grant-late", Points: 50}}
	if fmt.Sprint(tx2.Allocations) != fmt.Sprint(want2) {
		t.Fatalf("allocations = %#v, want %#v", tx2.Allocations, want2)
	}
}

func TestSpendWithSameExpiryKeepsDistinctExpiryPriority(t *testing.T) {
	clock := &fakeClock{now: time.Date(2030, 7, 1, 0, 0, 0, 0, time.UTC)}
	value := New(clock)
	sooner := clock.now.Add(24 * time.Hour)
	later := clock.now.Add(48 * time.Hour)
	if _, err := value.Credit("member", "grant-sooner-a", "campaign", 30, &sooner); err != nil {
		t.Fatal(err)
	}
	if _, err := value.Credit("member", "grant-later-a", "campaign", 30, &later); err != nil {
		t.Fatal(err)
	}
	if _, err := value.Credit("member", "grant-sooner-b", "campaign", 30, &sooner); err != nil {
		t.Fatal(err)
	}
	if _, err := value.Credit("member", "grant-later-b", "campaign", 30, &later); err != nil {
		t.Fatal(err)
	}
	tx, err := value.Spend("member", "spend-1", 70)
	if err != nil {
		t.Fatal(err)
	}
	want := []Allocation{{BatchID: "grant-sooner-a", Points: 30}, {BatchID: "grant-sooner-b", Points: 30}, {BatchID: "grant-later-a", Points: 10}}
	if fmt.Sprint(tx.Allocations) != fmt.Sprint(want) {
		t.Fatalf("allocations = %#v, want %#v", tx.Allocations, want)
	}
}

func TestTransactionsPaginationIsStable(t *testing.T) {
	value := New(&fakeClock{now: time.Date(2034, 1, 1, 0, 0, 0, 0, time.UTC)})
	for i := 0; i < 4; i++ {
		if _, err := value.Credit("member", fmt.Sprintf("grant-%d", i), "event", 1, nil); err != nil {
			t.Fatal(err)
		}
	}
	items, total, err := value.Transactions("member", 1, 2)
	if err != nil || total != 4 {
		t.Fatalf("total = %d, err = %v", total, err)
	}
	if len(items) != 2 || items[0].ID != "grant-1" || items[1].ID != "grant-2" {
		t.Fatalf("items = %#v", items)
	}
}
