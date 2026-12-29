package utils

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	worker_nats "github.com/baelthebard42/Hulaak/worker-destination/nats"
	"github.com/baelthebard42/Hulaak/worker-destination/testutil"
)

func webhook(endpoint string) worker_nats.WebhookReceiveEvent {
	return worker_nats.WebhookReceiveEvent{
		Delivery_id: "d-1", Event_type: "order.created", Endpoint: endpoint, Payload: json.RawMessage(`{"n":1}`),
	}
}

func TestSendWebhookPostsJSON(t *testing.T) {
	var got worker_nats.WebhookReceiveEvent
	var method, contentType string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, contentType = r.Method, r.Header.Get("Content-Type")
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Error(err)
		}
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()

	if err := SendWebhook(webhook(srv.URL)); err != nil {
		t.Fatal(err)
	}
	if method != http.MethodPost || contentType != "application/json" {
		t.Errorf("method=%s content-type=%s", method, contentType)
	}
	if got.Delivery_id != "d-1" || string(got.Payload) != `{"n":1}` {
		t.Errorf("body = %+v payload=%s", got, got.Payload)
	}
}

func TestSendWebhookReportsFailure(t *testing.T) {
	for _, code := range []int{http.StatusNotModified, http.StatusNotFound, http.StatusInternalServerError} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }))
		if err := SendWebhook(webhook(srv.URL)); err == nil {
			t.Errorf("status %d treated as success", code)
		}
		srv.Close()
		if err := SendWebhook(webhook(srv.URL)); err == nil {
			t.Error("unreachable endpoint treated as success")
		}
	}
}

func TestPublishDeliveryState(t *testing.T) {
	url, js := testutil.NATS(t)
	n, err := worker_nats.NewNATSConnection(url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(n.Close)
	if err := n.EnsureStream(testutil.Stream); err != nil {
		t.Fatal(err)
	}

	at := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	for _, sendErr := range []error{nil, errors.New("boom")} {
		if err := PublishDeliveryState(webhook("http://example.test"), n, at, sendErr); err != nil {
			t.Fatal(err)
		}
		msg, err := js.GetLastMsg(testutil.Stream, "webhook.delivery.state")
		if err != nil {
			t.Fatal(err)
		}
		var got worker_nats.DeliveryResultEvent
		if err := json.Unmarshal(msg.Data, &got); err != nil {
			t.Fatal(err)
		}
		want := worker_nats.DeliveryResultEvent{Delivery_id: "d-1", Succeeded: sendErr == nil, Last_attempt: at}
		if sendErr != nil {
			want.Error_message = "boom"
		}
		if got != want {
			t.Errorf("published %+v, want %+v", got, want)
		}
	}
}
