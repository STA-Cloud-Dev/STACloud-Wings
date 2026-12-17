package archiveinput

import (
	"context"
	"errors"
	"io"
	"path"
	"strings"
	"unicode/utf8"

	"github.com/mholt/archives"
	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
)

var ErrEncryptedZIP = errors.New("encrypted ZIP is unsupported")
var ErrOptions = errors.New("unsupported archive options")
var ErrPath = errors.New("invalid archive entry path")
var ErrLimit = errors.New("archive entry limit exceeded")

const MaxEntries = 100000

type Options struct {
	Password string
	Encoding string
}

var encodings = map[string]encoding.Encoding{
	"": nil, "utf-8": nil, "gb18030": simplifiedchinese.GB18030, "gbk": simplifiedchinese.GBK,
	"big5": traditionalchinese.Big5, "shift_jis": japanese.ShiftJIS, "euc-kr": korean.EUCKR,
	"windows-1258": charmap.Windows1258, "cp437": charmap.CodePage437,
}

// Identify always returns the stream positioned at the start, including on name fallback.
func Identify(ctx context.Context, name string, f io.ReadSeeker, o Options) (archives.Format, io.Reader, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	enc, ok := encodings[strings.ToLower(o.Encoding)]
	if !ok || len(o.Password) > 1024 {
		return nil, nil, ErrOptions
	}
	format, _, err := archives.Identify(ctx, "", f)
	if errors.Is(err, archives.NoMatch) {
		if _, err = f.Seek(0, io.SeekStart); err != nil {
			return nil, nil, err
		}
		format, _, err = archives.Identify(ctx, path.Base(name), f)
	}
	if err != nil {
		return nil, nil, err
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return nil, nil, err
	}
	switch a := format.(type) {
	case archives.Rar:
		a.Password = o.Password
		format = a
	case archives.SevenZip:
		a.Password = o.Password
		format = a
	case archives.Zip:
		a.TextEncoding = enc
		format = a
	}
	return format, f, nil
}

// Validate before joining a server path. Treat Windows separators as separators too.
func Validate(name string) error {
	if name == "" || len(name) > 4096 || !utf8.ValidString(name) || strings.ContainsAny(name, "\x00�") {
		return ErrPath
	}
	slash := strings.ReplaceAll(name, "\\", "/")
	if strings.HasPrefix(slash, "/") || (len(slash) >= 2 && slash[1] == ':') {
		return ErrPath
	}
	for _, part := range strings.Split(slash, "/") {
		if part == ".." {
			return ErrPath
		}
	}
	return nil
}
