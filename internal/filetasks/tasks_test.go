package filetasks

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestQueue(t *testing.T) {
	var q Queue
	s := Scope{"s1", "1"}
	r := Request{Root: "/", Operation: "search", Query: "hello", RequestID: "a"}
	work := func(ctx context.Context, _ Request) (*Result, error) { <-ctx.Done(); return nil, ctx.Err() }
	task, code := q.Submit(t.Context(), s, r, work)
	require.Empty(t, code)
	same, code := q.Submit(t.Context(), s, r, work)
	require.Empty(t, code)
	require.Equal(t, task.ID, same.ID)
	r.Query = "foo"
	_, code = q.Submit(t.Context(), s, r, work)
	require.Equal(t, "request_conflict", code)
	for _, other := range []Scope{{"s1", "2"}, {"s2", "1"}} {
		_, ok := q.Lookup(other, task.ID, true)
		require.False(t, ok)
		require.Empty(t, q.List(other))
	}
	r.RequestID = "b"
	_, code = q.Submit(t.Context(), s, r, work)
	require.Equal(t, "busy", code)
	_, ok := q.Lookup(s, task.ID, true)
	require.True(t, ok)
	require.Eventually(t, func() bool { j, _ := q.Lookup(s, task.ID, false); return j.State == "cancelled" }, time.Second, time.Millisecond)
	j, code := q.Submit(t.Context(), s, r, func(context.Context, Request) (*Result, error) { return nil, errors.New("/private/host") })
	require.Empty(t, code)
	require.Eventually(t, func() bool { a, _ := q.Lookup(s, j.ID, false); return a.State == "failed" }, time.Second, time.Millisecond)
	b, _ := json.Marshal(q.List(s))
	require.NotContains(t, string(b), "private")
	require.NotContains(t, string(b), "hello")
	q.mu.Lock()
	q.jobs[j.ID].expires = time.Now().Add(-time.Second)
	q.mu.Unlock()
	_, ok = q.Lookup(s, j.ID, false)
	require.False(t, ok)
}
func TestScan(t *testing.T) {
	walk := func(v Visit) error {
		for i := 0; i < 200; i++ {
			if err := v(fmt.Sprintf("dir/FILE%d", i), int64(i), false); err != nil {
				return err
			}
		}
		return nil
	}
	for _, op := range []string{"search", "analyze"} {
		r := Request{Root: "/", Operation: op, Query: "file", RequestID: "x"}
		result, err := Scan(t.Context(), r, walk)
		require.NoError(t, err)
		require.Len(t, result.Entries, 100)
		require.True(t, result.Truncated)
		if op == "analyze" {
			require.EqualValues(t, 199, result.Entries[0].Size)
			require.Nil(t, result.Entries[0].Directory)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		_, err = Scan(ctx, r, walk)
		require.ErrorIs(t, err, context.Canceled)
	}
}
func TestPreview(t *testing.T) {
	for _, name := range []string{"folder/a.txt", "../outside"} {
		var b bytes.Buffer
		z := zip.NewWriter(&b)
		w, err := z.Create(name)
		require.NoError(t, err)
		_, err = w.Write([]byte("abc"))
		require.NoError(t, err)
		require.NoError(t, z.Close())
		result, err := Preview(t.Context(), "file.zip", bytes.NewReader(b.Bytes()))
		if name == "../outside" {
			require.Error(t, err)
			continue
		}
		require.NoError(t, err)
		require.EqualValues(t, 3, result.Entries[0].Size)
		require.Equal(t, name, result.Entries[0].Path)
	}
	for _, p := range []string{"..", "/abc", "C:/file", "a/../b", "a\\b", "a//b", "."} {
		require.False(t, ValidPath(p))
	}
}
func TestConcurrencyAndInvalidRequests(t *testing.T) {
	var q Queue
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	work := func(ctx context.Context, r Request) (*Result, error) { <-ctx.Done(); return nil, ctx.Err() }
	r := Request{Root: "/", Operation: "analyze", RequestID: "id"}
	for i := 0; i < 5; i++ {
		_, code := q.Submit(ctx, Scope{fmt.Sprint(i), "a"}, r, work)
		if i < 4 {
			require.Empty(t, code)
		} else {
			require.Equal(t, "busy", code)
		}
	}
	for _, op := range []string{"compress", "decompress", "multi_download", "trash"} {
		r.Operation = op
		require.Equal(t, "unsupported_operation", r.Validate())
	}
	r.Operation = "preview"
	r.Files = []string{"a.zip"}
	require.Empty(t, r.Validate())
	for _, root := range []string{"", "relative", "//", "/../x", "/a//b", "/a\t"} {
		r.Root = root
		require.Equal(t, "invalid_request", r.Validate())
	}
}
func BenchmarkAnalyze(b *testing.B) {
	walk := func(v Visit) error {
		for i := 0; i < 10000; i++ {
			if err := v("files/file.txt", int64(i), false); err != nil {
				return err
			}
		}
		return nil
	}
	for b.Loop() {
		_, _ = Scan(b.Context(), Request{Operation: "analyze"}, walk)
	}
}
