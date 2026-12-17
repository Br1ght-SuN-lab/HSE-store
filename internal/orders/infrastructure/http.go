package infrastructure

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"

	"vyshmarket/internal/contracts"
	"vyshmarket/internal/orders/application"
	"vyshmarket/internal/orders/domain"
	"vyshmarket/internal/platform/httpjson"
	"vyshmarket/internal/platform/rabbit"
)

var validOrderID = regexp.MustCompile(`^[0-9a-f]{32}$`)

func Handler(service *application.Service, database *sql.DB) http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		if err := database.PingContext(r.Context()); err != nil {
			httpjson.Error(w, 503, "База заказов недоступна")
			return
		}
		httpjson.Write(w, 200, map[string]string{"service": "orders", "status": "ok"})
	})
	m.HandleFunc("POST /orders", func(w http.ResponseWriter, r *http.Request) {
		userID, ok := requireUser(w, r)
		if !ok {
			return
		}
		var input struct {
			AmountKopecks int64  `json:"amount_kopecks"`
			Description   string `json:"description"`
		}
		if !httpjson.Read(w, r, &input) {
			return
		}
		order, err := service.Create(r.Context(), userID, input.Description, input.AmountKopecks)
		if errors.Is(err, domain.ErrInvalidOrder) {
			httpjson.Error(w, 400, err.Error())
		} else if err != nil {
			httpjson.Error(w, 503, "Не удалось сохранить заказ")
		} else {
			w.Header().Set("Location", "/orders/"+order.ID)
			httpjson.Write(w, 201, order)
		}
	})
	m.HandleFunc("GET /orders", func(w http.ResponseWriter, r *http.Request) {
		userID, ok := requireUser(w, r)
		if !ok {
			return
		}
		orders, err := service.List(r.Context(), userID)
		if err != nil {
			httpjson.Error(w, 503, "Не удалось загрузить заказы")
			return
		}
		httpjson.Write(w, 200, orders)
	})
	m.HandleFunc("GET /orders/{id}", func(w http.ResponseWriter, r *http.Request) {
		userID, ok := requireUser(w, r)
		if !ok {
			return
		}
		id := r.PathValue("id")
		if !validOrderID.MatchString(id) {
			httpjson.Error(w, 400, "Некорректный ID заказа")
			return
		}
		order, err := service.Get(r.Context(), userID, id)
		if errors.Is(err, application.ErrNotFound) {
			httpjson.Error(w, 404, err.Error())
		} else if err != nil {
			httpjson.Error(w, 503, "Не удалось загрузить заказ")
		} else {
			httpjson.Write(w, 200, order)
		}
	})
	return m
}

func requireUser(w http.ResponseWriter, r *http.Request) (string, bool) {
	userID := r.Header.Get("X-User-ID")
	if !contracts.ValidUserID(userID) {
		httpjson.Error(w, 400, "Укажите X-User-ID: латиница, цифры, точка, дефис или подчёркивание")
		return "", false
	}
	return userID, true
}

func HandlePayment(service *application.Service) func(context.Context, []byte) error {
	return func(ctx context.Context, data []byte) error {
		var event contracts.PaymentResolved
		if err := json.Unmarshal(data, &event); err != nil {
			return fmt.Errorf("%w: %v", rabbit.ErrInvalidMessage, err)
		}
		if err := service.Resolve(ctx, event); err != nil {
			if errors.Is(err, application.ErrInvalidEvent) {
				return fmt.Errorf("%w: %v", rabbit.ErrInvalidMessage, err)
			}
			return err
		}
		return nil
	}
}
