# Hulaak

Webhook delivery system in Go. See README.md for the architecture and API.

- `control/`: HTTP API, Postgres, outbox publisher (`workers/runner.go`) and delivery result listener (`workers/listener.go`).
- `worker-destination/`: sends webhooks and reports results over NATS. It must not use the database.
- The two are separate Go modules. Message types are duplicated in each `nats/event-types.go`, so change both together.

## Commands

- `make check`: vet and all tests for both modules. It starts Postgres and NATS in Docker.
- `make test-control`, `make test-worker-destination`: one module.
- `make test-down`: remove the test containers.

## Rules

- Delivery is at least once. Never acknowledge a message or delete an outbox row before its work has succeeded.
- `events`, `delivery` and `outbox` rows are written in one transaction.
- `delivery.last_attempt_at` has no time zone. Store UTC.
- Schema changes go in a new numbered pair of files in `control/database/migrations/`. Do not edit existing ones.
- Return or log errors in background workers. `log.Fatal` there takes down the whole service.
- Add a dependency only if the issue needs it.
- Keep changes small and match the surrounding style. Run `gofmt` on files you touch.

## Tests

- Use real Postgres and NATS through the `testutil` packages, not mocks.
- A bug fix needs a test that fails without the fix.
- Never delete, skip or weaken a test to get a passing run.

## Commits

- One logical change per commit, with a message that says what changed and why.
- Do not commit build output. Use `go build ./...`, which writes no files.
