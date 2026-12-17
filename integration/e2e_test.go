package integration

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"sync"
	"testing"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	"vyshmarket/internal/contracts"
)

var client = &http.Client{Timeout: 10 * time.Second}

type order struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

func request(t *testing.T, base, user, method, path string, body any, want int, out any) {
	t.Helper()
	if err := send(base, user, method, path, body, want, out); err != nil {
		t.Fatal(err)
	}
}

func send(base, user, method, path string, body any, want int, out any) error {
	var payload io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		payload = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, base+path, payload)
	if err != nil {
		return err
	}
	req.Header.Set("X-User-ID", user)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != want {
		b, _ := io.ReadAll(res.Body)
		return fmt.Errorf("%s %s: HTTP %d: %s", method, path, res.StatusCode, b)
	}
	if out != nil {
		if err := json.NewDecoder(res.Body).Decode(out); err != nil {
			return err
		}
	}
	return nil
}

func waitOrder(t *testing.T, base, user, id string) string {
	t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		var o order
		request(t, base, user, "GET", "/orders/"+id, nil, 200, &o)
		if o.Status != "NEW" {
			return o.Status
		}
		time.Sleep(150 * time.Millisecond)
	}
	t.Fatalf("заказ %s остался NEW", id)
	return ""
}

func balance(t *testing.T, base, user string) int64 {
	t.Helper()
	var result struct {
		Balance int64 `json:"balance_kopecks"`
	}
	request(t, base, user, "GET", "/accounts/balance", nil, 200, &result)
	return result.Balance
}

func TestPaymentFlowAndDuplicateDelivery(t *testing.T) {
	base := os.Getenv("VYSHMARKET_URL")
	if base == "" {
		t.Skip("для сквозной проверки укажите VYSHMARKET_URL после docker compose up")
	}
	user := fmt.Sprintf("demo_%d", time.Now().UnixNano())
	request(t, base, user, "POST", "/accounts", nil, 201, nil)
	request(t, base, user, "POST", "/accounts", nil, 409, nil)
	request(t, base, user+"_other", "GET", "/accounts/balance", nil, 404, nil)
	request(t, base, user, "POST", "/accounts/topups", map[string]int64{"amount_kopecks": 1000}, 200, nil)
	var paid, rejected order
	request(t, base, user, "POST", "/orders", map[string]any{"amount_kopecks": 700, "description": "кружка"}, 201, &paid)
	request(t, base, user+"_other", "GET", "/orders/"+paid.ID, nil, 404, nil)
	request(t, base, user, "POST", "/orders", map[string]any{"amount_kopecks": 500, "description": "худи"}, 201, &rejected)
	if got := waitOrder(t, base, user, paid.ID); got != "FINISHED" {
		t.Fatalf("первый заказ: %s", got)
	}
	if got := waitOrder(t, base, user, rejected.ID); got != "CANCELLED" {
		t.Fatalf("второй заказ: %s", got)
	}
	if got := balance(t, base, user); got != 300 {
		t.Fatalf("баланс после двух заказов: %d", got)
	}
	var orders []order
	request(t, base, user, "GET", "/orders", nil, 200, &orders)
	if len(orders) != 2 {
		t.Fatalf("заказов %d вместо 2", len(orders))
	}
	conn, err := amqp.Dial(os.Getenv("VYSHMARKET_AMQP_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	ch, err := conn.Channel()
	if err != nil {
		t.Fatal(err)
	}
	defer ch.Close()
	duplicate, _ := json.Marshal(contracts.OrderCreated{EventID: "order-created-" + paid.ID, OrderID: paid.ID, UserID: user, AmountKopecks: 700})
	for range 3 {
		if err := ch.Publish("vyshmarket.events", contracts.OrderCreatedKey, true, false,
			amqp.Publishing{ContentType: "application/json", DeliveryMode: amqp.Persistent, Body: duplicate}); err != nil {
			t.Fatal(err)
		}
	}
	// An event with a different event ID but the same order ID must also be harmless.
	otherID, _ := json.Marshal(contracts.OrderCreated{EventID: "duplicate-" + paid.ID, OrderID: paid.ID, UserID: user, AmountKopecks: 700})
	if err := ch.Publish("vyshmarket.events", contracts.OrderCreatedKey, true, false,
		amqp.Publishing{ContentType: "application/json", DeliveryMode: amqp.Persistent, Body: otherID}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second)
	if got := balance(t, base, user); got != 300 {
		t.Fatalf("дубль события повторно списал деньги: %d", got)
	}
}

func TestConcurrentDepositsAndOrders(t *testing.T) {
	base := os.Getenv("VYSHMARKET_URL")
	if base == "" {
		t.Skip("требуется запущенный Docker Compose")
	}
	user := fmt.Sprintf("parallel_%d", time.Now().UnixNano())
	request(t, base, user, "POST", "/accounts", nil, 201, nil)
	var wg sync.WaitGroup
	errors := make(chan error, 50)
	for range 40 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errors <- send(base, user, "POST", "/accounts/topups", map[string]int64{"amount_kopecks": 100}, 200, nil)
		}()
	}
	wg.Wait()
	for range 40 {
		if err := <-errors; err != nil {
			t.Fatal(err)
		}
	}
	if got := balance(t, base, user); got != 4000 {
		t.Fatalf("потеряны пополнения: %d", got)
	}
	type result struct {
		id  string
		err error
	}
	results := make(chan result, 50)
	for range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var o order
			err := send(base, user, "POST", "/orders", map[string]any{"amount_kopecks": 100, "description": "заказ"}, 201, &o)
			results <- result{o.ID, err}
		}()
	}
	wg.Wait()
	close(results)
	ids := make([]string, 0, 50)
	for item := range results {
		if item.err != nil {
			t.Fatal(item.err)
		}
		ids = append(ids, item.id)
	}
	counts := map[string]int{}
	for _, id := range ids {
		counts[waitOrder(t, base, user, id)]++
	}
	if counts["FINISHED"] != 40 || counts["CANCELLED"] != 10 || balance(t, base, user) != 0 {
		t.Fatalf("нарушен баланс при параллельной оплате: %+v, остаток %d", counts, balance(t, base, user))
	}
}
