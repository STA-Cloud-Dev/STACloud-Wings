package filesystem

import (
	"context"
	"io"
	"io/fs"
	"path"
	"strings"

	"github.com/pterodactyl/wings/internal/filetasks"
	"github.com/pterodactyl/wings/internal/ufs"
)

// Open each component relative to an already pinned directory descriptor.
// UnixFS.OpenFileat sets O_NOFOLLOW, including when openat2 is disabled.
func (f *Filesystem) taskOpen(name string, dir bool) (ufs.File, error) {
	current, err := f.unixFS.OpenFile(".", ufs.O_RDONLY|ufs.O_DIRECTORY, 0)
	if err != nil {
		return nil, err
	}
	prefix := "/"
	if f.IsIgnored("/") != nil {
		current.Close()
		return nil, fs.ErrPermission
	}
	if name == "." || name == "/" {
		return current, nil
	}
	parts := strings.Split(strings.Trim(name, "/"), "/")
	for i, part := range parts {
		prefix = path.Join(prefix, part)
		flags := ufs.O_RDONLY
		if dir || i < len(parts)-1 {
			flags |= ufs.O_DIRECTORY
		}
		if !filetasks.ValidPath(part) || f.IsIgnored(prefix, prefix+"/") != nil {
			current.Close()
			return nil, fs.ErrPermission
		}
		next, err := f.unixFS.OpenFileat(int(current.Fd()), part, flags, 0)
		current.Close()
		if err != nil {
			return nil, err
		}
		current = next
	}
	return current, nil
}

func (f *Filesystem) RunFileTask(ctx context.Context, r filetasks.Request) (*filetasks.Result, error) {
	if r.WriteValid() {
		return f.stageFileTask(ctx, r)
	}
	if r.Validate() != "" {
		return nil, fs.ErrInvalid
	}
	root := path.Join("/", r.Root)
	if r.Operation == "preview" {
		file, err := f.taskOpen(path.Join(root, r.Files[0]), false)
		if err != nil {
			return nil, err
		}
		defer file.Close()
		st, err := file.Stat()
		if err != nil || !st.Mode().IsRegular() || st.Size() > 128<<20 {
			return nil, filetasks.ErrLimit
		}
		return filetasks.Preview(ctx, r.Files[0], file)
	}
	d, err := f.taskOpen(root, true)
	if err != nil {
		return nil, err
	}
	defer d.Close()
	return filetasks.Scan(ctx, r, func(visit filetasks.Visit) error {
		count := 0
		var scan func(ufs.File, string, int) error
		scan = func(parent ufs.File, base string, depth int) error {
			if depth >= 64 {
				return filetasks.ErrLimit
			}
			for {
				if err := ctx.Err(); err != nil {
					return err
				}
				names, err := parent.Readdirnames(128)
				if err != nil && err != io.EOF {
					return err
				}
				for _, name := range names {
					count++
					if count > 100000 {
						return filetasks.ErrLimit
					}
					if err := ctx.Err(); err != nil {
						return err
					}
					rel := path.Join(base, name)
					full := path.Join(root, rel)
					if !filetasks.ValidPath(rel) || f.IsIgnored(full, full+"/") != nil {
						continue
					}
					st, err := f.unixFS.Lstatat(int(parent.Fd()), name)
					if err != nil {
						return err
					}
					if !st.IsDir() && !st.Mode().IsRegular() {
						continue
					}
					if err := visit(rel, st.Size(), st.IsDir()); err != nil {
						return err
					}
					if st.IsDir() {
						sub, err := f.unixFS.OpenFileat(int(parent.Fd()), name, ufs.O_RDONLY|ufs.O_DIRECTORY, 0)
						if err != nil {
							return err
						}
						err = scan(sub, rel, depth+1)
						sub.Close()
						if err != nil {
							return err
						}
					}
				}
				if err == io.EOF {
					return nil
				}
			}
		}
		return scan(d, "", 0)
	})
}
