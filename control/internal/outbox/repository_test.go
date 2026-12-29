package outbox

import (
	"context"
	"sync"
	"testing"

	"github.com/baelthebard42/Hulaak/control/internal/testutil"
)

func TestClaimReturnsEachRowOnce(t *testing.T) {
	db := testutil.DB(t)
	id := testutil.Delivery(t, db)
	repo := NewRepository(db)

	jobs, err := repo.ClaimOutboxBatch(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 {
		t.Fatalf("claimed %d jobs, want 1", len(jobs))
	}
	j := jobs[0]
	if j.Delivery_id != id || j.Endpoint != "http://example.test/hook" || j.Event_type != "order.created" ||
		j.Event_source == "" || string(j.Payload) != `{"n": 1}` {
		t.Errorf("unexpected job: %+v payload=%s", j, j.Payload)
	}

	again, err := repo.ClaimOutboxBatch(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(again) != 0 {
		t.Errorf("claimed row was handed out again: %+v", again)
	}
}

func TestClaimTakesOldestFirstUpToBatchSize(t *testing.T) {
	db := testutil.DB(t)
	newer, older := testutil.Delivery(t, db), testutil.Delivery(t, db)
	testutil.Exec(t, db, `UPDATE outbox SET created_at = now() - interval '1 hour' WHERE delivery_id = $1`, older)
	repo := NewRepository(db)

	for i, want := range []string{older, newer} {
		jobs, err := repo.ClaimOutboxBatch(context.Background(), 1)
		if err != nil {
			t.Fatal(err)
		}
		if len(jobs) != 1 || jobs[0].Delivery_id != want {
			t.Fatalf("claim %d = %+v, want only %s", i, jobs, want)
		}
	}
}

func TestConcurrentClaimsDoNotOverlap(t *testing.T) {
	db := testutil.DB(t)
	const rows = 30
	for range rows {
		testutil.Delivery(t, db)
	}
	repo := NewRepository(db)

	var (
		mu   sync.Mutex
		wg   sync.WaitGroup
		seen = map[string]int{}
	)
	for range 6 {
		wg.Go(func() {
			for range rows { // bounded, so a claim that never empties still ends the test
				jobs, err := repo.ClaimOutboxBatch(context.Background(), 3)
				if err != nil {
					t.Error(err)
					return
				}
				if len(jobs) == 0 {
					return
				}
				mu.Lock()
				for _, j := range jobs {
					seen[j.Delivery_id]++
				}
				mu.Unlock()
			}
		})
	}
	wg.Wait()

	if len(seen) != rows {
		t.Errorf("claimed %d distinct rows, want %d", len(seen), rows)
	}
	for id, n := range seen {
		if n != 1 {
			t.Errorf("%s claimed %d times", id, n)
		}
	}
}

func TestClaimReclaimsProcessingRowOlderThanFiveMinutes(t *testing.T) {
	db := testutil.DB(t)
	id := testutil.Delivery(t, db)
	repo := NewRepository(db)
	ctx := context.Background()

	if jobs, err := repo.ClaimOutboxBatch(ctx, 10); err != nil || len(jobs) != 1 {
		t.Fatalf("initial claim = %+v, err=%v", jobs, err)
	}
	testutil.Exec(t, db, `UPDATE outbox SET claimed_at = now() - interval '6 minutes' WHERE delivery_id = $1`, id)

	jobs, err := repo.ClaimOutboxBatch(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 || jobs[0].Delivery_id != id {
		t.Errorf("got %+v, want stale processing row %s claimed again", jobs, id)
	}
}

func TestClaimDoesNotReclaimRecentlyClaimedProcessingRow(t *testing.T) {
	db := testutil.DB(t)
	id := testutil.Delivery(t, db)
	// An old row claimed recently must not be reclaimed based on created_at.
	testutil.Exec(t, db, `UPDATE outbox SET created_at = now() - interval '1 hour' WHERE delivery_id = $1`, id)
	repo := NewRepository(db)
	ctx := context.Background()

	if jobs, err := repo.ClaimOutboxBatch(ctx, 10); err != nil || len(jobs) != 1 {
		t.Fatalf("initial claim = %+v, err=%v", jobs, err)
	}
	testutil.Exec(t, db, `UPDATE outbox SET claimed_at = now() - interval '4 minutes' WHERE delivery_id = $1`, id)

	jobs, err := repo.ClaimOutboxBatch(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 0 {
		t.Errorf("recently claimed row was handed out again: %+v", jobs)
	}
}

func TestMarkAsUnprocessedMakesRowClaimableAgain(t *testing.T) {
	db := testutil.DB(t)
	id := testutil.Delivery(t, db)
	repo := NewRepository(db)
	ctx := context.Background()

	if _, err := repo.ClaimOutboxBatch(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if err := repo.MarkAsUnprocessed(ctx, id); err != nil {
		t.Fatal(err)
	}
	jobs, err := repo.ClaimOutboxBatch(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 || jobs[0].Delivery_id != id {
		t.Errorf("got %+v, want %s", jobs, id)
	}
}

func TestDeleteRemovesOnlyThatDelivery(t *testing.T) {
	db := testutil.DB(t)
	gone, kept := testutil.Delivery(t, db), testutil.Delivery(t, db)
	repo := NewRepository(db)

	if err := repo.DeleteThisDelivery(context.Background(), gone); err != nil {
		t.Fatal(err)
	}
	jobs, err := repo.ClaimOutboxBatch(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 || jobs[0].Delivery_id != kept {
		t.Errorf("got %+v, want only %s", jobs, kept)
	}
}
