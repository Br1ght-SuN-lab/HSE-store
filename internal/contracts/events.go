package contracts

// OrderCreated asks Payments to pay an already persisted order.
type OrderCreated struct {
	EventID       string `json:"event_id"`
	OrderID       string `json:"order_id"`
	UserID        string `json:"user_id"`
	AmountKopecks int64  `json:"amount_kopecks"`
}

// PaymentResolved reports the durable result of processing an order.
type PaymentResolved struct {
	EventID   string `json:"event_id"`
	OrderID   string `json:"order_id"`
	UserID    string `json:"user_id"`
	Succeeded bool   `json:"succeeded"`
	Reason    string `json:"reason,omitempty"`
}

const (
	OrderCreatedKey    = "order.created"
	PaymentResolvedKey = "payment.resolved"
)
