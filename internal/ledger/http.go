package ledger

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type API struct {
	ledger *Ledger
}

func NewHandler(value *Ledger) http.Handler {
	if value == nil {
		value = New(nil)
	}
	return &API{ledger: value}
}

func (a *API) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/healthz" {
		if r.Method != http.MethodGet {
			writeError(w, http.StatusMethodNotAllowed, "method_not_allowed")
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
		return
	}
	parts := splitPath(r.URL.Path)
	if len(parts) != 4 || parts[0] != "v1" || parts[1] != "accounts" || parts[2] == "" {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	accountID, action := parts[2], parts[3]
	switch action {
	case "credits":
		a.credit(w, r, accountID)
	case "spends":
		a.spend(w, r, accountID)
	case "reversals":
		a.reverse(w, r, accountID)
	case "balance":
		if r.Method != http.MethodGet {
			writeError(w, http.StatusMethodNotAllowed, "method_not_allowed")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"account_id": accountID, "balance": a.ledger.Balance(accountID)})
	case "transactions":
		a.transactions(w, r, accountID)
	default:
		writeError(w, http.StatusNotFound, "not_found")
	}
}

func (a *API) credit(w http.ResponseWriter, r *http.Request, accountID string) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	var input struct {
		TransactionID string     `json:"transaction_id"`
		Source        string     `json:"source"`
		Points        int64      `json:"points"`
		ExpiresAt     *time.Time `json:"expires_at"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	tx, err := a.ledger.Credit(accountID, input.TransactionID, input.Source, input.Points, input.ExpiresAt)
	writeResult(w, tx, err)
}

func (a *API) spend(w http.ResponseWriter, r *http.Request, accountID string) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	var input struct {
		TransactionID string `json:"transaction_id"`
		Points        int64  `json:"points"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	tx, err := a.ledger.Spend(accountID, input.TransactionID, input.Points)
	writeResult(w, tx, err)
}

func (a *API) reverse(w http.ResponseWriter, r *http.Request, accountID string) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	var input struct {
		TransactionID         string `json:"transaction_id"`
		OriginalTransactionID string `json:"original_transaction_id"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	tx, err := a.ledger.Reverse(accountID, input.TransactionID, input.OriginalTransactionID)
	writeResult(w, tx, err)
}

func (a *API) transactions(w http.ResponseWriter, r *http.Request, accountID string) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	offset, errOffset := queryInt(r, "offset", 0)
	limit, errLimit := queryInt(r, "limit", 50)
	if errOffset != nil || errLimit != nil {
		writeError(w, http.StatusBadRequest, "invalid_pagination")
		return
	}
	items, total, err := a.ledger.Transactions(accountID, offset, limit)
	if err != nil {
		writeResult(w, Transaction{}, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "offset": offset, "limit": limit, "total": total})
}

func decodeJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json")
		return false
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		writeError(w, http.StatusBadRequest, "invalid_json")
		return false
	}
	return true
}

func queryInt(r *http.Request, name string, fallback int) (int, error) {
	raw := r.URL.Query().Get(name)
	if raw == "" {
		return fallback, nil
	}
	return strconv.Atoi(raw)
}

func splitPath(path string) []string {
	return strings.Split(strings.Trim(path, "/"), "/")
}

func writeResult(w http.ResponseWriter, tx Transaction, err error) {
	if err == nil {
		writeJSON(w, http.StatusOK, tx)
		return
	}
	switch {
	case errors.Is(err, ErrInvalid):
		writeError(w, http.StatusBadRequest, "invalid_request")
	case errors.Is(err, ErrNotFound):
		writeError(w, http.StatusNotFound, "transaction_not_found")
	case errors.Is(err, ErrConflict), errors.Is(err, ErrCannotUndo):
		writeError(w, http.StatusConflict, "transaction_conflict")
	case errors.Is(err, ErrInsufficient):
		writeError(w, http.StatusUnprocessableEntity, "insufficient_points")
	default:
		writeError(w, http.StatusInternalServerError, "internal_error")
	}
}

func writeError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]string{"error": code})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
