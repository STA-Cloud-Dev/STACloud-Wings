package router

import (
	"context"

	"github.com/gin-gonic/gin"
	"github.com/pterodactyl/wings/config"
	"github.com/pterodactyl/wings/internal/filetasks"
	"github.com/pterodactyl/wings/remote"
	"github.com/pterodactyl/wings/router/middleware"
	"github.com/pterodactyl/wings/server"
	"github.com/pterodactyl/wings/server/filesystem"
)

type taskRoutes struct {
	queue filetasks.Queue
	auth  remote.TaskAuthorizer
}

func newTaskRoutes(m *server.Manager, client remote.Client) *taskRoutes {
	auth, _ := client.(remote.TaskAuthorizer)
	t := &taskRoutes{auth: auth}
	if t.writesEnabled() {
		t.queue.AuthorizeWrite = func(ctx context.Context, scope filetasks.Scope, r filetasks.Request) bool {
			if !t.writesEnabled() || ctx.Err() != nil {
				return false
			}
			s, ok := m.Get(scope.Server)
			if !ok || s.IsSuspended() || s.Context().Err() != nil {
				return false
			}
			if !auth.AuthorizeTask(ctx, scope.Server, scope.Actor, r.RequestID, r.Operation) {
				return false
			}
			current, ok := m.Get(scope.Server)
			return ok && current == s && !s.IsSuspended() && s.Context().Err() == nil && ctx.Err() == nil
		}
	}
	return t
}

func (t *taskRoutes) writesEnabled() bool {
	cfg := config.Get().System
	return !cfg.DisableFileTasks && cfg.EnableArchiveTasks && t.auth != nil && t.auth.TaskAuthReady() && filesystem.TaskStagingAvailable()
}

// The authenticated Panel must set this header from the signed-in user and
// authorize every operation. Never forward an untrusted browser header.
func (t *taskRoutes) handleFileTasks(c *gin.Context) {
	if config.Get().System.DisableFileTasks {
		c.AbortWithStatusJSON(404, gin.H{"error_code": "not_found"})
		return
	}
	s := middleware.ExtractServer(c)
	if s.IsSuspended() {
		c.AbortWithStatusJSON(403, gin.H{"error_code": "forbidden"})
		return
	}
	t.queue.Handle(c, s.Context(), s.ID(), s.Filesystem().RunFileTask)
}
