package events

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"

	"github.com/baelthebard42/Hulaak/control/internal/testutil"
	"github.com/baelthebard42/Hulaak/control/internal/utils"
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
	ctx := utils.WithUserID(context.Background(), user)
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

func TestPostEndpointStoresEndpointForContextUser(t *testing.T) {
	db, repo, user := setup(t)
	ctx := utils.WithUserID(context.Background(), user)

	if err := repo.PostEndpoint(ctx, "shop", "order.created", "https://example.test/hook"); err != nil {
		t.Fatal(err)
	}

	var source, destination, eventType, endpoint string
	err := db.QueryRow(`SELECT source::text, destination_reference, event_type, endpoint_url
		FROM endpoints`).Scan(&source, &destination, &eventType, &endpoint)
	if err != nil {
		t.Fatal(err)
	}
	if source != user || destination != "shop" || eventType != "order.created" || endpoint != "https://example.test/hook" {
		t.Errorf("got source=%s destination=%s event_type=%s endpoint=%s", source, destination, eventType, endpoint)
	}
}

func TestPostEndpointRequiresTypedUserID(t *testing.T) {
	db, repo, user := setup(t)

	contexts := map[string]context.Context{
		"missing":    context.Background(),
		"string key": context.WithValue(context.Background(), "userID", user),
	}
	for name, ctx := range contexts {
		t.Run(name, func(t *testing.T) {
			err := repo.PostEndpoint(ctx, "shop", "order.created", "https://example.test/hook")
			if !errors.Is(err, ErrMissingUserID) {
				t.Errorf("err = %v, want ErrMissingUserID", err)
			}
		})
	}
	if got := testutil.Count(t, db, "endpoints"); got != 0 {
		t.Errorf("endpoints has %d rows, want 0", got)
	}
}

func TestPostEndpointDuplicateReturnsErrEndpointExists(t *testing.T) {
	db, repo, user := setup(t)
	ctx := utils.WithUserID(context.Background(), user)
	registerEndpoint(t, repo, user)

	err := repo.PostEndpoint(ctx, "shop", "order.created", "https://example.test/other")
	if !errors.Is(err, ErrEndpointExists) {
		t.Errorf("err = %v, want ErrEndpointExists", err)
	}
	if got := testutil.Count(t, db, "endpoints"); got != 1 {
		t.Errorf("endpoints has %d rows, want 1", got)
	}
}

func TestListEndpointsReturnsOnlyContextUsersEndpoints(t *testing.T) {
	db, repo, user := setup(t)
	other := testutil.User(t, db)
	ctx := utils.WithUserID(context.Background(), user)
	otherCtx := utils.WithUserID(context.Background(), other)

	if err := repo.PostEndpoint(ctx, "zshop", "order.paid", "https://example.test/z"); err != nil {
		t.Fatal(err)
	}
	if err := repo.PostEndpoint(ctx, "ashop", "order.created", "https://example.test/a"); err != nil {
		t.Fatal(err)
	}
	if err := repo.PostEndpoint(otherCtx, "shop", "order.created", "https://example.test/other"); err != nil {
		t.Fatal(err)
	}

	endpoints, err := repo.ListEndpoints(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(endpoints) != 2 {
		t.Fatalf("got %d endpoints, want 2: %+v", len(endpoints), endpoints)
	}
	if endpoints[0].Destination_Ref != "ashop" || endpoints[0].Event_Type != "order.created" || endpoints[0].Endpoint != "https://example.test/a" {
		t.Errorf("first endpoint = %+v", endpoints[0])
	}
	if endpoints[1].Destination_Ref != "zshop" || endpoints[1].Event_Type != "order.paid" || endpoints[1].Endpoint != "https://example.test/z" {
		t.Errorf("second endpoint = %+v", endpoints[1])
	}

	if _, err := repo.ListEndpoints(context.Background()); !errors.Is(err, ErrMissingUserID) {
		t.Errorf("missing user err = %v, want ErrMissingUserID", err)
	}
}

func TestDeleteEndpointOnlyDeletesContextUsersEndpoint(t *testing.T) {
	db, repo, user := setup(t)
	other := testutil.User(t, db)
	ctx := utils.WithUserID(context.Background(), user)
	otherCtx := utils.WithUserID(context.Background(), other)
	registerEndpoint(t, repo, user)

	if err := repo.DeleteEndpoint(otherCtx, "shop", "order.created"); !errors.Is(err, ErrEndpointNotFound) {
		t.Errorf("other user delete err = %v, want ErrEndpointNotFound", err)
	}
	if got := testutil.Count(t, db, "endpoints"); got != 1 {
		t.Errorf("endpoints has %d rows after other user delete, want 1", got)
	}

	if err := repo.DeleteEndpoint(context.Background(), "shop", "order.created"); !errors.Is(err, ErrMissingUserID) {
		t.Errorf("missing user delete err = %v, want ErrMissingUserID", err)
	}

	if err := repo.DeleteEndpoint(ctx, "shop", "order.created"); err != nil {
		t.Fatal(err)
	}
	if got := testutil.Count(t, db, "endpoints"); got != 0 {
		t.Errorf("endpoints has %d rows after delete, want 0", got)
	}
	if err := repo.DeleteEndpoint(ctx, "shop", "order.created"); !errors.Is(err, ErrEndpointNotFound) {
		t.Errorf("repeat delete err = %v, want ErrEndpointNotFound", err)
	}
}
