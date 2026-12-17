package domain

import (
	"errors"
	"strings"
	"time"

	"vyshmarket/internal/contracts"
)

type Status string

const (
	New       Status = "NEW"
	Finished  Status = "FINISHED"
	Cancelled Status = "CANCELLED"
)

var ErrInvalidOrder = errors.New("укажите положительную сумму и описание до 500 символов")

type Order struct {
	ID            string    `json:"id"`
	UserID        string    `json:"user_id"`
	AmountKopecks int64     `json:"amount_kopecks"`
	Description   string    `json:"description"`
	Status        Status    `json:"status"`
	FailureReason string    `json:"failure_reason,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
}

func NewOrder(id, userID, description string, amount int64, now time.Time) (Order, error) {
	description = strings.TrimSpace(description)
	if id == "" || !contracts.ValidUserID(userID) || amount <= 0 || description == "" || len([]rune(description)) > 500 {
		return Order{}, ErrInvalidOrder
	}
	return Order{ID: id, UserID: userID, Description: description, AmountKopecks: amount, Status: New, CreatedAt: now.UTC()}, nil
}

func ResolvedStatus(success bool) Status {
	if success {
		return Finished
	}
	return Cancelled
}
