-- +migrate Up

ALTER TABLE outbox ADD COLUMN claimed_at TIMESTAMP;
