package httpjson

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestReadRejectsExtraObjectAndUnknownField(t *testing.T) {
	for _, body := range []string{`{"amount":1}{"amount":2}`, `{"unknown":1}`} {
		r := httptest.NewRequest("POST", "/", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json; charset=UTF-8")
		w := httptest.NewRecorder()
		var input struct {
			Amount int `json:"amount"`
		}
		if Read(w, r, &input) || w.Code != 400 {
			t.Fatalf("body=%s: status=%d", body, w.Code)
		}
	}
}
