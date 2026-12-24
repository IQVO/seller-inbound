package overduecontract

import (
	"testing"
	"time"

	"github.com/claudioed/seller-inbound/internal/application/ports"
	"github.com/claudioed/seller-inbound/internal/application/views"
	"github.com/claudioed/seller-inbound/internal/domain/inboundshipment"
)

// nodeID is the destination node of every shipment of the suite.
const nodeID = "n-1"

// runStalled drives the stalled receipt cases (ADR 0026).
func runStalled(t *testing.T, newEnv func(t *testing.T) Env) {
	t.Run("lastReceiptAt and receiptStalledAt round-trip and a cleared stall saves", func(t *testing.T) {
		stallRoundTrip(t, newEnv(t).Shipments)
	})
	t.Run("stalled candidates are RECEIVING, unflagged, strictly before the bound, by (lastReceiptAt, id)", func(t *testing.T) {
		stallKeyset(t, newEnv(t).Shipments)
	})
}

// receiveAt saves a one-carton shipment shipped an hour before at, with a
// receipt at that instant for a carton the manifest does not list (second):
// its manifest carton is still open, so it is RECEIVING.
func receiveAt(t *testing.T, repo ports.ShipmentRepository, id, serial, second string, at time.Time) *inboundshipment.Shipment {
	t.Helper()
	s := shipAt(t, repo, id, serial, at.Add(-time.Hour))
	_, err := s.RecordReceipt(inboundshipment.Receipt{NodeID: nodeID, ReceivedAt: at, Cartons: []inboundshipment.ReceiptCarton{
		{SSCC: sscc(t, second), Status: inboundshipment.StatusUnexpected},
	}}, at)
	must(t, err)
	must(t, repo.Save(ctx, s))
	return s
}

func stallRoundTrip(t *testing.T, repo ports.ShipmentRepository) {
	s := shipAt(t, repo, "shp-1", "0001", base)
	_, err := s.RecordReceipt(inboundshipment.Receipt{NodeID: nodeID, ReceivedAt: base.Add(time.Hour), Cartons: []inboundshipment.ReceiptCarton{
		{SSCC: sscc(t, "0099"), Status: inboundshipment.StatusUnexpected},
	}}, base.Add(time.Hour))
	must(t, err)
	must(t, repo.Save(ctx, s))
	got, err := repo.Get(ctx, "shp-1")
	if err != nil || got.State() != inboundshipment.Receiving || !got.LastReceiptAt().Equal(base.Add(time.Hour)) || !got.ReceiptStalledAt().IsZero() {
		t.Fatalf("receiving shipment: %v last %v stalled %v", err, got.LastReceiptAt(), got.ReceiptStalledAt())
	}
	detected := base.Add(50 * time.Hour)
	_, err = got.MarkReceiptStalled(48*time.Hour, detected)
	must(t, err)
	must(t, repo.Save(ctx, got))
	stalled, err := repo.Get(ctx, "shp-1")
	if err != nil || !stalled.ReceiptStalledAt().Equal(detected) || stalled.Version() != got.Version() {
		t.Fatalf("stalled shipment: %v stalled %v", err, stalled.ReceiptStalledAt())
	}
	_, err = stalled.RecordReceipt(inboundshipment.Receipt{NodeID: nodeID, ReceivedAt: detected, Cartons: []inboundshipment.ReceiptCarton{
		{SSCC: sscc(t, "0001"), Status: inboundshipment.StatusReceived},
	}}, detected.Add(time.Hour))
	must(t, err)
	must(t, repo.Save(ctx, stalled))
	closed, err := repo.Get(ctx, "shp-1")
	if err != nil || !closed.ReceiptStalledAt().IsZero() || !closed.LastReceiptAt().Equal(detected.Add(time.Hour)) {
		t.Fatalf("closed shipment: %v last %v stalled %v", err, closed.LastReceiptAt(), closed.ReceiptStalledAt())
	}
}

// stallKeyset: shp-b and shp-a last received at base, shp-c an hour later,
// shp-late exactly at the bound (excluded), shp-stalled already flagged, a
// SHIPPED shipment long in transit (not this page).
func stallKeyset(t *testing.T, repo ports.ShipmentRepository) {
	receiveAt(t, repo, "shp-b", "0001", "0101", base)
	receiveAt(t, repo, "shp-a", "0002", "0102", base)
	receiveAt(t, repo, "shp-c", "0003", "0103", base.Add(time.Hour))
	receiveAt(t, repo, "shp-late", "0004", "0104", base.Add(2*time.Hour))
	flagged := receiveAt(t, repo, "shp-stalled", "0005", "0105", base.Add(-time.Hour))
	_, err := flagged.MarkReceiptStalled(time.Minute, base)
	must(t, err)
	must(t, repo.Save(ctx, flagged))
	shipAt(t, repo, "shp-transit", "0006", base.Add(-48*time.Hour))
	bound := base.Add(2 * time.Hour)
	all, err := repo.ListStalledReceiptCandidates(ctx, bound, views.OverdueCandidate{}, 10)
	wantIDs(t, "all stalled candidates", all, err, "shp-a", "shp-b", "shp-c")
	if !all[0].Since.Equal(base) || all[0].Since.Location() != time.UTC {
		t.Fatalf("lastReceiptAt %v", all[0].Since)
	}
	first, err := repo.ListStalledReceiptCandidates(ctx, bound, views.OverdueCandidate{}, 2)
	wantIDs(t, "bounded page", first, err, "shp-a", "shp-b")
	next, err := repo.ListStalledReceiptCandidates(ctx, bound, first[1], 2)
	wantIDs(t, "next page", next, err, "shp-c")
	transit, err := repo.ListOverdueCandidates(ctx, bound, views.OverdueCandidate{}, 10)
	wantIDs(t, "the in-transit page ignores receiving shipments", transit, err, "shp-transit")
}
