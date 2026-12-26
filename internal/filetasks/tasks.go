// Package filetasks holds bounded, per-actor jobs. It never retains request bodies.
package filetasks

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io/fs"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

type Request struct {
	Operation string   `json:"operation"`
	Root      string   `json:"root"`
	Files     []string `json:"files"`
	RequestID string   `json:"request_id"`
	Query     string   `json:"query"`
}

func ValidPath(s string) bool {
	for _, c := range s {
		if c < 32 || c == 127 {
			return false
		}
	}
	return len(s) <= 1024 && s != "." && fs.ValidPath(s) && !strings.ContainsAny(s, "\\\x00:\r\n") && strings.Count(s, "/") < 64
}

func (r Request) Validate() string {
	root := strings.TrimPrefix(r.Root, "/")
	if !strings.HasPrefix(r.Root, "/") || len(r.Root) > 1024 || (r.Operation != "search" && r.Query != "") || (r.Root != "/" && !ValidPath(root)) || len(r.RequestID) < 1 || len(r.RequestID) > 128 {
		return "invalid_request"
	}
	switch r.Operation {
	case "search":
		if strings.TrimSpace(r.Query) == "" || len(r.Query) > 128 || !utf8.ValidString(r.Query) || len(r.Files) != 0 {
			return "invalid_request"
		}
	case "analyze":
		if len(r.Files) != 0 {
			return "invalid_request"
		}
	case "preview":
		if len(r.Files) != 1 || !ValidPath(r.Files[0]) {
			return "invalid_request"
		}
	default:
		return "unsupported_operation"
	}
	return ""
}

type Entry struct {
	Path      string `json:"path"`
	Size      int64  `json:"size"`
	Directory *bool  `json:"is_directory,omitempty"`
}
type Result struct {
	Path      string  `json:"path,omitempty"`
	Entries   []Entry `json:"entries"`
	Truncated bool    `json:"truncated"`
}
type Task struct {
	ID        string  `json:"id"`
	Operation string  `json:"operation"`
	State     string  `json:"state"`
	Progress  *int    `json:"progress"`
	Done      int64   `json:"bytes_done"`
	Total     *int64  `json:"bytes_total"`
	Speed     *int64  `json:"speed_bps"`
	ETA       *int64  `json:"eta_seconds"`
	Error     *string `json:"error_code"`
	Result    *Result `json:"result"`
}
type Scope struct{ Server, Actor string }
type job struct {
	meter meter
	Task
	scope   Scope
	key     string
	hash    [32]byte
	cancel  context.CancelFunc
	expires time.Time
}

// A nil AuthorizeWrite keeps all mutating operations disabled.
type Queue struct {
	AuthorizeWrite func(context.Context, Scope, Request) bool
	mu             sync.Mutex
	jobs           map[string]*job
}

func (q *Queue) prune() {
	for id, j := range q.jobs {
		if !j.expires.IsZero() && time.Now().After(j.expires) {
			delete(q.jobs, id)
		}
	}
}
func (q *Queue) List(s Scope) []Task {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.prune()
	list := []Task{}
	budget := 1900000
	for _, j := range q.jobs {
		if j.scope == s {
			task := j.snapshot(time.Now())
			if task.Result != nil {
				cost := 0
				for _, e := range task.Result.Entries {
					cost += 6*len(e.Path) + 100
				}
				if cost > budget {
					task.Result = &Result{Entries: []Entry{}, Truncated: true}
				} else {
					budget -= cost
				}
			}
			list = append(list, task)
		}
	}
	return list
}
func (q *Queue) Lookup(s Scope, id string, cancel bool) (Task, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.prune()
	j := q.jobs[id]
	if j == nil || j.scope != s {
		return Task{}, false
	}
	if cancel && j.cancel != nil {
		j.cancel()
	}
	return j.snapshot(time.Now()), true
}

type Work func(context.Context, Request) (*Result, error)

func (q *Queue) Submit(parent context.Context, s Scope, r Request, work Work) (Task, string) {
	if s.Server == "" || s.Actor == "" || len(r.RequestID) == 0 || len(r.RequestID) > 128 {
		return Task{}, "invalid_request"
	}
	write := r.WriteValid()
	if write && q.AuthorizeWrite != nil {
		if !q.AuthorizeWrite(parent, s, r) {
			return Task{}, "forbidden"
		}
	} else if code := r.Validate(); code != "" {
		return Task{}, code
	}

	b, _ := json.Marshal(r)
	hash := sha256.Sum256(b)
	q.mu.Lock()
	defer q.mu.Unlock()
	q.prune()
	if q.jobs == nil {
		q.jobs = make(map[string]*job)
	}
	active, local, owned := 0, 0, 0
	for _, j := range q.jobs {
		if j.scope == s {
			owned++
		}
		if j.scope == s && j.key == r.RequestID {
			if hash != j.hash {
				return Task{}, "request_conflict"
			}
			return j.snapshot(time.Now()), ""
		}
		if j.cancel != nil {
			active++
			if j.scope.Server == s.Server {
				local++
			}
		}
	}
	if owned >= 32 || len(q.jobs) >= 256 || active >= 4 || local >= 1 {
		return Task{}, "busy"
	}
	ctx, cancel := context.WithTimeout(parent, 2*time.Minute)
	j := &job{Task: Task{ID: uuid.NewString(), State: "queued", Operation: r.Operation}, scope: s, key: r.RequestID, hash: hash, cancel: cancel}
	q.jobs[j.ID] = j
	if write {
		ctx = context.WithValue(ctx, meterKey{}, &j.meter)
		ctx = context.WithValue(ctx, commitKey{}, commitFunc(func(publish func() error) error {
			if !q.AuthorizeWrite(ctx, s, r) {
				return errors.New("permission revoked")
			}
			q.mu.Lock()
			defer q.mu.Unlock()
			if err := ctx.Err(); err != nil {
				return err
			}
			return publish()
		}))
	}
	go func() {
		defer cancel()
		q.mu.Lock()
		j.State = "running"
		q.mu.Unlock()
		result, err := run(ctx, r, work)
		q.mu.Lock()
		defer q.mu.Unlock()
		j.cancel = nil
		j.expires = time.Now().Add(10 * time.Minute)
		switch {
		case err == nil && result != nil && result.Path != "":
			done := 100
			j.State = "completed"
			j.Progress = &done
			j.Result = result
		case errors.Is(ctx.Err(), context.Canceled):
			j.State = "cancelled"
		case ctx.Err() != nil:
			code := "timeout"
			j.State = "failed"
			j.Error = &code
		case err != nil:
			code := "operation_failed"
			if errors.Is(err, ErrLimit) {
				code = "limit_exceeded"
			}
			j.State = "failed"
			j.Error = &code
		default:
			done := 100
			j.State = "completed"
			j.Progress = &done
			j.Result = result
		}
	}()
	return j.Task, ""
}

func run(ctx context.Context, r Request, work Work) (result *Result, err error) {
	defer func() {
		if recover() != nil {
			result = nil
			err = errors.New("worker failed")
		}
	}()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return work(ctx, r)
}

type commitKey struct{}
type commitFunc func(func() error) error

func Committer(ctx context.Context) (func(func() error) error, bool) {
	commit, ok := ctx.Value(commitKey{}).(commitFunc)
	return commit, ok
}
