package middleware

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// serve sends one GET through the logger and returns the response and logs.
func serve(t *testing.T, route, url string, h gin.HandlerFunc) (*httptest.ResponseRecorder, string) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })

	r := gin.New()
	r.Use(RequestLogger, Recovery())
	r.GET(route, h)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, url, nil))
	return w, logs.String()
}

func TestLogNeverContainsCoordinates(t *testing.T) {
	ok := func(c *gin.Context) { c.Status(http.StatusOK) }
	boom := func(c *gin.Context) { panic("boom") }
	for name, h := range map[string]gin.HandlerFunc{"success": ok, "panic": boom} {
		t.Run(name, func(t *testing.T) {
			_, logs := serve(t, "/nearby", "/nearby?lat=12.9716&lng=77.5946", h)
			if !strings.Contains(logs, `"route":"/nearby"`) {
				t.Errorf("route missing from log: %s", logs)
			}
			if strings.Contains(logs, "12.9716") || strings.Contains(logs, "77.5946") {
				t.Errorf("coordinates leaked into log: %s", logs)
			}
		})
	}
}

func TestServerErrorIsLoggedWithCauseAndRequestID(t *testing.T) {
	w, logs := serve(t, "/x", "/x", func(c *gin.Context) {
		c.Error(errors.New("database is down"))
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not load"})
	})

	var line map[string]any
	if err := json.Unmarshal([]byte(logs), &line); err != nil {
		t.Fatalf("expected exactly one JSON line, got %q", logs)
	}
	if line["level"] != "ERROR" || line["error"] != "database is down" {
		t.Errorf("cause not logged as an error: %v", line)
	}
	if id := w.Header().Get("X-Request-ID"); id == "" || id != line["request_id"] {
		t.Errorf("header ID %q doesn't match logged ID %v", id, line["request_id"])
	}
	if strings.Contains(w.Body.String(), "database is down") {
		t.Error("internal cause was sent to the client")
	}
}

func TestPanicBecomes500(t *testing.T) {
	w, logs := serve(t, "/x", "/x", func(c *gin.Context) { panic("boom") })
	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", w.Code)
	}
	if !strings.Contains(logs, "panic: boom") || !strings.Contains(logs, "logging_test.go") {
		t.Errorf("panic or its stack missing from log: %s", logs)
	}
}
