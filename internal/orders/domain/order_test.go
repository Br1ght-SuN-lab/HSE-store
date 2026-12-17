package domain

import (
	"testing"
	"time"
)

func TestNewOrderValidatesMoneyAndDescription(t *testing.T) {
	now := time.Date(2026, 12, 17, 15, 0, 0, 0, time.FixedZone("x", 3600))
	for _, tc := range []struct {
		name, user, description string
		amount                  int64
		wantError               bool
	}{
		{"valid", "student_1", "Кружка", 199, false},
		{"zero", "student_1", "Кружка", 0, true},
		{"negative", "student_1", "Кружка", -1, true},
		{"missing description", "student_1", "  ", 1, true},
		{"invalid user", "bad/user", "Кружка", 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			order, err := NewOrder("order-id", tc.user, tc.description, tc.amount, now)
			if (err != nil) != tc.wantError {
				t.Fatalf("order=%+v err=%v", order, err)
			}
			if err == nil && (order.Status != New || order.CreatedAt.Location() != time.UTC) {
				t.Fatalf("order=%+v", order)
			}
		})
	}
}
