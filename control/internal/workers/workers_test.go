package workers

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/baelthebard42/Hulaak/control/internal/events"
	control_nats "github.com/baelthebard42/Hulaak/control/internal/nats"
	"github.com/baelthebard42/Hulaak/control/internal/outbox"
	"github.com/baelthebard42/Hulaak/control/internal/testutil"
	"github.com/nats-io/nats.go"
)

var start = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

func result(id string, ok bool, at time.Time) control_nats.DeliveryResultEvent {
	e := control_nats.DeliveryResultEvent{Delivery_id: id, Succeeded: ok, Last_attempt: at}
	if !ok {
		e.Error_message = "non-success status: 500"
	}
	return e
}

func state(t *testing.T, db *sql.DB, id string) events.DeliveryState {
	t.Helper()
	s, err := events.NewRepository(db).GetDeliveryStateFromDID(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func connect(t *testing.T) (*control_nats.NATS, nats.JetStreamContext) {
	t.Helper()
	url, js := testutil.NATS(t)
	n, err := control_nats.NewNATSConnection(url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(n.Close)
	if err := n.EnsureStream(testutil.Stream); err != nil {
		t.Fatal(err)
	}
	return n, js
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for: %s", what)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// startListener runs the listener and waits for it to stop before the test's
// database and NATS connections are closed.
func startListener(t *testing.T, db *sql.DB, n *control_nats.NATS) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		NewListener(events.NewRepository(db), n).Run(ctx)
	}()
	t.Cleanup(func() { cancel(); <-done })
}

func publish(t *testing.T, js nats.JetStreamContext, e control_nats.DeliveryResultEvent) {
	t.Helper()
	b, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := js.Publish("webhook.delivery.state", b); err != nil {
		t.Fatal(err)
	}
}

func TestRetriesAreCountedUntilSuccess(t *testing.T) {
	db := testutil.DB(t)
	id := testutil.Delivery(t, db)
	l := NewListener(events.NewRepository(db), nil)
	ctx := context.Background()

	for i := range 2 {
		if err := l.HandleDeliveryEvent(ctx, result(id, false, start.Add(time.Duration(i)*time.Minute))); err != nil {
			t.Fatal(err)
		}
	}
	s := state(t, db, id)
	if s.Status != "pending" || s.Num_attempts != 2 || s.Last_error != "non-success status: 500" {
		t.Errorf("after two failures: %+v", s)
	}

	last := start.Add(5 * time.Minute)
	if err := l.HandleDeliveryEvent(ctx, result(id, true, last)); err != nil {
		t.Fatal(err)
	}
	s = state(t, db, id)
	if s.Status != "success" || s.Num_attempts != 3 || s.Last_error != "" || !s.Last_attempt_at.Equal(last) {
		t.Errorf("after success: %+v", s)
	}
}

func TestDuplicateAndStaleResultsAreIgnored(t *testing.T) {
	for name, tc := range map[string]struct {
		first, second control_nats.DeliveryResultEvent
	}{
		"same failure twice":    {result("", false, start), result("", false, start)},
		"same with nanoseconds": {result("", false, start.Add(1400)), result("", false, start.Add(1400))},
		"older failure":         {result("", false, start), result("", false, start.Add(-time.Minute))},
		"failure after success": {result("", true, start), result("", false, start.Add(time.Minute))},
	} {
		t.Run(name, func(t *testing.T) {
			db := testutil.DB(t)
			id := testutil.Delivery(t, db)
			tc.first.Delivery_id, tc.second.Delivery_id = id, id
			l := NewListener(events.NewRepository(db), nil)

			if err := l.HandleDeliveryEvent(context.Background(), tc.first); err != nil {
				t.Fatal(err)
			}
			before := state(t, db, id)
			if err := l.HandleDeliveryEvent(context.Background(), tc.second); !errors.Is(err, ErrDuplicateEvent) {
				t.Errorf("err = %v, want ErrDuplicateEvent", err)
			}
			if after := state(t, db, id); after != before {
				t.Errorf("state changed from %+v to %+v", before, after)
			}
		})
	}
}

func TestResultForUnknownDeliveryFails(t *testing.T) {
	l := NewListener(events.NewRepository(testutil.DB(t)), nil)
	err := l.HandleDeliveryEvent(context.Background(), result("00000000-0000-0000-0000-000000000000", true, start))
	if !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("err = %v, want sql.ErrNoRows", err)
	}
}

func TestRunnerPublishesOutboxThenClearsIt(t *testing.T) {
	db := testutil.DB(t)
	id := testutil.Delivery(t, db)
	n, js := connect(t)

	NewRunner(outbox.NewRepository(db), n).processBatch(context.Background(), 50)

	msg, err := js.GetLastMsg(testutil.Stream, "webhook.delivery.payload")
	if err != nil {
		t.Fatal(err)
	}
	var got control_nats.WebhookDeliveryEvent
	if err := json.Unmarshal(msg.Data, &got); err != nil {
		t.Fatal(err)
	}
	if got.Delivery_id != id || got.Endpoint != "http://example.test/hook" || got.Event_type != "order.created" {
		t.Errorf("published %+v", got)
	}
	if c := testutil.Count(t, db, "outbox"); c != 0 {
		t.Errorf("outbox has %d rows, want 0", c)
	}
}

func TestListenerRecordsPublishedResultAndAcks(t *testing.T) {
	db := testutil.DB(t)
	id := testutil.Delivery(t, db)
	n, js := connect(t)
	startListener(t, db, n)

	publish(t, js, result(id, true, start))

	eventually(t, "delivery marked success", func() bool { return state(t, db, id).Status == "success" })
	eventually(t, "message acknowledged", func() bool {
		info, err := js.ConsumerInfo(testutil.Stream, "control")
		return err == nil && info.AckFloor.Stream == 1 && info.NumAckPending == 0
	})
}

func TestDuplicateResultIsAcked(t *testing.T) {
	db := testutil.DB(t)
	id := testutil.Delivery(t, db)
	n, js := connect(t)
	startListener(t, db, n)

	publish(t, js, result(id, true, start))
	publish(t, js, result(id, true, start))

	eventually(t, "both messages acknowledged", func() bool {
		info, err := js.ConsumerInfo(testutil.Stream, "control")
		return err == nil && info.AckFloor.Stream == 2
	})
}

func TestRetryIsAcceptedWhenWorkerIsNotInUTC(t *testing.T) {
	db := testutil.DB(t)
	id := testutil.Delivery(t, db)
	l := NewListener(events.NewRepository(db), nil)
	first := start.In(time.FixedZone("+0545", 5*3600+45*60))

	for i := range 2 {
		if err := l.HandleDeliveryEvent(context.Background(), result(id, false, first.Add(time.Duration(i)*time.Minute))); err != nil {
			t.Fatalf("attempt %d: %v", i+1, err)
		}
	}
}

func TestFailedPublishIsRetriedLater(t *testing.T) {
	db := testutil.DB(t)
	testutil.Delivery(t, db)
	n, js := connect(t)
	r := NewRunner(outbox.NewRepository(db), n)

	if err := js.DeleteStream(testutil.Stream); err != nil { // nothing accepts the publish
		t.Fatal(err)
	}
	r.processBatch(context.Background(), 50)
	if c := testutil.Count(t, db, "outbox WHERE status = 'unprocessed'"); c != 1 {
		t.Fatalf("%d unprocessed rows after a failed publish, want 1", c)
	}

	if err := n.EnsureStream(testutil.Stream); err != nil {
		t.Fatal(err)
	}
	r.processBatch(context.Background(), 50)
	if _, err := js.GetLastMsg(testutil.Stream, "webhook.delivery.payload"); err != nil {
		t.Errorf("not published on retry: %v", err)
	}
	if c := testutil.Count(t, db, "outbox"); c != 0 {
		t.Errorf("outbox has %d rows, want 0", c)
	}
}
