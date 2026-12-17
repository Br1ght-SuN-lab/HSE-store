package infrastructure

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"vyshmarket/internal/contracts"
	"vyshmarket/internal/orders/application"
	"vyshmarket/internal/orders/domain"
)

type testOrders struct {
	orders map[string]domain.Order
	event  contracts.OrderCreated
}

func (s *testOrders) Create(_ context.Context, o domain.Order, event contracts.OrderCreated) error {
	s.orders[o.ID] = o
	s.event = event
	return nil
}

func (s *testOrders) List(_ context.Context, user string) ([]domain.Order, error) {
	out := []domain.Order{}
	for _, o := range s.orders {
		if o.UserID == user {
			out = append(out, o)
		}
	}
	return out, nil
}

func (s *testOrders) Get(_ context.Context, user, id string) (domain.Order, error) {
	o, ok := s.orders[id]
	if !ok || o.UserID != user {
		return domain.Order{}, application.ErrNotFound
	}
	return o, nil
}

func (s *testOrders) Resolve(_ context.Context, event contracts.PaymentResolved) error {
	o := s.orders[event.OrderID]
	o.Status = domain.ResolvedStatus(event.Succeeded)
	s.orders[event.OrderID] = o
	return nil
}

func TestOrdersHTTPValidatesAndIsolatesUsers(t *testing.T) {
	repo := &testOrders{orders: make(map[string]domain.Order)}
	h := Handler(application.New(repo), nil)
	req := func(method, path, user, body string) *httptest.ResponseRecorder {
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
	if got := req("POST", "/orders", "student_1", `{"amount_kopecks":0,"description":"книга"}`); got.Code != 400 {
		t.Fatalf("нулевая сумма: %d", got.Code)
	}
	if got := req("POST", "/orders", "", `{"amount_kopecks":500,"description":"книга"}`); got.Code != 400 {
		t.Fatalf("нет пользователя: %d", got.Code)
	}
	w := req("POST", "/orders", "student_1", `{"amount_kopecks":500,"description":"книга"}`)
	if w.Code != 201 {
		t.Fatal(w.Code, w.Body.String())
	}
	var o domain.Order
	if err := json.Unmarshal(w.Body.Bytes(), &o); err != nil {
		t.Fatal(err)
	}
	if o.Status != domain.New || repo.event.OrderID != o.ID || repo.event.AmountKopecks != 500 {
		t.Fatalf("заказ не связан с событием: %+v %+v", o, repo.event)
	}
	if got := req("GET", "/orders/"+o.ID, "student_2", ""); got.Code != 404 {
		t.Fatalf("чужой заказ виден: %d", got.Code)
	}
	if got := req("GET", "/orders", "student_1", ""); got.Code != http.StatusOK || !strings.Contains(got.Body.String(), o.ID) {
		t.Fatalf("список заказов: %d %s", got.Code, got.Body.String())
	}
}
