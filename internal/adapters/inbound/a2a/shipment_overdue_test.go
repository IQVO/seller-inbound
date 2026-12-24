package a2a

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/claudioed/seller-inbound/internal/application/views"
)

// TestTheShipmentCarriesArrivalOverdueAt: the shipment answer carries the
// overdue instant once flagged, also on a CLOSED shipment (ADR 0025), and
// omits it when the arrival was never overdue, the same as GET over REST.
func TestTheShipmentCarriesArrivalOverdueAt(t *testing.T) {
	at := time.Date(2026, 10, 29, 13, 15, 0, 0, time.UTC)
	flagged, err := json.Marshal(toShipmentDTO(views.Shipment{ShipmentID: "shp-1", State: "CLOSED", CreatedAt: at, ArrivalOverdueAt: at}))
	if err != nil || !strings.Contains(string(flagged), `"arrivalOverdueAt":"2026-10-29T13:15:00Z"`) {
		t.Fatalf("flagged shipment %s (%v)", flagged, err)
	}
	never, err := json.Marshal(toShipmentDTO(views.Shipment{ShipmentID: "shp-2", State: "SHIPPED", CreatedAt: at}))
	if err != nil || strings.Contains(string(never), "arrivalOverdueAt") {
		t.Fatalf("never-overdue shipment %s (%v)", never, err)
	}
}

// TestTheShipmentCarriesItsReceiptStall: a RECEIVING shipment carries
// lastReceiptAt and, once flagged, receiptStalledAt (ADR 0026); both are
// omitted before the first receipt, the same as GET over REST.
func TestTheShipmentCarriesItsReceiptStall(t *testing.T) {
	last := time.Date(2026, 10, 26, 9, 0, 0, 0, time.UTC)
	at := last.Add(48*time.Hour + 15*time.Minute)
	stalled, err := json.Marshal(toShipmentDTO(views.Shipment{ShipmentID: "shp-1", State: "RECEIVING", CreatedAt: last, LastReceiptAt: last, ReceiptStalledAt: at}))
	if err != nil || !strings.Contains(string(stalled), `"lastReceiptAt":"2026-10-26T09:00:00Z","receiptStalledAt":"2026-10-28T09:15:00Z"`) {
		t.Fatalf("stalled shipment %s (%v)", stalled, err)
	}
	transit, err := json.Marshal(toShipmentDTO(views.Shipment{ShipmentID: "shp-2", State: "SHIPPED", CreatedAt: last}))
	if err != nil || strings.Contains(string(transit), "lastReceiptAt") || strings.Contains(string(transit), "receiptStalledAt") {
		t.Fatalf("in-transit shipment %s (%v)", transit, err)
	}
}
