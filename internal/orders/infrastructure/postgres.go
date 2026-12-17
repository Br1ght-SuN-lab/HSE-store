package infrastructure

import (
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"fmt"

	"vyshmarket/internal/contracts"
	"vyshmarket/internal/orders/application"
	"vyshmarket/internal/orders/domain"
)

//go:embed schema.sql
var schemaFS embed.FS

func Schema() string {
	b, _ := schemaFS.ReadFile("schema.sql")
	return string(b)
}

type Postgres struct{ DB *sql.DB }

func (p Postgres) Create(ctx context.Context, order domain.Order, event contracts.OrderCreated) error {
	payload, err := json.Marshal(event)
	if err != nil {
		return err
	}
	tx, err := p.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `INSERT INTO orders (id, user_id, amount_kopecks, description, status, created_at)
		VALUES ($1,$2,$3,$4,$5,$6)`, order.ID, order.UserID, order.AmountKopecks, order.Description, order.Status, order.CreatedAt); err != nil {
		return fmt.Errorf("сохранение заказа: %w", err)
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO outbox_events (id, routing_key, payload) VALUES ($1,$2,$3)`, event.EventID, contracts.OrderCreatedKey, payload); err != nil {
		return fmt.Errorf("сохранение события заказа: %w", err)
	}
	return tx.Commit()
}

func (p Postgres) Get(ctx context.Context, userID, id string) (domain.Order, error) {
	var o domain.Order
	err := p.DB.QueryRowContext(ctx, `SELECT id, user_id, amount_kopecks, description, status, failure_reason, created_at
		FROM orders WHERE id=$1 AND user_id=$2`, id, userID).Scan(&o.ID, &o.UserID, &o.AmountKopecks, &o.Description, &o.Status, &o.FailureReason, &o.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Order{}, application.ErrNotFound
	}
	return o, err
}

func (p Postgres) List(ctx context.Context, userID string) ([]domain.Order, error) {
	rows, err := p.DB.QueryContext(ctx, `SELECT id, user_id, amount_kopecks, description, status, failure_reason, created_at
		FROM orders WHERE user_id=$1 ORDER BY created_at DESC, id DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.Order, 0)
	for rows.Next() {
		var o domain.Order
		if err := rows.Scan(&o.ID, &o.UserID, &o.AmountKopecks, &o.Description, &o.Status, &o.FailureReason, &o.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// Reapplying the same result cannot change a finished or cancelled order.
func (p Postgres) Resolve(ctx context.Context, event contracts.PaymentResolved) error {
	status := domain.ResolvedStatus(event.Succeeded)
	_, err := p.DB.ExecContext(ctx, `UPDATE orders SET status=$1, failure_reason=$2
		WHERE id=$3 AND user_id=$4 AND status='NEW'`, status, event.Reason, event.OrderID, event.UserID)
	return err
}
