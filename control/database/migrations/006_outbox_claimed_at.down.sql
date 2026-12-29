-- +migrate Down

ALTER TABLE outbox DROP COLUMN claimed_at;
