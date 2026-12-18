package overduecontract

import (
	"testing"
	"time"

	"github.com/claudioed/seller-inbound/internal/application/ports"
	"github.com/claudioed/seller-inbound/internal/domain/inboundshipment"
)

// runReceiptClocks drives the receipt clock start of rows an image before
// ADR 0026 wrote: RECEIVING without a lastReceiptAt.
func runReceiptClocks(t *testing.T, newEnv func(t *testing.T) Env) {
	t.Run("untimed RECEIVING shipments get the instant, a bounded batch at a time, nothing else changes", func(t *testing.T) {
		receiptClocks(t, newEnv(t).Shipments)
	})
}

// untimedAt saves a RECEIVING shipment the way an older image leaves it: no
// lastReceiptAt.
func untimedAt(t *testing.T, repo ports.ShipmentRepository, id, serial, second string, at time.Time) {
	t.Helper()
	s := shipAt(t, repo, id, serial, at.Add(-time.Hour))
	_, err := s.RecordReceipt(inboundshipment.Receipt{NodeID: nodeID, ReceivedAt: at, Cartons: []inboundshipment.ReceiptCarton{
		{SSCC: sscc(t, second), Status: inboundshipment.StatusUnexpected},
	}}, at)
	must(t, err)
	snap := s.Snapshot()
	snap.LastReceiptAt = time.Time{}
	untimed, err := inboundshipment.Restore(snap)
	must(t, err)
	must(t, repo.Save(ctx, untimed))
}

func receiptClocks(t *testing.T, repo ports.ShipmentRepository) {
	untimedAt(t, repo, "shp-u1", "0001", "0101", base)
	untimedAt(t, repo, "shp-u2", "0002", "0102", base)
	timed := receiveAt(t, repo, "shp-timed", "0003", "0103", base)
	shipAt(t, repo, "shp-transit", "0004", base)
	healAt := base.Add(10 * time.Hour)
	untimed := []inboundshipment.ID{"shp-u1", "shp-u2"}
	before := versions(t, repo, untimed)
	for i, want := range []int{1, 1, 0} {
		n, err := repo.StartReceiptClocks(ctx, healAt, 1)
		if err != nil || n != want {
			t.Fatalf("batch %d: started %d (%v), want %d", i, n, err, want)
		}
	}
	for _, id := range untimed {
		got, err := repo.Get(ctx, id)
		if err != nil || !got.LastReceiptAt().Equal(healAt) || got.State() != inboundshipment.Receiving || !got.ReceiptStalledAt().IsZero() {
			t.Fatalf("%s: %v last %v", id, err, got.LastReceiptAt())
		}
	}
	for id, v := range versions(t, repo, untimed) {
		if v != before[id] {
			t.Fatalf("%s: v%d, want v%d: the clock start bumps no version", id, v, before[id])
		}
	}
	checkUntouched(t, repo, timed)
}

// checkUntouched: the clock start leaves a timed RECEIVING shipment and a
// shipment in transit as they were.
func checkUntouched(t *testing.T, repo ports.ShipmentRepository, timed *inboundshipment.Shipment) {
	t.Helper()
	got, err := repo.Get(ctx, "shp-timed")
	if err != nil || !got.LastReceiptAt().Equal(timed.LastReceiptAt()) || got.Version() != timed.Version() {
		t.Fatalf("a timed shipment changed: %v last %v", err, got.LastReceiptAt())
	}
	transit, err := repo.Get(ctx, "shp-transit")
	if err != nil || !transit.LastReceiptAt().IsZero() {
		t.Fatalf("a shipment in transit got a receipt clock: %v", err)
	}
}

// versions reads the stored version of each shipment.
func versions(t *testing.T, repo ports.ShipmentRepository, ids []inboundshipment.ID) map[inboundshipment.ID]int64 {
	t.Helper()
	out := make(map[inboundshipment.ID]int64, len(ids))
	for _, id := range ids {
		got, err := repo.Get(ctx, id)
		must(t, err)
		out[id] = got.Version()
	}
	return out
}
