package filetasks

import (
	"context"
	"io"
	"math"
	"sync/atomic"
	"time"
)

// One archive worker writes the counter. Polling reads it without holding the
// queue lock across I/O. Publishing the sample also publishes its immutable total.
type transfer struct {
	started time.Time
	total   int64
	done    atomic.Int64
}
type meterKey struct{}
type meter struct{ current atomic.Pointer[transfer] }

func beginTransfer(ctx context.Context, total int64) *transfer {
	x := &transfer{started: time.Now(), total: total}
	if m, ok := ctx.Value(meterKey{}).(*meter); ok {
		m.current.Store(x)
	}
	return x
}

type countingWriter struct {
	dst      io.Writer
	transfer *transfer
}

func (w countingWriter) Write(p []byte) (int, error) {
	n, err := w.dst.Write(p)
	if n > 0 {
		w.transfer.done.Add(int64(n))
	}
	return n, err
}

// snapshot returns fresh scalar pointers so JSON encoding never races a worker.
func (j *job) snapshot(now time.Time) Task {
	t := j.Task
	x := j.meter.current.Load()
	if x == nil {
		return t
	}
	total := x.total
	t.Total = &total
	t.Done = x.done.Load()
	if t.State == "completed" || total <= 0 {
		return t
	}
	pct := int(min(99, t.Done*100/total))
	t.Progress = &pct
	elapsed := now.Sub(x.started)
	if t.State != "running" || elapsed < 250*time.Millisecond || t.Done <= 0 || t.Done >= total {
		return t
	}
	rate := float64(t.Done) / elapsed.Seconds()
	speed := int64(rate)
	if speed > 0 {
		eta := int64(math.Ceil(float64(total-t.Done) / rate))
		t.Speed = &speed
		t.ETA = &eta
	}
	return t
}
