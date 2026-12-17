package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"vyshmarket/internal/payments/application"
	"vyshmarket/internal/payments/infrastructure"
	"vyshmarket/internal/platform/db"
	"vyshmarket/internal/platform/rabbit"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	startup, cancel := context.WithTimeout(ctx, 60*time.Second)
	connection, err := db.Open(startup, os.Getenv("DATABASE_URL"), infrastructure.Schema())
	cancel()
	if err != nil {
		log.Fatal(err)
	}
	defer connection.Close()
	service := application.New(infrastructure.Postgres{DB: connection})
	amqpURL := os.Getenv("AMQP_URL")
	go rabbit.RunPublisher(ctx, connection, amqpURL)
	go rabbit.RunConsumer(ctx, amqpURL, rabbit.PaymentsQueue, infrastructure.HandleOrder(service))
	go infrastructure.RunInbox(ctx, service)
	server := &http.Server{Addr: ":8082", Handler: infrastructure.Handler(service, connection), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 20 * time.Second, WriteTimeout: 20 * time.Second}
	go func() {
		<-ctx.Done()
		shutdown, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		_ = server.Shutdown(shutdown)
	}()
	log.Println("payments: слушаем :8082")
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}
