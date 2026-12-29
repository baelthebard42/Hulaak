package workers

import (
	"context"
	"encoding/json"

	"log"
	"time"

	control_nats "github.com/baelthebard42/Hulaak/control/internal/nats"
	"github.com/baelthebard42/Hulaak/control/internal/outbox"
)

type Runner struct {
	repo *outbox.Repository
	nats *control_nats.NATS
}

func NewRunner(repo *outbox.Repository, nats_conn *control_nats.NATS) *Runner {
	return &Runner{repo: repo, nats: nats_conn}
}

func (r *Runner) processJob(ctx context.Context, job control_nats.WebhookDeliveryEvent) {

	job_json, err := json.Marshal(job)

	//fmt.Println("processing this job: %v", string(job_json))

	if err != nil {
		log.Printf("Error converting webhook data to json: %v", err)
		r.release(ctx, job.Delivery_id)
		return
	}

	log.Println("Publishing event: ", string(job_json))

	err = r.nats.PublishEvent("webhook.delivery.payload", job_json)

	if err != nil {
		log.Printf("Error sending outbox event to NATS: %v", err)
		r.release(ctx, job.Delivery_id)
		return
	}

	err = r.repo.DeleteThisDelivery(ctx, job.Delivery_id)

	if err != nil {
		log.Printf("Error deleting published delivery: %v", err)
	}

	return

}

// release sets a claimed row back to unprocessed so that a later batch retries it,
// even if shutdown has already been requested.
func (r *Runner) release(ctx context.Context, deliveryID string) {
	if err := r.repo.MarkAsUnprocessed(context.WithoutCancel(ctx), deliveryID); err != nil {
		log.Printf("Error returning delivery %v to the outbox: %v", deliveryID, err)
	}
}

func (r *Runner) processBatch(ctx context.Context, batch_size int) {

	jobs, err := r.repo.ClaimOutboxBatch(ctx, batch_size)

	if err != nil {
		log.Println(err)
		return
	}

	for _, job := range jobs {
		r.processJob(ctx, job)

	}

	return

}

func (r *Runner) Run(ctx context.Context) {
	ticker := time.NewTicker(time.Second) // ticker isa channel that receives a value every second

	defer ticker.Stop()

	log.Println("Starting background worker for publishing events from outbox table...")

	for {
		select { // waits for whichever event happens first
		case <-ctx.Done(): // shutdown requested i.e cancel() (returned in the main.go) is called
			return

		case <-ticker.C:
			r.processBatch(ctx, 50)
		}
	}
}
