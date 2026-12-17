CREATE TABLE IF NOT EXISTS accounts (
    user_id TEXT PRIMARY KEY,
    balance_kopecks BIGINT NOT NULL DEFAULT 0 CHECK (balance_kopecks >= 0)
);
CREATE TABLE IF NOT EXISTS payment_inbox (
    event_id TEXT PRIMARY KEY,
    order_id TEXT NOT NULL,
    user_id TEXT NOT NULL,
    amount_kopecks BIGINT NOT NULL CHECK (amount_kopecks > 0),
    received_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    processed_at TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS payments_pending ON payment_inbox(received_at, event_id) WHERE processed_at IS NULL;
CREATE TABLE IF NOT EXISTS payment_results (
    order_id TEXT PRIMARY KEY,
    user_id TEXT NOT NULL,
    amount_kopecks BIGINT NOT NULL,
    succeeded BOOLEAN NOT NULL DEFAULT FALSE,
    reason TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS outbox_events (
    id TEXT PRIMARY KEY,
    routing_key TEXT NOT NULL,
    payload BYTEA NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    published_at TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS payments_unpublished ON outbox_events(created_at, id) WHERE published_at IS NULL;
