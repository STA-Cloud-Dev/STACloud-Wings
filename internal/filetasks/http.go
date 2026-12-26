package filetasks

import (
	"context"
	"encoding/json"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func validTaskUUID(s string) bool {
	id, err := uuid.Parse(s)
	return err == nil && id != uuid.Nil && id.String() == s
}

// Handle is called only after Panel authentication and server lookup.
func (q *Queue) Handle(c *gin.Context, parent context.Context, serverID string, work Work) {
	c.Header("Cache-Control", "private, no-store")
	actor := c.GetHeader("X-STACloud-Actor")
	if !validTaskUUID(actor) {
		c.AbortWithStatusJSON(403, gin.H{"error_code": "forbidden"})
		return
	}
	scope := Scope{Server: serverID, Actor: actor}
	if c.Request.Method == http.MethodPost {
		var r Request
		dec := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 640<<10))
		dec.DisallowUnknownFields()
		if dec.Decode(&r) != nil || !validTaskUUID(r.RequestID) || dec.Decode(new(any)) != io.EOF {
			c.AbortWithStatusJSON(400, gin.H{"error_code": "invalid_request"})
			return
		}
		task, code := q.Submit(parent, scope, r, work)
		if code != "" {
			status := 400
			switch code {
			case "forbidden":
				status = 403
			case "unsupported_operation":
				status = 422
			case "request_conflict":
				status = 409
			case "busy":
				status = 429
			}
			c.AbortWithStatusJSON(status, gin.H{"error_code": code})
			return
		}
		c.JSON(202, task)
		return
	}
	id := c.Param("id")
	if id == "" {
		c.JSON(200, gin.H{"tasks": q.List(scope)})
		return
	}
	task, ok := q.Lookup(scope, id, c.Request.Method == http.MethodDelete)
	if !ok {
		c.AbortWithStatusJSON(404, gin.H{"error_code": "not_found"})
		return
	}
	c.JSON(200, task)
}
