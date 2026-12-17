package application

import (
	"context"
	"errors"

	"vyshmarket/internal/contracts"
	"vyshmarket/internal/payments/domain"
)

var (
	ErrNotFound     = errors.New("счёт не найден")
	ErrExists       = errors.New("счёт уже существует")
	ErrOverflow     = errors.New("пополнение переполнит баланс")
	ErrInvalidEvent = errors.New("некорректная команда оплаты")
)

type Repository interface {
	CreateAccount(context.Context, string) error
	Deposit(context.Context, string, int64) (int64, error)
	Balance(context.Context, string) (int64, error)
	Receive(context.Context, contracts.OrderCreated) error
	ProcessNext(context.Context) (bool, error)
}

type Service struct{ repo Repository }

func New(repo Repository) *Service { return &Service{repo: repo} }

func (s *Service) CreateAccount(ctx context.Context, userID string) error {
	if !contracts.ValidUserID(userID) {
		return errors.New("некорректный user_id")
	}
	return s.repo.CreateAccount(ctx, userID)
}

func (s *Service) Deposit(ctx context.Context, userID string, amount int64) (int64, error) {
	if err := domain.ValidateAmount(amount); err != nil {
		return 0, err
	}
	return s.repo.Deposit(ctx, userID, amount)
}

func (s *Service) Balance(ctx context.Context, userID string) (int64, error) {
	return s.repo.Balance(ctx, userID)
}

func (s *Service) Receive(ctx context.Context, event contracts.OrderCreated) error {
	if event.EventID == "" || event.OrderID == "" || !contracts.ValidUserID(event.UserID) || domain.ValidateAmount(event.AmountKopecks) != nil {
		return ErrInvalidEvent
	}
	return s.repo.Receive(ctx, event)
}

func (s *Service) ProcessNext(ctx context.Context) (bool, error) { return s.repo.ProcessNext(ctx) }
