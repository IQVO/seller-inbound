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
