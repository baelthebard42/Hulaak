package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"time"

	"github.com/baelthebard42/Hulaak/control/internal/events"
	"github.com/baelthebard42/Hulaak/control/internal/utils"
)

var eventTypePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,254}$`)

type EventHandler struct {
	service events.EventService
}

func NewEventHandler(service events.EventService) *EventHandler {
	return &EventHandler{service: service}
}

type ReceiveEventRequest struct {
	Event_Type        string          `json:"event_type"`
	Event_Destination string          `json:"event_destination"`
	Payload           json.RawMessage `json:"payload"`
}

type PostEndpointRequest struct {
	DestinationRef string `json:"destination_ref"`
	EventType      string `json:"event_type"`
	Endpoint       string `json:"endpoint"`
}

func (h *EventHandler) ReceiveEvent(w http.ResponseWriter, r *http.Request) {

	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req ReceiveEventRequest

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}

	if req.Event_Destination == "" || req.Event_Type == "" || req.Payload == nil {

		http.Error(w, "Certain fields are missing. Must include: destination, type, payload", http.StatusBadRequest)
		return

	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	userID, ok := utils.UserIDFromContext(ctx)
	if !ok || userID == "" {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	e, err := h.service.PostEvent(ctx, req.Event_Type, userID, req.Event_Destination, req.Payload)

	if err != nil {
		log.Printf("Failed to enter to database: %v", err)
		http.Error(w, "Error entering event to database, please try again", http.StatusBadRequest)
		return
	}

	w.Header().Set("content-type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(e)
}

func validEventType(eventType string) bool {
	return eventTypePattern.MatchString(eventType)
}

func validEndpointURL(rawURL string) bool {
	if len(rawURL) > 255 {
		return false
	}
	parsed, err := url.ParseRequestURI(rawURL)
	if err != nil {
		return false
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return false
	}
	return parsed.Host != ""
}

func (h *EventHandler) PostEndpoint(w http.ResponseWriter, r *http.Request) {

	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req PostEndpointRequest

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}

	if req.DestinationRef == "" || req.EventType == "" || req.Endpoint == "" {

		http.Error(w, "Certain fields are missing. Must include: destination_ref, event_type, endpoint where the event must be sent", http.StatusBadRequest)
		return

	}

	if !validEventType(req.EventType) {
		http.Error(w, "invalid event_type: use alphanumeric characters and . _ : -", http.StatusBadRequest)
		return
	}

	if !validEndpointURL(req.Endpoint) {
		http.Error(w, "invalid endpoint: must be a valid http or https URL", http.StatusBadRequest)
		return
	}

	if _, ok := utils.UserIDFromContext(r.Context()); !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	err := h.service.PostEndpoint(ctx, req.DestinationRef, req.EventType, req.Endpoint)

	if err != nil {
		if errors.Is(err, events.ErrEndpointExists) {
			http.Error(w, "endpoint already exists for this destination_ref and event_type", http.StatusConflict)
			return
		}
		if errors.Is(err, events.ErrMissingUserID) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		log.Printf("Failed to enter database: %v", err)
		http.Error(w, "The endpoint could not be registered", http.StatusBadRequest)
		return

	}

	w.Header().Set("content-type", "application/json")
	w.WriteHeader(http.StatusCreated)
	return

}

func (h *EventHandler) ListEndpoints(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if _, ok := utils.UserIDFromContext(r.Context()); !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	endpoints, err := h.service.ListEndpoints(ctx)
	if err != nil {
		if errors.Is(err, events.ErrMissingUserID) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		log.Printf("Failed to list endpoints: %v", err)
		http.Error(w, "The endpoints could not be listed", http.StatusInternalServerError)
		return
	}

	w.Header().Set("content-type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(endpoints)
}

func (h *EventHandler) DeleteEndpoint(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if _, ok := utils.UserIDFromContext(r.Context()); !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	destinationRef := r.URL.Query().Get("destination_ref")
	eventType := r.URL.Query().Get("event_type")
	if destinationRef == "" || eventType == "" {
		var req PostEndpointRequest
		if r.Body != nil {
			if err := json.NewDecoder(r.Body).Decode(&req); err == nil {
				if destinationRef == "" {
					destinationRef = req.DestinationRef
				}
				if eventType == "" {
					eventType = req.EventType
				}
			}
		}
	}

	if destinationRef == "" || eventType == "" {
		http.Error(w, "destination_ref and event_type are required", http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	err := h.service.DeleteEndpoint(ctx, destinationRef, eventType)
	if err != nil {
		if errors.Is(err, events.ErrEndpointNotFound) {
			http.Error(w, "endpoint not found", http.StatusNotFound)
			return
		}
		if errors.Is(err, events.ErrMissingUserID) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		log.Printf("Failed to delete endpoint: %v", err)
		http.Error(w, "The endpoint could not be deleted", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}
