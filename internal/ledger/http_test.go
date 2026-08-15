package ledger

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHTTPWorkflowAndValidation(t *testing.T) {
	handler := NewHandler(New(&fakeClock{now: time.Date(2035, 1, 1, 0, 0, 0, 0, time.UTC)}))
	request := func(method, path, body string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(method, path, strings.NewReader(body)))
		return recorder
	}
	if got := request(http.MethodPost, "/v1/accounts/alice/credits", `{"transaction_id":"grant","source":"purchase","points":25}`); got.Code != http.StatusOK {
		t.Fatalf("credit status = %d, body = %s", got.Code, got.Body)
	}
	if got := request(http.MethodPost, "/v1/accounts/alice/spends", `{"transaction_id":"spend","points":7}`); got.Code != http.StatusOK {
		t.Fatalf("spend status = %d, body = %s", got.Code, got.Body)
	}
	balance := request(http.MethodGet, "/v1/accounts/alice/balance", "")
	var payload map[string]any
	if err := json.Unmarshal(balance.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload["balance"] != float64(18) {
		t.Fatalf("payload = %#v", payload)
	}
	if got := request(http.MethodPost, "/v1/accounts/alice/credits", `{"transaction_id":"bad","source":"x","points":1,"extra":true}`); got.Code != http.StatusBadRequest {
		t.Fatalf("unknown field status = %d", got.Code)
	}
	if got := request(http.MethodGet, "/v1/accounts/alice/transactions?limit=101", ""); got.Code != http.StatusBadRequest {
		t.Fatalf("pagination status = %d", got.Code)
	}
	if got := request(http.MethodPost, "/healthz", ""); got.Code != http.StatusMethodNotAllowed {
		t.Fatalf("health method status = %d", got.Code)
	}
}
