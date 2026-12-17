package infrastructure

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"time"

	"vyshmarket/internal/contracts"
	"vyshmarket/internal/payments/application"
	"vyshmarket/internal/payments/domain"
	"vyshmarket/internal/platform/httpjson"
	"vyshmarket/internal/platform/rabbit"
)

func Handler(service *application.Service, database *sql.DB) http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		if err := database.PingContext(r.Context()); err != nil {
			httpjson.Error(w, 503, "База платежей недоступна")
			return
		}
		httpjson.Write(w, 200, map[string]string{"service": "payments", "status": "ok"})
	})
	m.HandleFunc("POST /accounts", func(w http.ResponseWriter, r *http.Request) {
		userID, ok := requireUser(w, r)
		if !ok {
			return
		}
		err := service.CreateAccount(r.Context(), userID)
		if errors.Is(err, application.ErrExists) {
			httpjson.Error(w, 409, err.Error())
		} else if err != nil {
			httpjson.Error(w, 503, "Не удалось создать счёт")
		} else {
			httpjson.Write(w, 201, map[string]any{"user_id": userID, "balance_kopecks": 0})
		}
	})
	m.HandleFunc("POST /accounts/topups", func(w http.ResponseWriter, r *http.Request) {
		userID, ok := requireUser(w, r)
		if !ok {
			return
		}
		var input struct {
			AmountKopecks int64 `json:"amount_kopecks"`
		}
		if !httpjson.Read(w, r, &input) {
			return
		}
		balance, err := service.Deposit(r.Context(), userID, input.AmountKopecks)
		switch {
		case errors.Is(err, domain.ErrInvalidAmount):
			httpjson.Error(w, 400, err.Error())
		case errors.Is(err, application.ErrNotFound):
			httpjson.Error(w, 404, err.Error())
		case errors.Is(err, application.ErrOverflow):
			httpjson.Error(w, 409, err.Error())
		case err != nil:
			httpjson.Error(w, 503, "Не удалось пополнить счёт")
		default:
			httpjson.Write(w, 200, map[string]any{"user_id": userID, "balance_kopecks": balance})
		}
	})
	m.HandleFunc("GET /accounts/balance", func(w http.ResponseWriter, r *http.Request) {
		userID, ok := requireUser(w, r)
		if !ok {
			return
		}
		balance, err := service.Balance(r.Context(), userID)
		if errors.Is(err, application.ErrNotFound) {
			httpjson.Error(w, 404, err.Error())
		} else if err != nil {
			httpjson.Error(w, 503, "Не удалось получить баланс")
		} else {
			httpjson.Write(w, 200, map[string]any{"user_id": userID, "balance_kopecks": balance})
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

func HandleOrder(service *application.Service) func(context.Context, []byte) error {
	return func(ctx context.Context, data []byte) error {
		var event contracts.OrderCreated
		if err := json.Unmarshal(data, &event); err != nil {
			return fmt.Errorf("%w: %v", rabbit.ErrInvalidMessage, err)
		}
		if err := service.Receive(ctx, event); err != nil {
			if errors.Is(err, application.ErrInvalidEvent) {
				return fmt.Errorf("%w: %v", rabbit.ErrInvalidMessage, err)
			}
			return err
		}
		return nil
	}
}

func RunInbox(ctx context.Context, service *application.Service) {
	for ctx.Err() == nil {
		step, cancel := context.WithTimeout(ctx, 8*time.Second)
		processed, err := service.ProcessNext(step)
		cancel()
		if err != nil {
			log.Printf("inbox: повторим обработку: %v", err)
			time.Sleep(time.Second)
		} else if !processed {
			time.Sleep(150 * time.Millisecond)
		}
	}
}
