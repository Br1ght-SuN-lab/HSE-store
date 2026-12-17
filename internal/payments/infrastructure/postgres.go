package infrastructure

import (
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"fmt"

	"vyshmarket/internal/contracts"
	"vyshmarket/internal/payments/application"
)

//go:embed schema.sql
var schemaFS embed.FS

func Schema() string {
	b, _ := schemaFS.ReadFile("schema.sql")
	return string(b)
}

type Postgres struct{ DB *sql.DB }

func (p Postgres) CreateAccount(ctx context.Context, userID string) error {
	r, err := p.DB.ExecContext(ctx, `INSERT INTO accounts (user_id) VALUES ($1) ON CONFLICT DO NOTHING`, userID)
	if err != nil {
		return err
	}
	n, err := r.RowsAffected()
	if err == nil && n == 0 {
		return application.ErrExists
	}
	return err
}

// SQL updates lock the account row: concurrent deposits and debits cannot overwrite each other.
func (p Postgres) Deposit(ctx context.Context, userID string, amount int64) (int64, error) {
	var balance int64
	err := p.DB.QueryRowContext(ctx, `UPDATE accounts SET balance_kopecks=balance_kopecks+$2
		WHERE user_id=$1 AND balance_kopecks<=9223372036854775807-$2
		RETURNING balance_kopecks`, userID, amount).Scan(&balance)
	if !errors.Is(err, sql.ErrNoRows) {
		return balance, err
	}
	var exists bool
	if err := p.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM accounts WHERE user_id=$1)`, userID).Scan(&exists); err != nil {
		return 0, err
	}
	if !exists {
		return 0, application.ErrNotFound
	}
	return 0, application.ErrOverflow
}

func (p Postgres) Balance(ctx context.Context, userID string) (int64, error) {
	var balance int64
	err := p.DB.QueryRowContext(ctx, `SELECT balance_kopecks FROM accounts WHERE user_id=$1`, userID).Scan(&balance)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, application.ErrNotFound
	}
	return balance, err
}

// Persist the inbox entry before acknowledging RabbitMQ; duplicate deliveries are harmless.
func (p Postgres) Receive(ctx context.Context, event contracts.OrderCreated) error {
	_, err := p.DB.ExecContext(ctx, `INSERT INTO payment_inbox (event_id,order_id,user_id,amount_kopecks)
		VALUES ($1,$2,$3,$4) ON CONFLICT (event_id) DO NOTHING`, event.EventID, event.OrderID, event.UserID, event.AmountKopecks)
	return err
}

// ProcessNext atomically claims an inbox row, debits at most once per order,
// and persists the resulting event. A crash rolls back all three operations.
func (p Postgres) ProcessNext(ctx context.Context) (bool, error) {
	tx, err := p.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var in contracts.OrderCreated
	err = tx.QueryRowContext(ctx, `SELECT event_id,order_id,user_id,amount_kopecks FROM payment_inbox
		WHERE processed_at IS NULL ORDER BY received_at,event_id LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&in.EventID, &in.OrderID, &in.UserID, &in.AmountKopecks)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	claim, err := tx.ExecContext(ctx, `INSERT INTO payment_results (order_id,user_id,amount_kopecks)
		VALUES ($1,$2,$3) ON CONFLICT (order_id) DO NOTHING`, in.OrderID, in.UserID, in.AmountKopecks)
	if err != nil {
		return false, err
	}
	claimed, err := claim.RowsAffected()
	if err != nil {
		return false, err
	}
	if claimed == 1 {
		var remaining int64
		debitErr := tx.QueryRowContext(ctx, `UPDATE accounts SET balance_kopecks=balance_kopecks-$2
			WHERE user_id=$1 AND balance_kopecks>=$2 RETURNING balance_kopecks`, in.UserID, in.AmountKopecks).Scan(&remaining)
		result := contracts.PaymentResolved{EventID: "payment-result-" + in.OrderID, OrderID: in.OrderID, UserID: in.UserID}
		switch {
		case debitErr == nil:
			result.Succeeded = true
		case errors.Is(debitErr, sql.ErrNoRows):
			var exists bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM accounts WHERE user_id=$1)`, in.UserID).Scan(&exists); err != nil {
				return false, err
			}
			if exists {
				result.Reason = "недостаточно средств"
			} else {
				result.Reason = "счёт пользователя не найден"
			}
		default:
			return false, debitErr
		}
		if _, err := tx.ExecContext(ctx, `UPDATE payment_results SET succeeded=$2,reason=$3 WHERE order_id=$1`, in.OrderID, result.Succeeded, result.Reason); err != nil {
			return false, err
		}
		payload, err := json.Marshal(result)
		if err != nil {
			return false, err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO outbox_events (id,routing_key,payload) VALUES ($1,$2,$3)`, result.EventID, contracts.PaymentResolvedKey, payload); err != nil {
			return false, fmt.Errorf("сохранение результата оплаты: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE payment_inbox SET processed_at=NOW() WHERE event_id=$1`, in.EventID); err != nil {
		return false, err
	}
	return true, tx.Commit()
}
