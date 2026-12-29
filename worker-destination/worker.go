package main

import (
	"encoding/json"
	"log"
	"time"

	"github.com/baelthebard42/Hulaak/worker-destination/config"

	worker_nats "github.com/baelthebard42/Hulaak/worker-destination/nats"
	"github.com/baelthebard42/Hulaak/worker-destination/utils"
	"github.com/nats-io/nats.go"
)

func main() {

	cfg := config.Load()

	log.Println("Worker-destination initated...")

	NATS, err := worker_nats.NewNATSConnection(cfg.NATSConnectionString)

	if err != nil {
		log.Printf("error connecting to NATS client %v", err)
		return
	}

	sub, err := NATS.SubscribeWithDurableConsumer("webhook.delivery.payload", "worker-destination", "DELIVERIES")

	if err != nil {
		log.Printf("error subscribing to events: %v", err)
		return
	}

	log.Println("Worker-destination is fully ready to pickup messages...")

	for {
		// Webhooks are sent one at a time with a 10s timeout, and JetStream redelivers
		// a message that is not acked within 1 minute. A batch must finish before that.
		msgs, err := sub.Fetch(5)

		if err != nil {
			continue
		}

		for _, msg := range msgs {
			processMessage(msg, NATS)
		}

	}

}

func processMessage(msg *nats.Msg, NATS *worker_nats.NATS) {
	log.Printf("Received delivery event: %v", string(msg.Data))

	var webhook worker_nats.WebhookReceiveEvent

	if err := json.Unmarshal(msg.Data, &webhook); err != nil {
		log.Printf("error unmarshalling received event: %v", err)
		return
	}

	last_attempt_at := time.Now()

	delivery_error := utils.SendWebhook(webhook) // sends webhook to destination

	err := utils.PublishDeliveryState(webhook, NATS, last_attempt_at, delivery_error) //need to make this robust (some mechanism to ensure this is sent to NATS later even if the NATS service is down)
	if err != nil {
		log.Printf("error updating delivery status: %v", err)
	}

	if delivery_error != nil {
		log.Printf("error sending webhook %v: %v", webhook.Delivery_id, delivery_error)
		return // no ack, so JetStream redelivers after the next backoff
	}

	log.Println("Webhook ", webhook.Delivery_id, " sent successfully to destination!!")

	msg.Ack() //acknowledgement to NATS that webhook is received by receiver
}
