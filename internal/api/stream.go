package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"pulse/internal/collect"
)

// hub fans one sample out to every open stream.
type hub struct {
	mu   sync.Mutex
	subs map[chan collect.Sample]struct{}
}

func newHub() *hub { return &hub{subs: map[chan collect.Sample]struct{}{}} }

func (h *hub) sub() chan collect.Sample {
	ch := make(chan collect.Sample, 4)
	h.mu.Lock()
	h.subs[ch] = struct{}{}
	h.mu.Unlock()
	return ch
}

func (h *hub) unsub(ch chan collect.Sample) {
	h.mu.Lock()
	delete(h.subs, ch)
	h.mu.Unlock()
}

// publish never blocks: a slow client misses a sample instead of holding up
// the collector.
func (h *hub) publish(s collect.Sample) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- s:
		default:
		}
	}
}

// Publish sends a fresh sample to every open stream.
func (a *API) Publish(s collect.Sample) { a.hub.publish(s) }

// stream sends one "sample" event per collected sample.
func (a *API) stream(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		fail(w, http.StatusInternalServerError, "stream not supported")
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no") // keep nginx from buffering the stream
	w.WriteHeader(http.StatusOK)

	send := func(s collect.Sample) bool {
		b, err := json.Marshal(s)
		if err != nil {
			return true
		}
		if _, err := fmt.Fprintf(w, "event: sample\ndata: %s\n\n", b); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}

	if s, ok := a.col.Last(); ok {
		if !send(s) {
			return
		}
	}

	ch := a.hub.sub()
	defer a.hub.unsub(ch)
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case s := <-ch:
			if !send(s) {
				return
			}
		case <-ping.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}
