package remote

import (
	"context"
	"github.com/pterodactyl/wings/internal/taskauth"
)

// TaskAuthorizer is optional for older clients and test doubles.
type TaskAuthorizer interface {
	TaskAuthReady() bool
	AuthorizeTask(ctx context.Context, server, actor, requestID, operation string) bool
}

func (c *client) TaskAuthReady() bool {
	id, token := c.credentials()
	return id != "" && token != "" && taskauth.Ready(c.baseUrl, c.httpClient)
}
func (c *client) AuthorizeTask(ctx context.Context, server, actor, requestID, operation string) bool {
	id, token := c.credentials()
	return taskauth.Allow(ctx, c.httpClient, c.baseUrl, id, token, server, actor, requestID, operation)
}
