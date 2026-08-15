package ledger

import (
	"errors"
	"sort"
	"sync"
	"time"
)

var (
	ErrInvalid      = errors.New("invalid request")
	ErrNotFound     = errors.New("transaction not found")
	ErrConflict     = errors.New("transaction id conflicts with an existing request")
	ErrInsufficient = errors.New("insufficient points")
	ErrCannotUndo   = errors.New("transaction cannot be reversed")
)

type Clock interface {
	Now() time.Time
}

type RealClock struct{}

func (RealClock) Now() time.Time { return time.Now().UTC() }

type Allocation struct {
	BatchID string `json:"batch_id"`
	Points  int64  `json:"points"`
}

type Transaction struct {
	ID                    string       `json:"id"`
	Kind                  string       `json:"kind"`
	Source                string       `json:"source,omitempty"`
	Points                int64        `json:"points"`
	ExpiresAt             *time.Time   `json:"expires_at,omitempty"`
	OriginalTransactionID string       `json:"original_transaction_id,omitempty"`
	Allocations           []Allocation `json:"allocations,omitempty"`
	CreatedAt             time.Time    `json:"created_at"`
	Sequence              uint64       `json:"sequence"`
}

type Batch struct {
	ID        string
	Source    string
	Amount    int64
	Remaining int64
	ExpiresAt *time.Time
	Sequence  uint64
}

type account struct {
	batches    []*Batch
	batchByID  map[string]*Batch
	txs        []Transaction
	txByID     map[string]Transaction
	reversedBy map[string]string
	sequence   uint64
}

type Ledger struct {
	mu       sync.RWMutex
	clock    Clock
	accounts map[string]*account
}

func New(clock Clock) *Ledger {
	if clock == nil {
		clock = RealClock{}
	}
	return &Ledger{clock: clock, accounts: make(map[string]*account)}
}

