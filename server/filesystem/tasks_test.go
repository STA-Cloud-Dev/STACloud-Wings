package filesystem

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/pterodactyl/wings/internal/filetasks"
	"github.com/stretchr/testify/require"
)

func TestFileTaskScope(t *testing.T) {
	_, r := NewFs()
	t.Cleanup(func() { _ = os.RemoveAll(r.root) })
	root := filepath.Join(r.root, "server")
	f, err := New(root, 1<<20, []string{"secret/"})
	require.NoError(t, err)
	for _, dir := range []string{"allowed", "secret"} {
		require.NoError(t, os.Mkdir(filepath.Join(root, dir), 0755))
		require.NoError(t, r.CreateServerFile(dir+"/a.txt", []byte("test")))
	}
	require.NoError(t, os.Symlink("../secret", filepath.Join(root, "allowed", "other")))
	require.NoError(t, os.Symlink(r.root, filepath.Join(root, "outside")))
	req := filetasks.Request{Root: "/", Operation: "search", RequestID: "x", Query: "txt"}
	result, err := f.RunFileTask(t.Context(), req)
	require.NoError(t, err)
	require.Len(t, result.Entries, 1)
	require.Equal(t, "allowed/a.txt", result.Entries[0].Path)
	for _, bad := range []string{"/outside", "/allowed/other", "/secret", "/../outside"} {
		req.Root = bad
		_, err = f.RunFileTask(t.Context(), req)
		require.Error(t, err)
	}
	req.Root = "/allowed"
	req.Operation = "analyze"
	req.Query = ""
	result, err = f.RunFileTask(t.Context(), req)
	require.NoError(t, err)
	require.Len(t, result.Entries, 1)
	require.EqualValues(t, 4, result.Entries[0].Size)
	data, err := zipWithEmptyDir()
	require.NoError(t, err)
	require.NoError(t, r.CreateServerFile("allowed/a.zip", data))
	req.Operation = "preview"
	req.Files = []string{"a.zip"}
	result, err = f.RunFileTask(t.Context(), req)
	require.NoError(t, err)
	require.Len(t, result.Entries, 2)
	require.NoError(t, os.Link(filepath.Join(root, "allowed/a.txt"), filepath.Join(root, "hard")))
	_, err = f.DirectorySize("/")
	require.NoError(t, err)
	require.NotNil(t, f.CachedInodes())
	require.EqualValues(t, 8, *f.CachedInodes())
}
