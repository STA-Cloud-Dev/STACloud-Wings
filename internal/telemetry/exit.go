package telemetry

import (
	"strings"
	"sync"
	"time"
)

type Exit struct {
	At         time.Time `json:"at"`
	Code       *uint32   `json:"exit_code"`
	OOM        *bool     `json:"oom_killed"`
	Reason     string    `json:"reason"`
	Confidence string    `json:"confidence"`
	Restarts   int       `json:"restart_count"`
}

type History struct {
	mu      sync.Mutex
	last    *Exit
	starts  []time.Time
	pending bool
	disk    bool
}

func (h *History) DiskStop() {
	h.mu.Lock()
	h.disk = true
	h.mu.Unlock()
}
func (h *History) ClearDiskStop() {
	h.mu.Lock()
	h.disk = false
	h.mu.Unlock()
}

func (h *History) prune(now time.Time) {
	for len(h.starts) > 0 && !h.starts[0].After(now.Add(-10*time.Minute)) {
		h.starts = h.starts[1:]
	}
}
func (h *History) Start(now time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.prune(now)
	if h.pending {
		h.starts = append(h.starts, now)
		h.pending = false
	}
	h.disk = false
}

func (h *History) Stop(now time.Time, manual bool, code uint32, oom bool, detail string, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.prune(now)
	e := &Exit{At: now.UTC(), Reason: "unknown", Confidence: "unknown"}
	if err == nil {
		e.Code = &code
		e.OOM = &oom
	}
	detail = strings.ToLower(detail)
	switch {
	case h.disk:
		e.Reason, e.Confidence = "disk_full", "confirmed"
	case manual:
		if oom {
			e.OOM = nil
		}
		e.Reason, e.Confidence = "stopped", "confirmed"
	case err != nil:
	case oom:
		e.Reason, e.Confidence = "oom", "confirmed"
	case strings.Contains(detail, "port is already allocated") || strings.Contains(detail, "address already in use"):
		e.Reason, e.Confidence = "port_conflict", "suspected"
	case strings.Contains(detail, "no space left on device"):
		e.Reason, e.Confidence = "disk_full", "suspected"
	case code == 0:
		e.Reason, e.Confidence = "stopped", "confirmed"
	case len(h.starts) >= 3:
		e.Reason, e.Confidence = "crash_loop", "suspected"
	case code != 137:
		e.Reason, e.Confidence = "runtime", "suspected"
	}
	h.last = e
	h.pending = true
	h.disk = false
}

func (h *History) Snapshot(now time.Time) (*Exit, int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.prune(now)
	if h.last == nil {
		return nil, 0
	}
	e := *h.last
	e.Restarts = len(h.starts)
	return &e, e.Restarts
}
