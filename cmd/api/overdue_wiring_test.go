package main

// SHIPMENT_ARRIVAL_GRACE must reach the service the composition root builds.

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/claudioed/seller-inbound/internal/adapters/outbound/memory"
	"github.com/claudioed/seller-inbound/internal/application/ports"
	"github.com/claudioed/seller-inbound/internal/application/usecases"
	"github.com/claudioed/seller-inbound/internal/application/views"
)

type boundSpy struct {
	ports.ShipmentRepository
	before, lastReceiptBefore time.Time
}

func (s *boundSpy) ListOverdueCandidates(_ context.Context, b time.Time, _ views.OverdueCandidate, _ int) ([]views.OverdueCandidate, error) {
	s.before = b
	return nil, nil
}

func (s *boundSpy) StartReceiptClocks(context.Context, time.Time, int) (int, error) { return 0, nil }

func (s *boundSpy) ListStalledReceiptCandidates(_ context.Context, b time.Time, _ views.OverdueCandidate, _ int) ([]views.OverdueCandidate, error) {
	s.lastReceiptBefore = b
	return nil, nil
}

// SHIPMENT_ARRIVAL_GRACE reaches the service built by the composition root.
func TestArrivalGraceReachesTheService(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	spy := &boundSpy{}
	svc := buildService(adapters{deps: usecases.Deps{Shipments: spy, Clock: memory.NewClock(now)}},
		runtimeEnv{arrivalGrace: 72 * time.Hour, receiptStallGrace: 30 * time.Hour}, slog.New(slog.DiscardHandler))
	if _, err := svc.FlagOverdueShipments(context.Background()); err != nil {
		t.Fatal(err)
	}
	if want := now.Add(-72 * time.Hour); !spy.before.Equal(want) {
		t.Fatalf("shippedBefore %v, want now-72h %v: SHIPMENT_ARRIVAL_GRACE is not wired", spy.before, want)
	}
	if want := now.Add(-30 * time.Hour); !spy.lastReceiptBefore.Equal(want) {
		t.Fatalf("lastReceiptBefore %v, want now-30h %v: SHIPMENT_RECEIPT_STALL_GRACE is not wired", spy.lastReceiptBefore, want)
	}
}