func (l *Ledger) Credit(accountID, transactionID, source string, points int64, expiresAt *time.Time) (Transaction, error) {
	if accountID == "" || transactionID == "" || source == "" || points <= 0 {
		return Transaction{}, ErrInvalid
	}
	if expiresAt != nil {
		value := expiresAt.UTC()
		expiresAt = &value
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	a := l.account(accountID)
	wanted := Transaction{ID: transactionID, Kind: "credit", Source: source, Points: points, ExpiresAt: expiresAt}
	if prior, ok := a.txByID[transactionID]; ok {
		if sameRequest(prior, wanted) {
			return cloneTransaction(prior), nil
		}
		return Transaction{}, ErrConflict
	}
	if expiresAt != nil && !expiresAt.After(l.clock.Now()) {
		return Transaction{}, ErrInvalid
	}
	a.sequence++
	wanted.CreatedAt = l.clock.Now()
	wanted.Sequence = a.sequence
	batch := &Batch{ID: transactionID, Source: source, Amount: points, Remaining: points, ExpiresAt: expiresAt, Sequence: a.sequence}
	a.batches = append(a.batches, batch)
	a.batchByID[batch.ID] = batch
	a.appendTransaction(wanted)
	return cloneTransaction(wanted), nil
}

func (l *Ledger) Spend(accountID, transactionID string, points int64) (Transaction, error) {
	if accountID == "" || transactionID == "" || points <= 0 {
		return Transaction{}, ErrInvalid
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	a := l.account(accountID)
	wanted := Transaction{ID: transactionID, Kind: "spend", Points: points}
	if prior, ok := a.txByID[transactionID]; ok {
		if sameRequest(prior, wanted) {
			return cloneTransaction(prior), nil
		}
		return Transaction{}, ErrConflict
	}
	now := l.clock.Now()
	eligible := make([]*Batch, 0, len(a.batches))
	for _, batch := range a.batches {
		if batch.Remaining > 0 && (batch.ExpiresAt == nil || batch.ExpiresAt.After(now)) {
			eligible = append(eligible, batch)
		}
	}
	if len(eligible) == 1 && eligible[0].Remaining < points {
		return Transaction{}, ErrInsufficient
	}
	sort.SliceStable(eligible, func(i, j int) bool {
		left, right := eligible[i], eligible[j]
		if left.ExpiresAt == nil {
			return false
		}
		if right.ExpiresAt == nil {
			return true
		}
		if left.ExpiresAt.Equal(*right.ExpiresAt) {
			return left.Sequence < right.Sequence
		}
		return left.ExpiresAt.Before(*right.ExpiresAt)
	})
	remaining := points
	for _, batch := range eligible {
		used := min64(batch.Remaining, remaining)
		batch.Remaining -= used
		remaining -= used
		wanted.Allocations = append(wanted.Allocations, Allocation{BatchID: batch.ID, Points: used})
		if remaining == 0 {
			break
		}
	}
	if remaining > 0 {
		return Transaction{}, ErrInsufficient
	}
	a.sequence++
	wanted.CreatedAt = now
	wanted.Sequence = a.sequence
	a.appendTransaction(wanted)
	return cloneTransaction(wanted), nil
}

func (l *Ledger) Reverse(accountID, transactionID, originalID string) (Transaction, error) {
	if accountID == "" || transactionID == "" || originalID == "" || transactionID == originalID {
		return Transaction{}, ErrInvalid
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	a := l.account(accountID)
	wanted := Transaction{ID: transactionID, Kind: "reversal", OriginalTransactionID: originalID}
	if prior, ok := a.txByID[transactionID]; ok {
		if sameRequest(prior, wanted) {
			return cloneTransaction(prior), nil
		}
		return Transaction{}, ErrConflict
	}
	original, ok := a.txByID[originalID]
	if !ok {
		return Transaction{}, ErrNotFound
	}
	if original.Kind == "reversal" {
		return Transaction{}, ErrCannotUndo
	}
	if _, reversed := a.reversedBy[originalID]; reversed {
		return Transaction{}, ErrCannotUndo
	}
	switch original.Kind {
	case "credit":
		batch := a.batchByID[original.ID]
		if batch == nil || batch.Remaining != batch.Amount {
			return Transaction{}, ErrCannotUndo
		}
		batch.Remaining = 0
	case "spend":
		for _, allocation := range original.Allocations {
			batch := a.batchByID[allocation.BatchID]
			if batch == nil {
				return Transaction{}, ErrCannotUndo
			}
		}
		for _, allocation := range original.Allocations {
			a.batchByID[allocation.BatchID].Remaining += allocation.Points
		}
	default:
		return Transaction{}, ErrCannotUndo
	}
	a.sequence++
	wanted.Points = original.Points
	wanted.CreatedAt = l.clock.Now()
	wanted.Sequence = a.sequence
	a.reversedBy[originalID] = transactionID
	a.appendTransaction(wanted)
	return cloneTransaction(wanted), nil
}

func (l *Ledger) Balance(accountID string) int64 {
	if accountID == "" {
		return 0
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	a := l.accounts[accountID]
	if a == nil {
		return 0
	}
	now := l.clock.Now()
	var total int64
	for _, batch := range a.batches {
		if batch.ExpiresAt == nil || batch.ExpiresAt.After(now) {
			total += batch.Remaining
		}
	}
	return total
}

func (l *Ledger) Transactions(accountID string, offset, limit int) ([]Transaction, int, error) {
	if accountID == "" || offset < 0 || limit < 1 || limit > 100 {
		return nil, 0, ErrInvalid
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	a := l.accounts[accountID]
	if a == nil {
		return []Transaction{}, 0, nil
	}
	total := len(a.txs)
	if offset >= total {
		return []Transaction{}, total, nil
	}
	end := offset + limit
	if end > total {
		end = total
	}
	items := make([]Transaction, end-offset)
	for i, tx := range a.txs[offset:end] {
		items[i] = cloneTransaction(tx)
	}
	return items, total, nil
}

func (l *Ledger) account(id string) *account {
	a := l.accounts[id]
	if a == nil {
		a = &account{batchByID: make(map[string]*Batch), txByID: make(map[string]Transaction), reversedBy: make(map[string]string)}
		l.accounts[id] = a
	}
	return a
}

func (a *account) appendTransaction(tx Transaction) {
	a.txs = append(a.txs, cloneTransaction(tx))
	a.txByID[tx.ID] = cloneTransaction(tx)
}

func sameRequest(left, right Transaction) bool {
	return left.ID == right.ID && left.Kind == right.Kind && left.Source == right.Source && left.Points == right.Points &&
		left.OriginalTransactionID == right.OriginalTransactionID && sameTime(left.ExpiresAt, right.ExpiresAt)
}

func sameTime(left, right *time.Time) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return left.Equal(*right)
}

func cloneTransaction(tx Transaction) Transaction {
	tx.Allocations = append([]Allocation(nil), tx.Allocations...)
	if tx.ExpiresAt != nil {
		value := *tx.ExpiresAt
		tx.ExpiresAt = &value
	}
	return tx
}

func min64(left, right int64) int64 {
	if left < right {
		return left
	}
	return right
}
