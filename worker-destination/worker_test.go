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

func TestWorkerSendsWebhookToEndpoint(t *testing.T) {
	testutil.KnownBug(t, "the SendWebhook call in main is commented out, so deliveries are marked successful without being sent")
	url, js := testutil.NATS(t)
	t.Setenv("NATS_URL", url)
	t.Setenv("DATABASE_URL", "unused")

	hit := make(chan struct{}, 10)
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hit <- struct{}{} }))
	defer srv.Close()

	if _, err := js.AddStream(&nats.StreamConfig{Name: testutil.Stream, Subjects: []string{"webhook.>"}}); err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(worker_nats.WebhookReceiveEvent{Delivery_id: "d-1", Endpoint: srv.URL, Payload: json.RawMessage(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := js.Publish("webhook.delivery.payload", b); err != nil {
		t.Fatal(err)
	}

	go main() // loops until the test process exits

	select {
	case <-hit:
	case <-time.After(10 * time.Second):
		t.Fatal("endpoint was never called")
	}
}
