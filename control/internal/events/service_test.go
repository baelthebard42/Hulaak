package events

import (
	"context"
	"errors"
	"testing"

	"github.com/baelthebard42/Hulaak/control/internal/testutil"
	"github.com/baelthebard42/Hulaak/control/internal/utils"
)

func TestEventServiceEndpointLifecycle(t *testing.T) {
	db := testutil.DB(t)
	repo := NewRepository(db)
	service := NewEventService(*repo)
	user := testutil.User(t, db)
	ctx := utils.WithUserID(context.Background(), user)

	if err := service.PostEndpoint(ctx, "shop", "order.created", "https://example.test/hook"); err != nil {
		t.Fatal(err)
	}
	if got := testutil.Count(t, db, "endpoints"); got != 1 {
		t.Errorf("endpoints has %d rows, want 1", got)
	}

	if err := service.PostEndpoint(ctx, "shop", "order.created", "https://example.test/other"); !errors.Is(err, ErrEndpointExists) {
		t.Errorf("duplicate err = %v, want ErrEndpointExists", err)
	}

	endpoints, err := service.ListEndpoints(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(endpoints) != 1 || endpoints[0].Destination_Ref != "shop" || endpoints[0].Event_Type != "order.created" || endpoints[0].Endpoint != "https://example.test/hook" {
		t.Errorf("endpoints = %+v", endpoints)
	}

	if err := service.DeleteEndpoint(ctx, "shop", "order.created"); err != nil {
		t.Fatal(err)
	}
	if err := service.DeleteEndpoint(ctx, "shop", "order.created"); !errors.Is(err, ErrEndpointNotFound) {
		t.Errorf("repeat delete err = %v, want ErrEndpointNotFound", err)
	}

	if err := service.PostEndpoint(context.Background(), "shop", "order.created", "https://example.test/hook"); !errors.Is(err, ErrMissingUserID) {
		t.Errorf("missing user post err = %v, want ErrMissingUserID", err)
	}
	if _, err := service.ListEndpoints(context.Background()); !errors.Is(err, ErrMissingUserID) {
		t.Errorf("missing user list err = %v, want ErrMissingUserID", err)
	}
	if err := service.DeleteEndpoint(context.Background(), "shop", "order.created"); !errors.Is(err, ErrMissingUserID) {
		t.Errorf("missing user delete err = %v, want ErrMissingUserID", err)
	}
}
