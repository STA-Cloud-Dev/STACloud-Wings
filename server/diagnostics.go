package server

import (
	"context"
	"github.com/pterodactyl/wings/internal/telemetry"
	"time"
)

func (s *Server) LastExit() *telemetry.Exit { e, _ := s.history.Snapshot(time.Now()); return e }

func (s *Server) recordExit(manual bool) {
	now := time.Now()
	if source, ok := s.Environment.(interface {
		DiagnosticExit(context.Context) (uint32, bool, string, error)
	}); ok {
		ctx, cancel := context.WithTimeout(s.Context(), 2*time.Second)
		defer cancel()
		code, oom, detail, err := source.DiagnosticExit(ctx)
		s.history.Stop(now, manual, code, oom, detail, err)
		return
	}
	code, oom, err := s.Environment.ExitState()
	s.history.Stop(now, manual, code, oom, "", err)
}
