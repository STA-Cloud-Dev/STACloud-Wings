package filesystem

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/pterodactyl/wings/config"
	"github.com/pterodactyl/wings/internal/filetasks"
)

func TestArchiveTaskPublication(t *testing.T) {
	f, r := NewFs()
	t.Cleanup(func() { _ = os.RemoveAll(r.root) })
	cfg := config.Get()
	cfg.System.ArchiveDirectory = filepath.Join(r.root, "stage")
	cfg.System.Data = filepath.Join(r.root, "server")
	require.NoError(t, os.Mkdir(cfg.System.ArchiveDirectory, 0700))
	config.Set(cfg)
	require.NoError(t, r.CreateServerFile("source.txt", []byte("original")))
	scope := filetasks.Scope{Server: "server", Actor: "actor"}
	queue := filetasks.Queue{AuthorizeWrite: func(context.Context, filetasks.Scope, filetasks.Request) bool { return true }}
	run := func(op, name, id string) filetasks.Task {
		req := filetasks.Request{Operation: op, Files: []string{name}, Root: "/", RequestID: id}
		task, code := queue.Submit(t.Context(), scope, req, f.RunFileTask)
		require.Empty(t, code)
		var done filetasks.Task
		require.Eventually(t, func() bool {
			done, _ = queue.Lookup(scope, task.ID, false)
			return done.State == "completed" || done.State == "failed"
		}, 2*time.Second, time.Millisecond)
		entries, err := os.ReadDir(cfg.System.ArchiveDirectory)
		require.NoError(t, err)
		require.Empty(t, entries)
		return done
	}
	f.SetDiskLimit(1)
	require.Equal(t, "failed", run("compress", "source.txt", "small").State)
	require.Zero(t, f.reserved)
	f.SetDiskLimit(1 << 20)
	zipTask := run("multi_download", "source.txt", "zip")
	require.Equal(t, "completed", zipTask.State)
	require.NotEmpty(t, zipTask.Result.Path)
	tree := run("decompress", zipTask.Result.Path, "tree")
	require.Equal(t, "completed", tree.State)
	data, err := os.ReadFile(filepath.Join(cfg.System.Data, tree.Result.Path, "source.txt"))
	require.NoError(t, err)
	require.Equal(t, "original", string(data))
	require.Zero(t, f.reserved)
}
