package filetasks

import (
	"archive/zip"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestArchiveStage(t *testing.T) {
	root := t.TempDir()
	data := make([]byte, 8<<20)
	require.NoError(t, os.WriteFile(filepath.Join(root, "a"), data, 0600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "b"), []byte("hello"), 0600))
	var quota int64 = 32 << 20
	stage := Staging{
		Open:    func(name string) (Input, error) { return os.Open(filepath.Join(root, name)) },
		Allowed: func(string) bool { return true },
		Reserve: func(n int64) error {
			if quota < n {
				return ErrLimit
			}
			quota -= n
			return nil
		},
	}
	r := Request{Operation: "multi_download", Root: "/", Files: []string{"a", "b"}, RequestID: "id"}
	dst := filepath.Join(root, "out.zip")
	require.NoError(t, stage.Prepare(t.Context(), r, dst))
	r.Operation = "decompress"
	r.Files = []string{"out.zip"}
	require.NoError(t, stage.Prepare(t.Context(), r, filepath.Join(root, "tree")))
	got, err := os.ReadFile(filepath.Join(root, "tree", "a"))
	require.NoError(t, err)
	require.Equal(t, data, got)
	got, err = os.ReadFile(filepath.Join(root, "tree", "b"))
	require.NoError(t, err)
	require.Equal(t, "hello", string(got))
	stage.Allowed = func(string) bool { return false }
	require.ErrorIs(t, stage.Prepare(t.Context(), r, filepath.Join(root, "denied")), fs.ErrPermission)
	stage.Allowed = func(string) bool { return true }
	quota = 1
	require.ErrorIs(t, stage.Prepare(t.Context(), r, filepath.Join(root, "quota")), ErrLimit)
	r.Operation = "compress"
	r.Files = []string{"a"}
	require.ErrorIs(t, stage.Prepare(t.Context(), r, filepath.Join(root, "small")), ErrLimit)
	ctx, cancel := context.WithCancel(t.Context())
	stage.Reserve = func(n int64) error { cancel(); return nil }
	r.Operation = "decompress"
	r.Files = []string{"out.zip"}
	require.ErrorIs(t, stage.Prepare(ctx, r, filepath.Join(root, "cancel")), context.Canceled)
	f, err := os.Create(filepath.Join(root, "bad.zip"))
	require.NoError(t, err)
	z := zip.NewWriter(f)
	_, err = z.Create("../escaped")
	require.NoError(t, err)
	require.NoError(t, z.Close())
	require.NoError(t, f.Close())
	r.Files = []string{"bad.zip"}
	require.Error(t, stage.Prepare(t.Context(), r, filepath.Join(root, "bad")))
	require.NoFileExists(t, filepath.Join(root, "escaped"))
}

func TestPublicationRequiresFreshAuthorization(t *testing.T) {
	s := Scope{"s", "a"}
	r := Request{Operation: "compress", Root: "/", Files: []string{"a"}, RequestID: "id"}
	var calls atomic.Int32
	var published atomic.Bool
	q := new(Queue)
	work := func(ctx context.Context, r Request) (*Result, error) {
		commit, ok := Committer(ctx)
		if !ok {
			return nil, errors.New("missing gate")
		}
		err := commit(func() error { published.Store(true); return nil })
		return &Result{Path: "output.zip"}, err
	}
	_, code := q.Submit(t.Context(), s, r, work)
	require.Equal(t, "unsupported_operation", code)
	q.AuthorizeWrite = func(context.Context, Scope, Request) bool { return calls.Add(1) == 1 }
	task, code := q.Submit(t.Context(), s, r, work)
	require.Empty(t, code)
	require.Eventually(t, func() bool { j, _ := q.Lookup(s, task.ID, false); return j.State == "failed" }, time.Second, time.Millisecond)
	require.False(t, published.Load())
	require.EqualValues(t, 2, calls.Load())
}
