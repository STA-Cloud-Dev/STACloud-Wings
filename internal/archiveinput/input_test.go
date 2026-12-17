package archiveinput

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"os"
	"testing"

	"github.com/mholt/archives"
	"github.com/stretchr/testify/require"
)

func readEntries(t *testing.T, data []byte, o Options) (map[string]string, error) {
	t.Helper()
	ctx := context.Background()
	format, r, err := Identify(ctx, "misleading.zip", bytes.NewReader(data), o)
	if err != nil {
		return nil, err
	}
	files := map[string]string{}
	err = format.(archives.Extractor).Extract(ctx, r, func(_ context.Context, f archives.FileInfo) error {
		if f.IsDir() {
			return nil
		}
		file, err := f.Open()
		if err != nil {
			return err
		}
		defer file.Close()
		b, err := io.ReadAll(file)
		if err == nil {
			files[f.NameInArchive] = string(b)
		}
		return err
	})
	return files, err
}

func TestProtectedArchives(t *testing.T) {
	for _, ext := range []string{"7z", "rar"} {
		t.Run(ext, func(t *testing.T) {
			data, err := os.ReadFile("testdata/protected." + ext)
			require.NoError(t, err)
			for _, password := range []string{"", "wrong"} {
				files, err := readEntries(t, data, Options{Password: password})
				require.Error(t, err)
				require.Empty(t, files)
			}
			files, err := readEntries(t, data, Options{Password: "fixture"})
			require.NoError(t, err)
			require.Equal(t, "STACloud", files["hello.txt"])
		})
	}
}

func TestZipCodePage(t *testing.T) {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	w, err := z.CreateHeader(&zip.FileHeader{Name: "\xd6\xd0.txt", NonUTF8: true})
	require.NoError(t, err)
	_, err = w.Write([]byte("ok"))
	require.NoError(t, err)
	require.NoError(t, z.Close())
	files, err := readEntries(t, b.Bytes(), Options{Encoding: "GBK"})
	require.NoError(t, err)
	require.Equal(t, "ok", files["中.txt"])
}

func TestValidate(t *testing.T) {
	for _, name := range []string{"/root", "../file", "a/../file", "C:\\a", "..\\x", "a\x00b", "\xff"} {
		require.ErrorIs(t, Validate(name), ErrPath)
	}
	for _, name := range []string{"./folder/", "Việt Nam/文件.txt"} {
		require.NoError(t, Validate(name))
	}
}

func TestInvalidOptions(t *testing.T) {
	_, _, err := Identify(context.Background(), "x", bytes.NewReader(nil), Options{Encoding: "unknown"})
	require.ErrorIs(t, err, ErrOptions)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, _, err = Identify(ctx, "x", bytes.NewReader(nil), Options{})
	require.ErrorIs(t, err, context.Canceled)
}
