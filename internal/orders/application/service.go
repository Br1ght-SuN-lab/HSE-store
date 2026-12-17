package application

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"time"

	"vyshmarket/internal/contracts"
	"vyshmarket/internal/orders/domain"
)

var ErrNotFound = errors.New("заказ не найден")
var ErrInvalidEvent = errors.New("некорректный результат оплаты")

type Repository interface {
	Create(context.Context, domain.Order, contracts.OrderCreated) error
	List(context.Context, string) ([]domain.Order, error)
	Get(context.Context, string, string) (domain.Order, error)
	Resolve(context.Context, contracts.PaymentResolved) error
}

type Service struct{ repo Repository }

func New(repo Repository) *Service { return &Service{repo: repo} }

func (s *Service) Create(ctx context.Context, userID, description string, amount int64) (domain.Order, error) {
	var random [16]byte
	_, err := rand.Read(random[:])
	if err != nil {
		return domain.Order{}, err
	}
	id := hex.EncodeToString(random[:])
	order, err := domain.NewOrder(id, userID, description, amount, time.Now())
	if err != nil {
		return domain.Order{}, err
	}
	event := contracts.OrderCreated{EventID: "order-created-" + id, OrderID: id, UserID: userID, AmountKopecks: amount}
	if err := s.repo.Create(ctx, order, event); err != nil {
		return domain.Order{}, err
	}
	return order, nil
}

func (s *Service) List(ctx context.Context, userID string) ([]domain.Order, error) {
	return s.repo.List(ctx, userID)
}

func (s *Service) Get(ctx context.Context, userID, orderID string) (domain.Order, error) {
	return s.repo.Get(ctx, userID, orderID)
}

func (s *Service) Resolve(ctx context.Context, event contracts.PaymentResolved) error {
	if event.EventID == "" || event.OrderID == "" || !contracts.ValidUserID(event.UserID) {
		return ErrInvalidEvent
	}
	return s.repo.Resolve(ctx, event)
}
