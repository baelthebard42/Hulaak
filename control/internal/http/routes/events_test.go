package routes

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/baelthebard42/Hulaak/control/internal/events"
	controlhttp "github.com/baelthebard42/Hulaak/control/internal/http"
	"github.com/baelthebard42/Hulaak/control/internal/http/handlers"
	"github.com/baelthebard42/Hulaak/control/internal/testutil"
	"github.com/baelthebard42/Hulaak/control/internal/utils"
)

func TestEndpointRoutesDispatchAuthenticatedMethods(t *testing.T) {
	t.Setenv("JWT_SECRET", "test-secret")

	db := testutil.DB(t)
	user := testutil.User(t, db)
	repo := events.NewRepository(db)
	service := events.NewEventService(*repo)
	h := handlers.NewEventHandler(*service)
	router := controlhttp.NewRouter(RegisterEventRoutes(h))

	token, err := utils.GenerateJWTKey(user, "test-secret")
	if err != nil {
		t.Fatal(err)
	}
	cookie := &http.Cookie{Name: "access_token", Value: token}

	do := func(method, target, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target, strings.NewReader(body))
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	rec := do(http.MethodPost, "/endpoint",
		`{"destination_ref":"shop","event_type":"order.created","endpoint":"https://example.test/hook"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST status = %d, want %d: %s", rec.Code, http.StatusCreated, rec.Body.String())
	}

	rec = do(http.MethodGet, "/endpoint", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"destination_ref":"shop"`) {
		t.Errorf("GET body = %s", rec.Body.String())
	}

	rec = do(http.MethodDelete, "/endpoint?destination_ref=shop&event_type=order.created", "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE status = %d, want %d: %s", rec.Code, http.StatusNoContent, rec.Body.String())
	}

	if got := testutil.Count(t, db, "endpoints"); got != 0 {
		t.Errorf("endpoints has %d rows, want 0", got)
	}

	// Unauthenticated requests must be rejected by the route middleware.
	req := httptest.NewRequest(http.MethodGet, "/endpoint", nil)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code < 400 {
		t.Errorf("unauthenticated GET status = %d, want error", rec.Code)
	}
}
