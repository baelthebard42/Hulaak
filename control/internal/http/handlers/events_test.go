package handlers

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/baelthebard42/Hulaak/control/internal/events"
	"github.com/baelthebard42/Hulaak/control/internal/testutil"
	"github.com/baelthebard42/Hulaak/control/internal/utils"
	"github.com/google/uuid"
)

func newEndpointTestHandler(t *testing.T) (*sql.DB, *EventHandler, string) {
	t.Helper()
	db := testutil.DB(t)
	repo := events.NewRepository(db)
	service := events.NewEventService(*repo)
	return db, NewEventHandler(*service), testutil.User(t, db)
}

func endpointRequest(method, target, body, userID string) *http.Request {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if userID != "" {
		req = req.WithContext(utils.WithUserID(req.Context(), userID))
	}
	req.Header.Set("content-type", "application/json")
	return req
}

func insertEndpoint(t *testing.T, db *sql.DB, user, destinationRef, eventType, endpoint string) {
	t.Helper()
	testutil.Exec(t, db, `INSERT INTO endpoints
		(endpoint_id, destination_reference, source, event_type, endpoint_url)
		VALUES ($1, $2, $3, $4, $5)`,
		uuid.NewString(), destinationRef, user, eventType, endpoint)
}

func TestPostEndpointCreatesEndpoint(t *testing.T) {
	db, h, user := newEndpointTestHandler(t)
	req := endpointRequest(http.MethodPost, "/endpoint",
		`{"destination_ref":"shop","event_type":"order.created","endpoint":"https://example.test/hook"}`, user)
	rec := httptest.NewRecorder()

	h.PostEndpoint(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusCreated, rec.Body.String())
	}
	if got := testutil.Count(t, db, "endpoints"); got != 1 {
		t.Errorf("endpoints has %d rows, want 1", got)
	}
}

func TestPostEndpointRejectsInvalidInput(t *testing.T) {
	db, h, user := newEndpointTestHandler(t)

	cases := map[string]string{
		"invalid json":       `{`,
		"missing fields":     `{"destination_ref":"shop"}`,
		"invalid url":        `{"destination_ref":"shop","event_type":"order.created","endpoint":"not-a-url"}`,
		"non-http scheme":    `{"destination_ref":"shop","event_type":"order.created","endpoint":"ftp://example.test/hook"}`,
		"missing host":       `{"destination_ref":"shop","event_type":"order.created","endpoint":"https://"}`,
		"invalid event type": `{"destination_ref":"shop","event_type":"order created!","endpoint":"https://example.test/hook"}`,
		"event type too long": `{"destination_ref":"shop","event_type":"` + strings.Repeat("a", 256) +
			`","endpoint":"https://example.test/hook"}`,
	}

	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			req := endpointRequest(http.MethodPost, "/endpoint", body, user)
			rec := httptest.NewRecorder()

			h.PostEndpoint(rec, req)

			if rec.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want %d: %s", rec.Code, http.StatusBadRequest, rec.Body.String())
			}
		})
	}
	if got := testutil.Count(t, db, "endpoints"); got != 0 {
		t.Errorf("endpoints has %d rows after invalid requests, want 0", got)
	}
}

