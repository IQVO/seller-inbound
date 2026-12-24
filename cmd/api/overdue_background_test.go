package main

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/claudioed/seller-inbound/internal/adapters/outbound/memory"
	"github.com/claudioed/seller-inbound/internal/application/usecases"
)

func overdueService() *usecases.Service {
	s := memory.NewStore()
	return usecases.New(usecases.Deps{UoW: s.UnitOfWork(), Shipments: s.Shipments(), Outbox: s.Outbox(),
		Clock: memory.NewClock(time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC))}, usecases.Config{})
}

func names(ws []*worker) []string {
	out := make([]string, len(ws))
	for i, w := range ws {
		out[i] = w.name
	}
	return out
}

// TestBackgroundStartsTheArrivalOverdueWorker: the background start runs the
// arrival overdue sweep as a worker when its interval is set and none at 0,
// and the worker stops with the context.
func TestBackgroundStartsTheArrivalOverdueWorker(t *testing.T) {
	logger := slog.New(slog.DiscardHandler)
	ctx, cancel := context.WithCancel(context.Background())
	ws := startOptionalLoops(ctx, logger, runtimeEnv{overdueSweepInterval: time.Hour}, overdueService())
	if got := names(ws); len(got) != 1 || got[0] != "arrival overdue" {
		cancel()
		t.Fatalf("workers %v, want [arrival overdue]", got)
	}
	cancel()
	select {
	case <-ws[0].done:
	case <-time.After(5 * time.Second):
		t.Fatal("the arrival overdue worker did not stop with its context")
	}
	if off := startOptionalLoops(context.Background(), logger, runtimeEnv{}, overdueService()); len(off) != 0 {
		t.Fatalf("interval 0 started %v", names(off))
	}
}
