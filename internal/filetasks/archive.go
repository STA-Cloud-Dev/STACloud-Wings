package filetasks

import (
	"archive/zip"
	"context"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const maxBytes int64 = 4 << 30

type Input interface {
	fs.File
	io.ReaderAt
}
type OpenInput func(string) (Input, error)

// Staging is a private directory outside tenant storage. The caller owns
// cleanup and must hold every reservation until publication or removal.
type Staging struct {
	Open    OpenInput
	Reserve func(int64) error
	Allowed func(string) bool
}

type boundedWriter struct {
	ctx     context.Context
	w       io.Writer
	reserve func(int64) error
}

func (w boundedWriter) Write(b []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	if err := w.reserve(int64(len(b))); err != nil {
		return 0, err
	}
	return w.w.Write(b)
}

func (r Request) WriteValid() bool {
	if r.Query != "" || len(r.Files) == 0 || len(r.Files) > 100 {
		return false
	}
	switch r.Operation {
	case "compress", "multi_download":
	case "decompress":
		if len(r.Files) != 1 {
			return false
		}
	default:
		return false
	}
	if !strings.HasPrefix(r.Root, "/") || len(r.Root) > 1024 || (r.Root != "/" && !ValidPath(r.Root[1:])) {
		return false
	}
	seen := map[string]bool{}
	for _, p := range r.Files {
		if !ValidPath(p) || seen[p] {
			return false
		}
		seen[p] = true
	}
	return true
}

func (s Staging) Prepare(ctx context.Context, r Request, dst string) error {
	if !r.WriteValid() {
		return fs.ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	var reserved int64
	reserve := func(n int64) error {
		if n < 0 || n > maxBytes-reserved {
			return ErrLimit
		}
		if err := s.Reserve(n); err != nil {
			return err
		}
		reserved += n
		return nil
	}
	if r.Operation == "decompress" {
		f, err := s.Open(r.Files[0])
		if err != nil {
			return err
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil {
			return err
		}
		if !st.Mode().IsRegular() || st.Size() > 128<<20 {
			return ErrLimit
		}
		z, err := zip.NewReader(f, st.Size())
		if err != nil {
			return err
		}
		if len(z.File) > 10000 {
			return ErrLimit
		}
		var total int64
		for _, e := range z.File {
			if e.FileInfo().IsDir() {
				continue
			}
			if e.UncompressedSize64 > uint64(maxBytes-total) {
				return ErrLimit
			}
			total += int64(e.UncompressedSize64)
		}
		progress := beginTransfer(ctx, total)
		if err := os.Mkdir(dst, 0700); err != nil {
			return err
		}
		for _, e := range z.File {
			if err := ctx.Err(); err != nil {
				return err
			}
			p := strings.TrimSuffix(e.Name, "/")
			if !ValidPath(p) || !filepath.IsLocal(filepath.FromSlash(p)) || e.Flags&1 != 0 || (!e.Mode().IsRegular() && !e.FileInfo().IsDir()) || e.UncompressedSize64 > uint64(maxBytes-reserved) {
				return ErrLimit
			}
			for parent := p; parent != "."; parent = path.Dir(parent) {
				if !s.Allowed(parent) {
					return fs.ErrPermission
				}
			}
			out := filepath.Join(dst, filepath.FromSlash(p))
			if e.FileInfo().IsDir() {
				if err := os.MkdirAll(out, 0700); err != nil {
					return err
				}
				continue
			}
			if err := os.MkdirAll(filepath.Dir(out), 0700); err != nil {
				return err
			}
			if err := unpackOne(ctx, e, out, reserve, progress); err != nil {
				return err
			}
		}
		return ctx.Err()
	}
	// Pin the same inputs used for sizing. A rename cannot swap in a different file.
	type source struct {
		file Input
		size int64
		name string
	}
	inputs := make([]source, 0, len(r.Files))
	defer func() {
		for _, in := range inputs {
			_ = in.file.Close()
		}
	}()
	var total int64
	for _, name := range r.Files {
		if err := ctx.Err(); err != nil {
			return err
		}
		f, err := s.Open(name)
		if err != nil {
			return err
		}
		st, err := f.Stat()
		if err != nil || !st.Mode().IsRegular() || st.Size() < 0 || st.Size() > maxBytes-total {
			f.Close()
			return ErrLimit
		}
		total += st.Size()
		inputs = append(inputs, source{f, st.Size(), name})
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer out.Close()
	z := zip.NewWriter(boundedWriter{ctx, out, reserve})
	progress := beginTransfer(ctx, total)
	for _, in := range inputs {
		if err := ctx.Err(); err != nil {
			return err
		}
		w, err := z.Create(in.name)
		if err != nil {
			return err
		}
		writer := boundedWriter{ctx, w, func(int64) error { return nil }}
		if _, err = io.CopyN(countingWriter{writer, progress}, in.file, in.size); err != nil {
			return err
		}
	}
	if err := z.Close(); err != nil {
		return err
	}
	return out.Sync()
}

func unpackOne(ctx context.Context, e *zip.File, dst string, reserve func(int64) error, progress *transfer) error {
	in, err := e.Open()
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	n, err := io.Copy(countingWriter{boundedWriter{ctx, out, reserve}, progress}, io.LimitReader(in, int64(e.UncompressedSize64)+1))
	closeErr := out.Close()
	if err != nil {
		return err
	}
	if n != int64(e.UncompressedSize64) {
		return io.ErrUnexpectedEOF
	}
	return closeErr
}
