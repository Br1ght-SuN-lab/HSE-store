package infrastructure

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"vyshmarket/internal/contracts"
	"vyshmarket/internal/payments/application"
)

type testAccounts struct{ balances map[string]int64 }

func (a *testAccounts) CreateAccount(_ context.Context, user string) error {
	if _, ok := a.balances[user]; ok {
		return application.ErrExists
	}
	a.balances[user] = 0
	return nil
}

func (a *testAccounts) Deposit(_ context.Context, user string, amount int64) (int64, error) {
	if _, ok := a.balances[user]; !ok {
		return 0, application.ErrNotFound
	}
	a.balances[user] += amount
	return a.balances[user], nil
}

func (a *testAccounts) Balance(_ context.Context, user string) (int64, error) {
	b, ok := a.balances[user]
	if !ok {
		return 0, application.ErrNotFound
	}
	return b, nil
}

func (a *testAccounts) Receive(context.Context, contracts.OrderCreated) error { return nil }
func (a *testAccounts) ProcessNext(context.Context) (bool, error)             { return false, nil }

func TestAccountsHTTPStatuses(t *testing.T) {
	repo := &testAccounts{balances: map[string]int64{}}
	h := Handler(application.New(repo), nil)
	request := func(method, path, user, body string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("X-User-ID", user)
		if body != "" {
			r.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if got := request("GET", "/accounts/balance", "student_1", ""); got.Code != 404 {
		t.Fatal(got.Code)
	}
	if got := request("POST", "/accounts", "student_1", ""); got.Code != 201 {
		t.Fatal(got.Code)
	}
	if got := request("POST", "/accounts", "student_1", ""); got.Code != 409 {
		t.Fatal(got.Code)
	}
	if got := request("POST", "/accounts/topups", "student_1", `{"amount_kopecks":-1}`); got.Code != 400 {
		t.Fatal(got.Code)
	}
	if got := request("POST", "/accounts/topups", "student_1", `{"amount_kopecks":250}`); got.Code != 200 {
		t.Fatal(got.Code, got.Body.String())
	}
	if got := request("GET", "/accounts/balance", "student_1", ""); got.Code != 200 || !strings.Contains(got.Body.String(), "250") {
		t.Fatal(got.Code, got.Body.String())
	}
}
