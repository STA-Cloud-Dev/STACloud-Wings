package filesystem

import (
	"context"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	"golang.org/x/sys/unix"

	"github.com/pterodactyl/wings/config"
	"github.com/pterodactyl/wings/internal/filetasks"
)

// Never publish a partial tree. Cross-device renames and unsupported kernels
// fail closed. The task queue supplies the commit gate only for authorized writes.
func (f *Filesystem) stageFileTask(ctx context.Context, r filetasks.Request) (*filetasks.Result, error) {
	commit, ok := filetasks.Committer(ctx)
	if !ok {
		return nil, fs.ErrPermission
	}
	cfg := config.Get().System
	base, err := stagingDirectory()
	if err != nil {
		return nil, err
	}
	target, err := f.taskOpen(r.Root, true)
	if err != nil {
		return nil, err
	}
	defer target.Close()
	name := "archive-" + uuid.NewString() + ".zip"
	if r.Operation == "decompress" {
		name = "extracted-" + uuid.NewString()
	}
	dest := path.Join(r.Root, name)
	if f.IsIgnored(dest, dest+"/") != nil {
		return nil, fs.ErrPermission
	}
	stage, err := os.MkdirTemp(base, ".wings-task-")
	if err != nil {
		return nil, err
	}
	var held, used int64
	defer func() {
		if err := os.RemoveAll(stage); err != nil {
			used = held
		}
		f.releaseDisk(held, used)
	}()
	payload := filepath.Join(stage, "payload")
	worker := filetasks.Staging{
		Open: func(rel string) (filetasks.Input, error) { return f.taskOpen(path.Join(r.Root, rel), false) },
		Reserve: func(n int64) error {
			if err := f.reserveDisk(n); err != nil {
				return err
			}
			held += n
			return nil
		},
		Allowed: func(rel string) bool {
			p := path.Join(dest, rel)
			return len(p) <= 4096 && f.IsIgnored(p, p+"/") == nil
		},
	}
	if err := worker.Prepare(ctx, r, payload); err != nil {
		if IsErrorCode(err, ErrCodeDiskSpace) {
			return nil, filetasks.ErrLimit
		}
		return nil, err
	}
	// Account for allocated blocks as well as logical bytes before publishing.
	var actual int64
	err = filepath.WalkDir(payload, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if !d.IsDir() {
			var st unix.Stat_t
			if err := unix.Lstat(p, &st); err != nil {
				return err
			}
			actual += max(st.Size, st.Blocks*512)
		}
		if f.isTest {
			return nil
		}
		return os.Chown(p, cfg.User.Uid, cfg.User.Gid)
	})
	if err != nil {
		return nil, err
	}
	if actual > held {
		if err := worker.Reserve(actual - held); err != nil {
			if IsErrorCode(err, ErrCodeDiskSpace) {
				return nil, filetasks.ErrLimit
			}
			return nil, err
		}
	}
	err = commit(func() error {
		// Re-open the authorized destination and reject replacement during processing.
		current, err := f.taskOpen(r.Root, true)
		if err != nil {
			return err
		}
		defer current.Close()
		a, err := target.Stat()
		if err != nil {
			return err
		}
		b, err := current.Stat()
		if err != nil {
			return err
		}
		if !os.SameFile(a, b) || f.IsIgnored(dest, dest+"/") != nil {
			return fs.ErrPermission
		}
		return unix.Renameat2(unix.AT_FDCWD, payload, int(current.Fd()), name, unix.RENAME_NOREPLACE)
	})
	if err != nil {
		return nil, err
	}
	used = held
	return &filetasks.Result{Path: name}, nil
}

func TaskStagingAvailable() bool {
	_, err := stagingDirectory()
	return err == nil
}

func stagingDirectory() (string, error) {
	cfg := config.Get().System
	base, err := filepath.EvalSymlinks(cfg.ArchiveDirectory)
	if err != nil {
		return "", err
	}
	volumes, err := filepath.EvalSymlinks(cfg.Data)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(base)
	if err != nil || !filepath.IsAbs(base) || !info.IsDir() || info.Mode().Perm()&0077 != 0 || base == volumes || strings.HasPrefix(base, volumes+"/") {
		return "", fs.ErrPermission
	}

	var staging, data unix.Stat_t
	if unix.Stat(base, &staging) != nil || unix.Stat(volumes, &data) != nil || staging.Dev != data.Dev || int(staging.Uid) != os.Geteuid() {
		return "", fs.ErrPermission
	}
	return base, nil
}
