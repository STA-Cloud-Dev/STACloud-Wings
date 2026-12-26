package filetasks

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestTaskHTTP(t *testing.T) {
	gin.SetMode(gin.TestMode)
	q := new(Queue)
	actor := uuid.NewString()
	api := gin.New()
	handler := func(c *gin.Context) {
		q.Handle(c, t.Context(), c.Param("server"), func(ctx context.Context, r Request) (*Result, error) {
			return &Result{Entries: []Entry{{Path: "hello.txt", Size: 3}}}, nil
		})
	}
	api.POST("/:server/tasks", handler)
	api.GET("/:server/tasks", handler)
	api.GET("/:server/tasks/:id", handler)
	api.DELETE("/:server/tasks/:id", handler)
	call := func(method, url, user, body string, status int) string {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, url, strings.NewReader(body))
		req.Header.Set("X-STACloud-Actor", user)
		api.ServeHTTP(w, req)
		require.Equal(t, status, w.Code, w.Body.String())
		return w.Body.String()
	}
	body := `{"operation":"search","root":"/","files":[],"query":"hello","request_id":"` + uuid.NewString() + `"}`
	call("POST", "/a/tasks", "", body, 403)
	call("POST", "/a/tasks", actor, strings.Replace(strings.Replace(body, "search", "compress", 1), "hello", "", 1), 422)
	bad := strings.Replace(body, "{", `{"password":"private",`, 1)
	require.NotContains(t, call("POST", "/a/tasks", actor, bad, 400), "private")
	var task Task
	require.NoError(t, json.Unmarshal([]byte(call("POST", "/a/tasks", actor, body, 202)), &task))
	require.NotEmpty(t, task.ID)
	url := "/a/tasks/" + task.ID
	call("GET", url, uuid.NewString(), "", 404)
	call("DELETE", "/b/tasks/"+task.ID, actor, "", 404)
	require.JSONEq(t, `{"tasks":[]}`, call("GET", "/b/tasks", actor, "", 200))
	require.Eventually(t, func() bool { j, _ := q.Lookup(Scope{"a", actor}, task.ID, false); return j.State == "completed" }, time.Second, time.Millisecond)
	require.Contains(t, call("GET", url, actor, "", 200), "hello.txt")
	require.Contains(t, call("GET", "/a/tasks", actor, "", 200), task.ID)
}

func TestWritePayloadLimits(t *testing.T) {
	gin.SetMode(gin.TestMode)
	q := &Queue{AuthorizeWrite: func(context.Context, Scope, Request) bool { return false }}
	actor := uuid.NewString()
	r := Request{Operation: "compress", Root: "/", RequestID: uuid.NewString()}
	for i := 0; i < 100; i++ {
		r.Files = append(r.Files, uuid.NewString()+strings.Repeat("a", 900))
	}
	b, err := json.Marshal(r)
	require.NoError(t, err)
	handler := gin.New()
	handler.POST("/tasks", func(c *gin.Context) {
		q.Handle(c, t.Context(), "server", func(context.Context, Request) (*Result, error) { panic("denied worker ran") })
	})
	for _, tc := range []struct {
		body   string
		status int
	}{{string(b), 403}, {string(b) + strings.Repeat(" ", 640<<10), 400}} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/tasks", strings.NewReader(tc.body))
		req.Header.Set("X-STACloud-Actor", actor)
		handler.ServeHTTP(w, req)
		require.Equal(t, tc.status, w.Code)
	}
	require.Empty(t, q.List(Scope{"server", actor}))
}
