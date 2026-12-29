package events

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"

	"github.com/baelthebard42/Hulaak/control/internal/testutil"
	"github.com/google/uuid"
)

func newEvent(user string) Event {
	return Event{
		Event_ID:          uuid.NewString(),
		Event_Type:        "order.created",
		Event_Source:      user,
		Event_Destination: "shop",
		Payload:           json.RawMessage(`{"n":1}`),
	}
}

func setup(t *testing.T) (*sql.DB, *Repository, string) {
	t.Helper()
	db := testutil.DB(t)
	return db, NewRepository(db), testutil.User(t, db)
}

func registerEndpoint(t *testing.T, repo *Repository, user string) {
	t.Helper()
	ctx := context.WithValue(context.Background(), "userID", user) // key set by middleware.RequireAuth
	if err := repo.PostEndpoint(ctx, "shop", "order.created", "http://example.test/hook"); err != nil {
		t.Fatal(err)
	}
}

func assertCounts(t *testing.T, db *sql.DB, want int) {
	t.Helper()
	for _, table := range []string{"events", "delivery", "outbox"} {
		if got := testutil.Count(t, db, table); got != want {
			t.Errorf("%s has %d rows, want %d", table, got, want)
		}
	}
}

func TestPostEventWritesEventDeliveryAndOutbox(t *testing.T) {
	db, repo, user := setup(t)
	registerEndpoint(t, repo, user)

	e, err := repo.PostEvent(context.Background(), newEvent(user))
	if err != nil {
		t.Fatal(err)
	}
	if e.Received_At == "" {
		t.Error("Received_At not filled in")
	}
	assertCounts(t, db, 1)

	var status, outboxStatus, endpoint string
	err = db.QueryRow(`SELECT d.status, o.status, o.endpoint
		FROM delivery d JOIN outbox o ON o.delivery_id = d.id WHERE d.event_id = $1`, e.Event_ID).
		Scan(&status, &outboxStatus, &endpoint)
	if err != nil {
		t.Fatal(err)
	}
	if status != "pending" || outboxStatus != "unprocessed" || endpoint != "http://example.test/hook" {
		t.Errorf("got delivery=%s outbox=%s endpoint=%s", status, outboxStatus, endpoint)
	}
}

func TestPostEventWithoutEndpointWritesNothing(t *testing.T) {
	db, repo, user := setup(t)
	if _, err := repo.PostEvent(context.Background(), newEvent(user)); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("err = %v, want sql.ErrNoRows", err)
	}
	assertCounts(t, db, 0)
}

func TestPostEventRollsBackWhenOutboxInsertFails(t *testing.T) {
	db, repo, user := setup(t)
	registerEndpoint(t, repo, user)
	testutil.Exec(t, db, `ALTER TABLE outbox ADD CONSTRAINT reject_all CHECK (false)`)

	if _, err := repo.PostEvent(context.Background(), newEvent(user)); err == nil {
		t.Fatal("expected an error")
	}
	assertCounts(t, db, 0)
}
