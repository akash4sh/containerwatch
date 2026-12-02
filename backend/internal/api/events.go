package api

import (
	"fmt"
	"net/http"
	"sync"
	"time"
)

const eventPath = "/api/v1/events/stream"

type eventFeed struct {
	mu      sync.Mutex
	changed chan struct{}
	slots   chan struct{}
}

func newEventFeed() *eventFeed {
	return &eventFeed{changed: make(chan struct{}), slots: make(chan struct{}, 128)}
}

func (f *eventFeed) notify() {
	f.mu.Lock()
	close(f.changed)
	f.changed = make(chan struct{})
	f.mu.Unlock()
}

func (f *eventFeed) changes() <-chan struct{} {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.changed
}

func (a *API) streamEvents(w http.ResponseWriter, r *http.Request) error {
	select {
	case a.events.slots <- struct{}{}:
		defer func() { <-a.events.slots }()
	default:
		return problem(http.StatusServiceUnavailable, "event_stream_busy", "Live stream is busy.")
	}
	controller := http.NewResponseController(w)
	freshen := func() error { return controller.SetWriteDeadline(time.Now().Add(8 * time.Second)) }
	if err := freshen(); err != nil {
		return err
	}
	changes := a.events.changes()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("X-Accel-Buffering", "no")
	if _, err := fmt.Fprint(w, "retry: 3000\n: connected\n\n"); err != nil {
		return nil
	}
	if err := controller.Flush(); err != nil {
		return nil
	}
	ping := time.NewTicker(5 * time.Second)
	defer ping.Stop()
	for {
		var message string
		select {
		case <-r.Context().Done():
			return nil
		case <-changes:
			changes = a.events.changes()
			message = "event: infrastructure\ndata: {}\n\n"
		case <-ping.C:
			message = ": keepalive\n\n"
		}
		if freshen() != nil {
			return nil
		}
		if _, err := fmt.Fprint(w, message); err != nil || controller.Flush() != nil {
			return nil
		}
	}
}
