package lazy

import (
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

type testCloser struct {
	closed atomic.Int32
}

func (c *testCloser) Close() error {
	c.closed.Add(1)
	return nil
}

func TestLazyStartAndIdleSleep(t *testing.T) {
	var starts atomic.Int32
	tc := &testCloser{}

	h := New(40*time.Millisecond, func() (http.Handler, io.Closer, error) {
		starts.Add(1)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("ok"))
		}), tc, nil
	})
	defer h.Close()

	if got := h.State(); got != "sleeping" {
		t.Fatalf("expected initial state sleeping, got %q", got)
	}
	if starts.Load() != 0 {
		t.Fatalf("expected 0 starts before first request")
	}

	// First request wakes service
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "ok" {
		t.Fatalf("unexpected response: %d %q", rec.Code, rec.Body.String())
	}
	if h.State() != "active" || starts.Load() != 1 {
		t.Fatalf("expected active state and 1 start, got state=%s starts=%d", h.State(), starts.Load())
	}

	// Second request reuses active instance
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, "/", nil))
	if starts.Load() != 1 {
		t.Fatalf("expected 1 start, got %d", starts.Load())
	}

	// Wait for idle timeout -> goes back to sleep
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		if h.State() == "sleeping" {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if h.State() != "sleeping" || tc.closed.Load() != 1 {
		t.Fatalf("expected sleeping after idle timeout; state=%s closed=%d", h.State(), tc.closed.Load())
	}
}
