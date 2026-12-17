package domain

import "errors"

var ErrInvalidAmount = errors.New("сумма должна быть положительным целым числом копеек")

func ValidateAmount(amount int64) error {
	if amount <= 0 {
		return ErrInvalidAmount
	}
	return nil
}
