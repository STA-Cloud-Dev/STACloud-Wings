package filesystem

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"io/fs"
	"math"
	"path/filepath"
	"strings"

	"github.com/pterodactyl/wings/internal/archiveinput"
	"github.com/pterodactyl/wings/internal/ufs"
)

var ErrConflict = errors.New("archive output conflicts with an existing file")

type ExtractionOptions struct {
	Input       archiveinput.Options
	Destination string
	Overwrite   bool
	Strict      bool
	Preview     bool
	Verify      bool
}

type ExtractionPlan struct {
	Entries       int      `json:"entries"`
	Paths         []string `json:"paths"`
	Conflicts     int      `json:"conflicts"`
	ConflictPaths []string `json:"conflict_paths"`
	Truncated     bool     `json:"truncated"`
	Bytes         int64    `json:"bytes"`
	verify        bool
	seen          map[[32]byte]bool
}

// ExtractArchive preserves the old request's overwrite behavior. Extended requests
// inspect their targets first. O_EXCL also protects files created after inspection.
func (fsys *Filesystem) ExtractArchive(ctx context.Context, dir, file string, o ExtractionOptions) (*ExtractionPlan, error) {
	if !o.Strict {
		if err := fsys.SpaceAvailableForDecompression(ctx, dir, file); err != nil {
			return nil, err
		}
		return nil, fsys.DecompressFile(ctx, dir, file)
	}
	if err := archiveinput.Validate(strings.TrimLeft(file, "/")); err != nil {
		return nil, err
	}
	if d := strings.TrimLeft(o.Destination, "/"); d != "" {
		if err := archiveinput.Validate(d); err != nil {
			return nil, err
		}
	}
	// Keep the same source descriptor for inspection and extraction.
	f, err := fsys.unixFS.Open(filepath.Join(dir, file))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	plan := &ExtractionPlan{
		Paths:         []string{},
		ConflictPaths: []string{},
		verify:        o.Verify || o.Input.Password != "",
		seen:          make(map[[32]byte]bool),
	}
	if err := fsys.unpack(ctx, f, dir, file, o, plan); err != nil {
		return nil, err
	}
	if o.Preview {
		return plan, nil
	}
	if plan.Conflicts > 0 && !o.Overwrite {
		return plan, ErrConflict
	}
	return nil, fsys.unpack(ctx, f, dir, file, o, nil)
}

func (fsys *Filesystem) checkOutput(o extractStreamOptions, p string, dir bool, size int64) error {
	if o.KeepDenylist {
		return nil
	}
	if filepath.Join("/", p) == filepath.Join("/", o.Source) {
		return ErrConflict
	}
	if !o.Strict {
		return nil
	}
	if len(p) > 4096 || strings.Count(p, "/") > 128 {
		return archiveinput.ErrLimit
	}
	if size < 0 {
		return archiveinput.ErrOptions
	}
	// Reject existing links along the destination path, even if they stay inside the server.
	for parent := filepath.Dir(p); parent != "." && parent != "/"; parent = filepath.Dir(parent) {
		st, err := fsys.unixFS.Lstat(parent)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if !st.IsDir() {
			return archiveinput.ErrPath
		}
	}
	st, err := fsys.unixFS.Lstat(p)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	exists := err == nil
	if exists && (st.IsDir() != dir || (!dir && !st.Mode().IsRegular())) {
		return ErrConflict
	}
	if plan := o.Plan; plan != nil {
		key := sha256.Sum256([]byte(p))
		if wasDir, found := plan.seen[key]; found && (!dir || !wasDir) {
			return ErrConflict
		}
		plan.seen[key] = dir
		if !dir {
			if size > math.MaxInt64-plan.Bytes || !fsys.unixFS.CanFit(plan.Bytes+size) {
				return newFilesystemError(ErrCodeDiskSpace, nil)
			}
			plan.Bytes += size
		}
		plan.Entries++
		if len(plan.Paths) < 100 {
			plan.Paths = append(plan.Paths, p)
		} else {
			plan.Truncated = true
		}
		if exists && !dir {
			plan.Conflicts++
			if len(plan.ConflictPaths) < 100 {
				plan.ConflictPaths = append(plan.ConflictPaths, p)
			}
		}
	} else if exists && !dir && o.Exclusive {
		return ErrConflict
	}
	return nil
}

type archiveReader struct {
	ctx context.Context
	r   io.Reader
}

func (r archiveReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}

// Reading through EOF lets the decoder check the final checksum, including
// for zero-length files. Never copy beyond the declared size.
func (fsys *Filesystem) writeArchiveFile(ctx context.Context, p string, r io.Reader, size int64, mode ufs.FileMode, exclusive bool) error {
	if size < 0 {
		return archiveinput.ErrOptions
	}
	limited := &io.LimitedReader{R: archiveReader{ctx, r}, N: size}
	if err := fsys.writeSized(p, limited, size, mode, exclusive); err != nil {
		return err
	}
	if limited.N != 0 {
		return io.ErrUnexpectedEOF
	}
	return checkArchiveEOF(r)
}

func checkArchiveEOF(r io.Reader) error {
	var b [1]byte
	_, err := io.ReadFull(r, b[:])
	if err == io.EOF {
		return nil
	}
	if err == nil {
		return archiveinput.ErrLimit
	}
	return err
}
