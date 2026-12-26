package filetasks

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestProgressUnitsAndTerminalStates(t *testing.T) {
	j := &job{Task: Task{State: "running"}}
	now := time.Now()
	empty := j.snapshot(now)
	require.Nil(t, empty.Total)
	require.Nil(t, empty.Progress)
	require.Nil(t, empty.Speed)
	require.Nil(t, empty.ETA)
	x := &transfer{started: now, total: 20 << 20}
	j.meter.current.Store(x)
	x.done.Store(10 << 20)
	first := j.snapshot(now.Add(100 * time.Millisecond))
	require.Nil(t, first.Speed)
	require.Nil(t, first.ETA)
	sample := j.snapshot(now.Add(2 * time.Second))
	require.EqualValues(t, 50, *sample.Progress)
	require.EqualValues(t, 5<<20, *sample.Speed)
	require.EqualValues(t, 2, *sample.ETA)
	x.done.Store(20 << 20)
	pending := j.snapshot(now.Add(3 * time.Second))
	require.EqualValues(t, 99, *pending.Progress)
	require.Nil(t, pending.Speed)
	require.Nil(t, pending.ETA)
	require.EqualValues(t, 10<<20, sample.Done)
	for _, state := range []string{"failed", "cancelled"} {
		j.State = state
		v := j.snapshot(now.Add(4 * time.Second))
		require.Equal(t, 99, *v.Progress)
		require.Nil(t, v.ETA)
		require.Nil(t, v.Speed)
	}
	j.meter.current.Store(&transfer{started: now, total: 0})
	require.Nil(t, j.snapshot(now).Progress)
}

type partialSink struct{}

func (partialSink) Write([]byte) (int, error) { return 3, io.ErrShortWrite }

func TestPartialWriteProgress(t *testing.T) {
	x := new(transfer)
	_, err := (countingWriter{partialSink{}, x}).Write([]byte("abcde"))
	require.ErrorIs(t, err, io.ErrShortWrite)
	require.EqualValues(t, 3, x.done.Load())
}

func TestArchiveByteCounts(t *testing.T) {
	root := t.TempDir()
	const n = 2 << 20
	require.NoError(t, os.WriteFile(filepath.Join(root, "a"), make([]byte, n), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "b"), []byte("xyz"), 0600))
	stage := Staging{
		Open:    func(name string) (Input, error) { return os.Open(filepath.Join(root, name)) },
		Reserve: func(int64) error { return nil }, Allowed: func(string) bool { return true },
	}
	for _, op := range []string{"compress", "multi_download", "decompress"} {
		j := new(job)
		ctx := context.WithValue(t.Context(), meterKey{}, &j.meter)
		r := Request{Root: "/", Files: []string{"a", "b"}, Operation: op}
		if op == "decompress" {
			r.Files = []string{"compress.zip"}
		}
		require.NoError(t, stage.Prepare(ctx, r, filepath.Join(root, op+".zip")))
		v := j.snapshot(time.Now())
		require.EqualValues(t, n+3, v.Done)
		require.Equal(t, v.Done, *v.Total)
		require.Equal(t, 99, *v.Progress)
	}
}

func TestProgressAcrossQueueViews(t *testing.T) {
	q := Queue{AuthorizeWrite: func(context.Context, Scope, Request) bool { return true }}
	scope := Scope{"server", "actor"}
	r := Request{Root: "/", Files: []string{"file"}, Operation: "compress", RequestID: "progress"}
	ready := make(chan struct{})
	work := func(ctx context.Context, _ Request) (*Result, error) {
		x := beginTransfer(ctx, 1000)
		x.done.Add(300)
		close(ready)
		<-ctx.Done()
		return nil, errors.New("cancelled")
	}
	task, code := q.Submit(t.Context(), scope, r, work)
	require.Empty(t, code)
	select {
	case <-ready:
	case <-time.After(time.Second):
		t.Fatal("worker did not start")
	}
	list := q.List(scope)
	require.Len(t, list, 1)
	require.EqualValues(t, 300, list[0].Done)
	same, code := q.Submit(t.Context(), scope, r, work)
	require.Empty(t, code)
	require.Equal(t, 30, *same.Progress)
	current, ok := q.Lookup(scope, task.ID, true)
	require.True(t, ok)
	require.EqualValues(t, 1000, *current.Total)
	require.Eventually(t, func() bool {
		j, _ := q.Lookup(scope, task.ID, false)
		return j.State == "cancelled" && j.Done == 300 && j.ETA == nil && j.Speed == nil
	}, time.Second, time.Millisecond)
}
