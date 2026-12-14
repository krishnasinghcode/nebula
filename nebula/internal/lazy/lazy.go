package lazy

import (
	"io"
	"net/http"
	"sync"
	"time"
)

// StartFunc initializes the underlying service and returns its HTTP handler and
// a Closer to release resources when the service goes idle or shuts down.
type StartFunc func() (http.Handler, io.Closer, error)

// Handler wraps a lazily-started HTTP service. It holds zero resources while
// sleeping, starts on the first incoming request, and shuts down after
// idleTimeout with no active requests.
type Handler struct {
	startFn     StartFunc
	idleTimeout time.Duration

	mu       sync.Mutex
	handler  http.Handler
	closer   io.Closer
	inFlight int
	timer    *time.Timer
	closed   bool
}

func New(idleTimeout time.Duration, startFn StartFunc) *Handler {
	return &Handler{
		startFn:     startFn,
		idleTimeout: idleTimeout,
	}
}

func (h *Handler) State() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.handler != nil {
		return "active"
	}
	return "sleeping"
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	svc, err := h.acquire()
	if err != nil {
		http.Error(w, `{"error":"service unavailable: `+err.Error()+`"}`, http.StatusServiceUnavailable)
		return
	}
	defer h.release()
	svc.ServeHTTP(w, r)
}

func (h *Handler) acquire() (http.Handler, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.closed {
		return nil, http.ErrServerClosed
	}
	if h.timer != nil {
		h.timer.Stop()
		h.timer = nil
	}
	if h.handler == nil {
		svc, closer, err := h.startFn()
		if err != nil {
			return nil, err
		}
		h.handler = svc
		h.closer = closer
	}
	h.inFlight++
	return h.handler, nil
}

func (h *Handler) release() {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.inFlight > 0 {
		h.inFlight--
	}
	if h.inFlight == 0 && !h.closed && h.idleTimeout > 0 && h.handler != nil {
		h.timer = time.AfterFunc(h.idleTimeout, h.sleepIfIdle)
	}
}

func (h *Handler) sleepIfIdle() {
	h.mu.Lock()
	if h.inFlight > 0 || h.handler == nil {
		h.mu.Unlock()
		return
	}
	closer := h.closer
	h.handler = nil
	h.closer = nil
	h.timer = nil
	h.mu.Unlock()

	if closer != nil {
		_ = closer.Close()
	}
}

func (h *Handler) Close() error {
	h.mu.Lock()
	h.closed = true
	if h.timer != nil {
		h.timer.Stop()
		h.timer = nil
	}
	closer := h.closer
	h.handler = nil
	h.closer = nil
	h.mu.Unlock()

	if closer != nil {
		return closer.Close()
	}
	return nil
}
