package main

import (
	"context"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/signal"
	"syscall"
	"time"

	"vyshmarket/internal/platform/httpjson"
)

func getenv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func proxy(address string) http.Handler {
	target, err := url.Parse(address)
	if err != nil {
		log.Fatalf("неверный адрес сервиса %q: %v", address, err)
	}
	p := httputil.NewSingleHostReverseProxy(target)
	p.ErrorHandler = func(w http.ResponseWriter, _ *http.Request, err error) {
		log.Printf("сервис %s недоступен: %v", target.Host, err)
		httpjson.Error(w, 503, "Сервис временно недоступен")
	}
	p.Transport = &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		ResponseHeaderTimeout: 10 * time.Second,
		MaxIdleConnsPerHost:   20,
	}
	return p
}

func main() {
	m := http.NewServeMux()
	orders := proxy(getenv("ORDERS_URL", "http://localhost:8081"))
	payments := proxy(getenv("PAYMENTS_URL", "http://localhost:8082"))
	m.Handle("/orders", orders)
	m.Handle("/orders/", orders)
	m.Handle("/accounts", payments)
	m.Handle("/accounts/", payments)
	m.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		httpjson.Write(w, 200, map[string]string{"service": "gateway", "status": "ok"})
	})
	server := &http.Server{Addr: ":8080", Handler: m, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 30 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdown)
	}()
	log.Println("gateway: слушаем :8080")
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}
