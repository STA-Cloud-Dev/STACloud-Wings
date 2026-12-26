package taskauth

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pterodactyl/wings/internal/filetasks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAuthorizeResponse(t *testing.T) {
	server, actor, id := uuid.NewString(), uuid.NewString(), uuid.NewString()
	for _, tc := range []struct {
		status int
		body   string
		ok     bool
	}{
		{200, `{"allowed":true}`, true}, {200, " { \"allowed\" : true }\n", true},
		{200, `{"allowed":false}`, false}, {200, `{"allowed":"true"}`, false},
		{200, `{"allowed":false,"allowed":true}`, false}, {200, `{"allowed":true}{}`, false},
		{200, strings.Repeat(" ", 4096) + `{"allowed":true}`, false}, {403, `{"allowed":true}`, false},
		{500, "", false}, {302, "", false},
	} {
		var calls atomic.Int32
		ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			assert.Equal(t, "POST", r.Method)
			assert.Equal(t, "/api/remote/servers/"+server+"/files/tasks/authorize", r.URL.Path)
			assert.Equal(t, "Bearer node.test", r.Header.Get("Authorization"))
			var payload map[string]string
			assert.NoError(t, json.NewDecoder(r.Body).Decode(&payload))
			assert.Equal(t, map[string]string{"actor": actor, "request_id": id, "operation": "compress"}, payload)
			if tc.status == 302 {
				w.Header().Set("Location", "/redirect")
			}
			w.WriteHeader(tc.status)
			fmt.Fprint(w, tc.body)
		}))
		c := ts.Client()
		base := ts.URL + "/api/remote"
		require.Equal(t, tc.ok, Allow(t.Context(), c, base, "node", "test", server, actor, id, "compress"))
		require.EqualValues(t, 1, calls.Load())
		ts.Close()
		require.False(t, Allow(t.Context(), c, base, "node", "test", server, actor, id, "compress"))
	}
	require.False(t, Ready("http://panel.invalid/api/remote", http.DefaultClient))
}

func TestQueueReauthorizes(t *testing.T) {
	for _, revoke := range []bool{true, false} {
		var calls atomic.Int32
		var published atomic.Bool
		ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			n := calls.Add(1)
			fmt.Fprintf(w, `{"allowed":%t}`, n == 1 || !revoke)
		}))
		defer ts.Close()
		q := filetasks.Queue{AuthorizeWrite: func(ctx context.Context, s filetasks.Scope, r filetasks.Request) bool {
			return Allow(ctx, ts.Client(), ts.URL+"/api/remote", "node", "test", s.Server, s.Actor, r.RequestID, r.Operation)
		}}
		scope := filetasks.Scope{Server: uuid.NewString(), Actor: uuid.NewString()}
		req := filetasks.Request{Root: "/world", Files: []string{"a"}, RequestID: uuid.NewString(), Operation: "multi_download"}
		task, code := q.Submit(t.Context(), scope, req, func(ctx context.Context, r filetasks.Request) (*filetasks.Result, error) {
			commit, _ := filetasks.Committer(ctx)
			err := commit(func() error { published.Store(true); return nil })
			return &filetasks.Result{Path: "archive.zip"}, err
		})
		require.Empty(t, code)
		require.Eventually(t, func() bool {
			j, _ := q.Lookup(scope, task.ID, false)
			return j.State == "failed" || j.State == "completed"
		}, time.Second, time.Millisecond)
		require.EqualValues(t, 2, calls.Load())
		require.Equal(t, !revoke, published.Load())
		j, _ := q.Lookup(scope, task.ID, false)
		if revoke {
			require.Nil(t, j.Result)
		} else {
			require.Equal(t, "archive.zip", j.Result.Path)
		}
	}
}
