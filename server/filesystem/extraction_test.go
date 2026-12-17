package filesystem

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/pterodactyl/wings/internal/archiveinput"
	"github.com/stretchr/testify/require"
)

func TestSTAExtractionPlan(t *testing.T) {
	f, r := NewFs()
	t.Cleanup(func() { _ = os.RemoveAll(r.root) })
	data, err := tarGzWithEmptyDir()
	require.NoError(t, err)
	require.NoError(t, r.CreateServerFile("renamed.zip", data))
	root := filepath.Join(r.root, "server")
	o := ExtractionOptions{Strict: true, Destination: "/target", Preview: true, Verify: true}
	run := func() (*ExtractionPlan, error) { return f.ExtractArchive(context.Background(), "/", "renamed.zip", o) }
	plan, err := run()
	require.NoError(t, err)
	require.Equal(t, 2, plan.Entries)
	require.EqualValues(t, 5, plan.Bytes)
	require.NoDirExists(t, filepath.Join(root, "target"))
	o.Preview = false
	_, err = run()
	require.NoError(t, err)
	target := filepath.Join(root, "target", "outside.txt")
	require.NoError(t, os.WriteFile(target, []byte("keep"), 0644))
	plan, err = run()
	require.ErrorIs(t, err, ErrConflict)
	require.Equal(t, 1, plan.Conflicts)
	got, err := os.ReadFile(target)
	require.NoError(t, err)
	require.Equal(t, "keep", string(got))
	o.Overwrite = true
	_, err = run()
	require.NoError(t, err)
	got, err = os.ReadFile(target)
	require.NoError(t, err)
	require.Equal(t, "hello", string(got))
}

func TestSTAProtectedArchive(t *testing.T) {
	for _, ext := range []string{"7z", "rar"} {
		t.Run(ext, func(t *testing.T) {
			f, r := NewFs()
			t.Cleanup(func() { _ = os.RemoveAll(r.root) })
			data, err := os.ReadFile("../../internal/archiveinput/testdata/protected." + ext)
			require.NoError(t, err)
			require.NoError(t, r.CreateServerFile("input.bin", data))
			o := ExtractionOptions{Strict: true, Input: archiveinput.Options{Password: "wrong"}}
			_, err = f.ExtractArchive(context.Background(), "/", "input.bin", o)
			require.Error(t, err)
			target := filepath.Join(r.root, "server", "hello.txt")
			require.NoFileExists(t, target)
			o.Input.Password = "fixture"
			_, err = f.ExtractArchive(context.Background(), "/", "input.bin", o)
			require.NoError(t, err)
			got, err := os.ReadFile(target)
			require.NoError(t, err)
			require.Equal(t, "STACloud", string(got))
		})
	}
}

func TestSTAQuotaAndCancellation(t *testing.T) {
	f, r := NewFs()
	t.Cleanup(func() { _ = os.RemoveAll(r.root) })
	data, err := zipWithEmptyDir()
	require.NoError(t, err)
	require.NoError(t, r.CreateServerFile("a.zip", data))
	f.SetDiskLimit(4)
	o := ExtractionOptions{Strict: true}
	_, err = f.ExtractArchive(context.Background(), "/", "a.zip", o)
	require.True(t, IsErrorCode(err, ErrCodeDiskSpace))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = f.ExtractArchive(ctx, "/", "a.zip", o)
	require.ErrorIs(t, err, context.Canceled)
	require.NoFileExists(t, filepath.Join(r.root, "server", "outside.txt"))
}
