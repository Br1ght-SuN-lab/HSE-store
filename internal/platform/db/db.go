package db

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

func Open(ctx context.Context, dsn, schema string) (*sql.DB, error) {
	conn, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, err
	}
	conn.SetMaxOpenConns(20)
	conn.SetMaxIdleConns(10)
	for {
		if err = conn.PingContext(ctx); err == nil {
			break
		}
		select {
		case <-ctx.Done():
			conn.Close()
			return nil, fmt.Errorf("подключение к PostgreSQL: %w", err)
		case <-time.After(500 * time.Millisecond):
		}
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		conn.Close()
		return nil, err
	}
	defer tx.Rollback()
	for _, statement := range strings.Split(schema, ";") {
		if strings.TrimSpace(statement) == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			conn.Close()
			return nil, fmt.Errorf("создание таблиц: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		conn.Close()
		return nil, fmt.Errorf("фиксация схемы: %w", err)
	}
	return conn, nil
}