func TestPostEndpointRequiresAuthenticatedUser(t *testing.T) {
	db, h, _ := newEndpointTestHandler(t)
	req := endpointRequest(http.MethodPost, "/endpoint",
		`{"destination_ref":"shop","event_type":"order.created","endpoint":"https://example.test/hook"}`, "")
	rec := httptest.NewRecorder()

	h.PostEndpoint(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
	if got := testutil.Count(t, db, "endpoints"); got != 0 {
		t.Errorf("endpoints has %d rows, want 0", got)
	}
}

func TestPostEndpointDuplicateReturnsConflict(t *testing.T) {
	db, h, user := newEndpointTestHandler(t)
	body := `{"destination_ref":"shop","event_type":"order.created","endpoint":"https://example.test/hook"}`

	rec := httptest.NewRecorder()
	h.PostEndpoint(rec, endpointRequest(http.MethodPost, "/endpoint", body, user))
	if rec.Code != http.StatusCreated {
		t.Fatalf("first status = %d, want %d: %s", rec.Code, http.StatusCreated, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	h.PostEndpoint(rec, endpointRequest(http.MethodPost, "/endpoint", body, user))
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate status = %d, want %d: %s", rec.Code, http.StatusConflict, rec.Body.String())
	}
	if got := testutil.Count(t, db, "endpoints"); got != 1 {
		t.Errorf("endpoints has %d rows, want 1", got)
	}
}

func TestListEndpointsReturnsAuthenticatedUsersEndpoints(t *testing.T) {
	db, h, user := newEndpointTestHandler(t)
	other := testutil.User(t, db)
	insertEndpoint(t, db, user, "shop", "order.created", "https://example.test/hook")
	insertEndpoint(t, db, other, "shop", "order.paid", "https://example.test/other")

	rec := httptest.NewRecorder()
	h.ListEndpoints(rec, endpointRequest(http.MethodGet, "/endpoint", "", user))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var got []events.Endpoint
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d endpoints, want 1: %+v", len(got), got)
	}
	if got[0].Destination_Ref != "shop" || got[0].Event_Type != "order.created" ||
		got[0].Endpoint != "https://example.test/hook" || got[0].Endpoint_ID == "" {
		t.Errorf("endpoint = %+v", got[0])
	}
}

func TestListEndpointsEmptyReturnsArray(t *testing.T) {
	_, h, user := newEndpointTestHandler(t)
	rec := httptest.NewRecorder()
	h.ListEndpoints(rec, endpointRequest(http.MethodGet, "/endpoint", "", user))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if got := strings.TrimSpace(rec.Body.String()); got != "[]" {
		t.Errorf("body = %q, want []", got)
	}
}

func TestDeleteEndpointRemovesEndpoint(t *testing.T) {
	db, h, user := newEndpointTestHandler(t)
	insertEndpoint(t, db, user, "shop", "order.created", "https://example.test/hook")

	rec := httptest.NewRecorder()
	h.DeleteEndpoint(rec, endpointRequest(http.MethodDelete,
		"/endpoint?destination_ref=shop&event_type=order.created", "", user))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusNoContent, rec.Body.String())
	}
	if got := testutil.Count(t, db, "endpoints"); got != 0 {
		t.Errorf("endpoints has %d rows, want 0", got)
	}

	rec = httptest.NewRecorder()
	h.DeleteEndpoint(rec, endpointRequest(http.MethodDelete,
		"/endpoint?destination_ref=shop&event_type=order.created", "", user))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("repeat status = %d, want %d: %s", rec.Code, http.StatusNotFound, rec.Body.String())
	}
}

func TestDeleteEndpointWithJSONBodyAndOwnership(t *testing.T) {
	db, h, user := newEndpointTestHandler(t)
	other := testutil.User(t, db)
	insertEndpoint(t, db, user, "shop", "order.created", "https://example.test/hook")

	rec := httptest.NewRecorder()
	h.DeleteEndpoint(rec, endpointRequest(http.MethodDelete, "/endpoint",
		`{"destination_ref":"shop","event_type":"order.created"}`, other))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("other user status = %d, want %d", rec.Code, http.StatusNotFound)
	}
	if got := testutil.Count(t, db, "endpoints"); got != 1 {
		t.Errorf("endpoints has %d rows after other user delete, want 1", got)
	}

	rec = httptest.NewRecorder()
	h.DeleteEndpoint(rec, endpointRequest(http.MethodDelete, "/endpoint",
		`{"destination_ref":"shop","event_type":"order.created"}`, user))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("body delete status = %d, want %d: %s", rec.Code, http.StatusNoContent, rec.Body.String())
	}
	if got := testutil.Count(t, db, "endpoints"); got != 0 {
		t.Errorf("endpoints has %d rows, want 0", got)
	}
}

func TestDeleteEndpointRequiresIdentifierAndUser(t *testing.T) {
	_, h, user := newEndpointTestHandler(t)

	rec := httptest.NewRecorder()
	h.DeleteEndpoint(rec, endpointRequest(http.MethodDelete, "/endpoint", "", user))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("missing identifier status = %d, want %d", rec.Code, http.StatusBadRequest)
	}

	rec = httptest.NewRecorder()
	h.DeleteEndpoint(rec, endpointRequest(http.MethodDelete,
		"/endpoint?destination_ref=shop&event_type=order.created", "", ""))
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("missing user status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
}
