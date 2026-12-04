// Package idempotency implements Idempotency-Key handling (Redis 24h + Postgres).
package idempotency

const Header = "Idempotency-Key"

// TODO: store (key, user, request_hash) -> response; same key + different body -> 422.
