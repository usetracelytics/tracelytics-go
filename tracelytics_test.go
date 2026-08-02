package tracelytics

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestClientCaptureError(t *testing.T) {
	var receivedPayload map[string]interface{}
	var authHeader string

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader = r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&receivedPayload)

		w.WriteHeader(http.StatusCreated)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"event_id":"test-event-123"}}`))
	}))
	defer server.Close()

	client := New(Config{
		APIKey:      "test_key_123",
		Endpoint:    server.URL,
		Environment: "test",
		Release:     "1.0.0-test",
		Enabled:     true,
		Timeout:     1 * time.Second,
	})

	eventID := client.CaptureError(errors.New("something went wrong"), map[string]interface{}{
		"tag_key": "tag_val",
	})

	if eventID != "test-event-123" {
		t.Fatalf("expected eventID 'test-event-123', got '%s'", eventID)
	}

	if authHeader != "Bearer test_key_123" {
		t.Fatalf("expected Auth header 'Bearer test_key_123', got '%s'", authHeader)
	}

	if receivedPayload["title"] != "Error: something went wrong" {
		t.Fatalf("unexpected title: %v", receivedPayload["title"])
	}
}

func TestHTTPMiddleware(t *testing.T) {
	var captured bool

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		captured = true
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"event_id":"evt-panic-123"}`))
	}))
	defer server.Close()

	client := New(Config{
		APIKey:   "test_key",
		Endpoint: server.URL,
		Enabled:  true,
	})

	handler := HTTPMiddleware(client)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("boom panic!")
	}))

	req := httptest.NewRequest("GET", "/test-panic", nil)
	rr := httptest.NewRecorder()

	defer func() {
		if r := recover(); r == nil {
			t.Fatal("expected panic to propagate")
		}
		if !captured {
			t.Fatal("expected error to be captured by server")
		}
	}()

	handler.ServeHTTP(rr, req)
}
