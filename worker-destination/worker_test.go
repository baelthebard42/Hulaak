package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	worker_nats "github.com/baelthebard42/Hulaak/worker-destination/nats"
	"github.com/baelthebard42/Hulaak/worker-destination/testutil"
	"github.com/nats-io/nats.go"
)

// Runs the real worker against one healthy and one failing endpoint.
func TestWorkerSendsWebhooksAndAcksOnlySuccesses(t *testing.T) {
	url, js := testutil.NATS(t)
	t.Setenv("NATS_URL", url)
	t.Setenv("DATABASE_URL", "unused")

	if _, err := js.AddStream(&nats.StreamConfig{Name: testutil.Stream, Subjects: []string{"webhook.>"}}); err != nil {
		t.Fatal(err)
	}
	results, err := js.SubscribeSync("webhook.delivery.state")
	if err != nil {
		t.Fatal(err)
	}

	codes := map[string]int{"good": http.StatusOK, "bad": http.StatusInternalServerError}
	for id, code := range codes {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }))
		defer srv.Close()
		b, err := json.Marshal(worker_nats.WebhookReceiveEvent{Delivery_id: id, Endpoint: srv.URL, Payload: json.RawMessage(`{}`)})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := js.Publish("webhook.delivery.payload", b); err != nil {
			t.Fatal(err)
		}
	}

	go main() // loops until the test process exits

	got := map[string]worker_nats.DeliveryResultEvent{}
	for range codes {
		msg, err := results.NextMsg(10 * time.Second)
		if err != nil {
			t.Fatal(err)
		}
		var e worker_nats.DeliveryResultEvent
		if err := json.Unmarshal(msg.Data, &e); err != nil {
			t.Fatal(err)
		}
		got[e.Delivery_id] = e
	}
	if !got["good"].Succeeded || got["bad"].Succeeded || got["bad"].Error_message != "non-success status: 500" {
		t.Errorf("results = %+v", got)
	}

	// The failed message stays pending, which is what makes JetStream retry it.
	deadline := time.Now().Add(5 * time.Second)
	for {
		info, err := js.ConsumerInfo(testutil.Stream, "worker-destination")
		if err != nil {
			t.Fatal(err)
		}
		if info.NumAckPending == 1 && info.NumPending == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d messages unacknowledged, want only the failed one", info.NumAckPending)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
