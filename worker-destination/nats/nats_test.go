package worker_nats

import (
	"slices"
	"testing"
	"time"

	"github.com/baelthebard42/Hulaak/worker-destination/testutil"
	"github.com/nats-io/nats.go"
)

// JetStream performs the retries, so the consumer settings are the retry policy.
func TestSubscribeSetsRetryPolicy(t *testing.T) {
	url, js := testutil.NATS(t)
	n, err := NewNATSConnection(url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(n.Close)

	const subject, consumer = "webhook.delivery.payload", "worker-destination"

	// A consumer left behind by an old build, with no filter, must be replaced.
	if err := n.EnsureStream(testutil.Stream); err != nil {
		t.Fatal(err)
	}
	if _, err := js.AddConsumer(testutil.Stream, &nats.ConsumerConfig{Durable: consumer, AckPolicy: nats.AckExplicitPolicy}); err != nil {
		t.Fatal(err)
	}
	if _, err := n.SubscribeWithDurableConsumer(subject, consumer, testutil.Stream); err != nil {
		t.Fatal(err)
	}

	info, err := js.ConsumerInfo(testutil.Stream, consumer)
	if err != nil {
		t.Fatal(err)
	}
	c := info.Config
	var backoff []time.Duration
	for _, m := range []int{1, 2, 4, 8, 16, 30, 60} {
		backoff = append(backoff, time.Duration(m)*time.Minute)
	}
	if c.FilterSubject != subject || c.AckPolicy != nats.AckExplicitPolicy || c.MaxDeliver != 10 || !slices.Equal(c.BackOff, backoff) {
		t.Errorf("consumer config = %+v", c)
	}
}
