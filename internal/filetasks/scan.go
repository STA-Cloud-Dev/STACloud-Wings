package filetasks

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"math"
	"path"
	"sort"
	"strings"

	"github.com/mholt/archives"
	"github.com/pterodactyl/wings/internal/archiveinput"
)

var ErrLimit = errors.New("task limit exceeded")

const MaxResults = 100

type Visit func(name string, size int64, dir bool) error
type Walk func(Visit) error

// Scan uses a bounded top list instead of keeping the directory tree in memory.
func Scan(ctx context.Context, r Request, walk Walk) (*Result, error) {
	result := &Result{Entries: []Entry{}}
	query := strings.ToLower(r.Query)
	count := 0
	err := walk(func(name string, size int64, dir bool) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		count++
		if count > 100000 || size < 0 || !ValidPath(name) {
			return ErrLimit
		}
		if r.Operation == "search" {
			if !strings.Contains(strings.ToLower(path.Base(name)), query) {
				return nil
			}
			if len(result.Entries) >= MaxResults {
				result.Truncated = true
				return fs.SkipAll
			}
			result.Entries = append(result.Entries, Entry{Path: name, Size: size, Directory: boolPointer(dir)})
		} else if !dir {
			// Largest files, descending by logical size, stable ordering for ties.
			i := sort.Search(len(result.Entries), func(i int) bool { e := result.Entries[i]; return e.Size < size || (e.Size == size && e.Path >= name) })
			if len(result.Entries) == MaxResults {
				result.Truncated = true
			}
			if i < MaxResults {
				if len(result.Entries) < MaxResults {
					result.Entries = append(result.Entries, Entry{})
				}
				copy(result.Entries[i+1:], result.Entries[i:])
				result.Entries[i] = Entry{Path: name, Size: size}
			}
		}
		return nil
	})
	if err != nil && !errors.Is(err, fs.SkipAll) {
		return nil, err
	}
	return result, nil
}

// Preview lists metadata only. No extraction or password input is accepted.
func Preview(ctx context.Context, name string, f io.ReadSeeker) (*Result, error) {
	var magic [4]byte
	if _, err := io.ReadFull(f, magic[:]); err != nil || string(magic[:]) == "LZIP" {
		return nil, ErrLimit
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	format, input, err := archiveinput.Identify(ctx, name, f, archiveinput.Options{})
	if err != nil {
		return nil, err
	}
	ex, ok := format.(archives.Extractor)
	if !ok {
		return nil, errors.New("unsupported format")
	}
	result := &Result{Entries: []Entry{}}
	var total int64
	count := 0
	err = ex.Extract(ctx, input, func(ctx context.Context, e archives.FileInfo) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		count++
		if count > MaxResults {
			result.Truncated = true
			return fs.SkipAll
		}
		if err := archiveinput.Validate(e.NameInArchive); err != nil {
			return err
		}
		if !e.IsDir() && !e.Mode().IsRegular() {
			return nil
		}
		p := path.Clean(e.NameInArchive)
		if p == "." && e.IsDir() {
			return nil
		}
		if !ValidPath(p) || e.Size() < 0 || e.Size() > math.MaxInt64-total {
			return ErrLimit
		}
		total += e.Size()
		if total > 4<<30 {
			return ErrLimit
		}
		dir := e.IsDir()
		result.Entries = append(result.Entries, Entry{Path: p, Size: e.Size(), Directory: &dir})
		return nil
	})
	if err != nil && !errors.Is(err, fs.SkipAll) {
		return nil, err
	}
	return result, nil
}

func boolPointer(v bool) *bool { return &v }
