// Package taskauth implements a single, fail-closed permission check against
// the configured Panel. It deliberately does not retry or follow redirects.
package taskauth

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/google/uuid"
)

func Ready(base string, client *http.Client) bool {
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || client == nil {
		return false
	}
	if t, ok := client.Transport.(*http.Transport); ok && t.TLSClientConfig != nil && t.TLSClientConfig.InsecureSkipVerify {
		return false
	}
	return true
}

func Allow(ctx context.Context, client *http.Client, base, id, token, server, actor, requestID, operation string) bool {
	if !Ready(base, client) || id == "" || token == "" {
		return false
	}
	for _, s := range []string{server, actor, requestID} {
		v, err := uuid.Parse(s)
		if err != nil || v == uuid.Nil || v.String() != s {
			return false
		}
	}
	switch operation {
	case "compress", "decompress", "multi_download":
	default:
		return false
	}
	b, err := json.Marshal(map[string]string{"actor": actor, "request_id": requestID, "operation": operation})
	if err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/servers/"+server+"/files/tasks/authorize", bytes.NewReader(b))
	if err != nil {
		return false
	}
	req.Header.Set("Authorization", "Bearer "+id+"."+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/vnd.pterodactyl.v1+json")
	hc := &http.Client{Transport: client.Transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := hc.Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return false
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 4097))
	if err != nil || len(data) > 4096 || ctx.Err() != nil {
		return false
	}
	// Accept only the contracted JSON object. Reject duplicate keys or trailing documents.
	var compact bytes.Buffer
	return json.Compact(&compact, data) == nil && compact.String() == `{"allowed":true}`
}
