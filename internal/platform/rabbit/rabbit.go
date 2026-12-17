package rabbit

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

const (
	exchange      = "vyshmarket.events"
	deadExchange  = "vyshmarket.dead"
	OrdersQueue   = "vyshmarket.orders"
	PaymentsQueue = "vyshmarket.payments"
)

var ErrInvalidMessage = errors.New("некорректное событие")

// Setup declares the same durable topology for all workers after every reconnect.
func Setup(ch *amqp.Channel) error {
	if err := ch.ExchangeDeclare(exchange, "direct", true, false, false, false, nil); err != nil {
		return err
	}
	if err := ch.ExchangeDeclare(deadExchange, "fanout", true, false, false, false, nil); err != nil {
		return err
	}
	if _, err := ch.QueueDeclare("vyshmarket.dead.letters", true, false, false, false, nil); err != nil {
		return err
	}
	if err := ch.QueueBind("vyshmarket.dead.letters", "", deadExchange, false, nil); err != nil {
		return err
	}
	for _, spec := range []struct{ queue, key string }{
		{PaymentsQueue, "order.created"},
		{OrdersQueue, "payment.resolved"},
	} {
		args := amqp.Table{"x-dead-letter-exchange": deadExchange}
		if _, err := ch.QueueDeclare(spec.queue, true, false, false, false, args); err != nil {
			return err
		}
		if err := ch.QueueBind(spec.queue, spec.key, exchange, false, nil); err != nil {
			return err
		}
	}
	return nil
}

type publisher struct {
	conn     *amqp.Connection
	ch       *amqp.Channel
	confirms <-chan amqp.Confirmation
	returned <-chan amqp.Return
}

func openPublisher(url string) (*publisher, error) {
	conn, err := amqp.Dial(url)
	if err != nil {
		return nil, err
	}
	ch, err := conn.Channel()
	if err != nil {
		conn.Close()
		return nil, err
	}
	if err := Setup(ch); err != nil {
		ch.Close()
		conn.Close()
		return nil, err
	}
	if err := ch.Confirm(false); err != nil {
		ch.Close()
		conn.Close()
		return nil, err
	}
	return &publisher{conn, ch, ch.NotifyPublish(make(chan amqp.Confirmation, 1)), ch.NotifyReturn(make(chan amqp.Return, 1))}, nil
}

func (p *publisher) close() {
	_ = p.ch.Close()
	_ = p.conn.Close()
}

func (p *publisher) publish(ctx context.Context, id, key string, payload []byte) error {
	if err := p.ch.PublishWithContext(ctx, exchange, key, true, false, amqp.Publishing{
		MessageId: id, ContentType: "application/json", DeliveryMode: amqp.Persistent, Body: payload,
	}); err != nil {
		return err
	}
	for {
		select {
		case returned, ok := <-p.returned:
			if !ok {
				return errors.New("канал RabbitMQ закрыт")
			}
			return fmt.Errorf("сообщение не доставлено в очередь: %s", returned.ReplyText)
		case confirmation, ok := <-p.confirms:
			if !ok || !confirmation.Ack {
				return errors.New("брокер не подтвердил публикацию")
			}
			select {
			case returned := <-p.returned:
				return fmt.Errorf("сообщение не маршрутизировано: %s", returned.ReplyText)
			default:
			}
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// publishOne holds the database row lock through broker confirmation. If the
// process dies after publish but before commit, the event is sent again.
func publishOne(ctx context.Context, db *sql.DB, p *publisher) (bool, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var id, key string
	var payload []byte
	err = tx.QueryRowContext(ctx, `SELECT id,routing_key,payload FROM outbox_events WHERE published_at IS NULL
		ORDER BY created_at,id LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&id, &key, &payload)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := p.publish(ctx, id, key, payload); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE outbox_events SET published_at=NOW() WHERE id=$1`, id); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

func pause(ctx context.Context, delay time.Duration) {
	t := time.NewTimer(delay)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

// RunPublisher retries unpublished rows and broker connections until shutdown.
func RunPublisher(ctx context.Context, db *sql.DB, url string) {
	for ctx.Err() == nil {
		p, err := openPublisher(url)
		if err != nil {
			log.Printf("outbox: ожидаем RabbitMQ: %v", err)
			pause(ctx, time.Second)
			continue
		}
		for ctx.Err() == nil {
			step, cancel := context.WithTimeout(ctx, 8*time.Second)
			found, err := publishOne(step, db, p)
			cancel()
			if err != nil {
				log.Printf("outbox: повторим публикацию: %v", err)
				break
			}
			if !found {
				pause(ctx, 200*time.Millisecond)
			}
		}
		p.close()
		pause(ctx, time.Second)
	}
}

// RunConsumer acknowledges only after the handler durably commits. Broken
// messages go to the dead-letter queue, temporary failures are redelivered.
func RunConsumer(ctx context.Context, url, queue string, handler func(context.Context, []byte) error) {
	for ctx.Err() == nil {
		conn, err := amqp.Dial(url)
		if err != nil {
			log.Printf("consumer %s: ожидаем RabbitMQ: %v", queue, err)
			pause(ctx, time.Second)
			continue
		}
		ch, err := conn.Channel()
		if err == nil {
			err = Setup(ch)
		}
		if err == nil {
			err = ch.Qos(10, 0, false)
		}
		var deliveries <-chan amqp.Delivery
		if err == nil {
			deliveries, err = ch.Consume(queue, "", false, false, false, false, nil)
		}
		if err != nil {
			log.Printf("consumer %s: подписка: %v", queue, err)
		} else {
		consume:
			for {
				select {
				case <-ctx.Done():
					break consume
				case delivery, ok := <-deliveries:
					if !ok {
						break consume
					}
					step, cancel := context.WithTimeout(ctx, 8*time.Second)
					err := handler(step, delivery.Body)
					cancel()
					if err == nil {
						_ = delivery.Ack(false)
					} else if errors.Is(err, ErrInvalidMessage) {
						log.Printf("consumer %s: ошибочное сообщение: %v", queue, err)
						_ = delivery.Nack(false, false)
					} else {
						log.Printf("consumer %s: повтор после ошибки: %v", queue, err)
						_ = delivery.Nack(false, true)
						pause(ctx, 500*time.Millisecond)
					}
				}
			}
		}
		if ch != nil {
			_ = ch.Close()
		}
		_ = conn.Close()
		pause(ctx, time.Second)
	}
}
