package http_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/claudioed/seller-inbound/internal/application/requests"
	"github.com/claudioed/seller-inbound/internal/application/usecases"
)

// TestShipmentShowsWhenItsArrivalWasFlaggedOverdue: GET /inbound-shipments/{id}
// carries arrivalOverdueAt once the sweep flagged the shipment (ADR 0025), the
// state stays SHIPPED, a late receipt still closes it, and the answer with every
// field present has exactly the InboundShipment schema's properties.
func TestShipmentShowsWhenItsArrivalWasFlaggedOverdue(t *testing.T) {
	a := newAPIWith(t, slog.New(slog.DiscardHandler), usecases.Config{ArrivalGrace: 120 * time.Hour})
	a.seller()
	plan := a.confirmedPlan("CASE_PACKED", gtinCase, 12)
	id := a.mustCode(http.MethodPost, "/inbound-plans/"+plan+"/shipments", "", 201)["shipmentId"].(string)
	carton := a.mustCode(http.MethodPost, "/inbound-shipments/"+id+"/cartons", cartonBody("", 12, ""), 201)["carton"].(map[string]any)["sscc"].(string)
	a.mustCode(http.MethodPost, "/inbound-shipments/"+id+"/labels", "", 200)
	a.mustCode(http.MethodPost, "/inbound-shipments/"+id+"/dispatches", "", 200)
	if got := a.mustCode(http.MethodGet, "/inbound-shipments/"+id, "", 200); got["arrivalOverdueAt"] != nil {
		t.Fatalf("a shipment in transit within its grace is not overdue: %v", got)
	}
	a.clock.Advance(121 * time.Hour)
	if out, err := a.svc.FlagOverdueShipments(context.Background()); err != nil || out.Flagged != 1 {
		t.Fatalf("sweep %+v %v", out, err)
	}
	got := a.mustCode(http.MethodGet, "/inbound-shipments/"+id, "", 200)
	if got["state"] != "SHIPPED" || got["arrivalOverdueAt"] != a.clock.Now().UTC().Format(time.RFC3339) {
		t.Fatalf("flagged shipment %v", got)
	}
	if err := a.svc.ApplyInboundReceipt(context.Background(), "rcpt-late", requests.InboundReceipt{ShipmentID: id, NodeID: "n-1", ReceivedAt: a.clock.Now(),
		Cartons: []requests.ReceiptCarton{{SSCC: carton, Status: "RECEIVED", Items: []requests.ReceiptItem{{GTIN: gtinCase, QtyEaches: 12}}}}}); err != nil {
		t.Fatal(err)
	}
	got = a.mustCode(http.MethodGet, "/inbound-shipments/"+id, "", 200)
	if got["state"] != "CLOSED" || got["arrivalOverdueAt"] == nil {
		t.Fatalf("after the late receipt %v", got)
	}
	checkShipmentAgainstContract(t, got, "receiptStalledAt")
}

// TestShipmentShowsWhenItsReceiptStalled: a RECEIVING shipment carries
// lastReceiptAt, and receiptStalledAt once the sweep flagged the stall
// (ADR 0026); the next receipt clears it.
func TestShipmentShowsWhenItsReceiptStalled(t *testing.T) {
	a := newAPIWith(t, slog.New(slog.DiscardHandler), usecases.Config{ArrivalGrace: 24 * time.Hour, ReceiptStallGrace: 48 * time.Hour})
	a.seller()
	plan := a.confirmedPlan("CASE_PACKED", gtinCase, 12)
	id := a.mustCode(http.MethodPost, "/inbound-plans/"+plan+"/shipments", "", 201)["shipmentId"].(string)
	carton := a.mustCode(http.MethodPost, "/inbound-shipments/"+id+"/cartons", cartonBody("", 12, ""), 201)["carton"].(map[string]any)["sscc"].(string)
	a.mustCode(http.MethodPost, "/inbound-shipments/"+id+"/labels", "", 200)
	a.mustCode(http.MethodPost, "/inbound-shipments/"+id+"/dispatches", "", 200)
	a.clock.Advance(25 * time.Hour)
	if out, err := a.svc.FlagOverdueShipments(context.Background()); err != nil || out.Flagged != 1 {
		t.Fatalf("transit sweep %+v %v", out, err)
	}
	receivedAt := a.clock.Now().UTC().Format(time.RFC3339)
	if err := a.svc.ApplyInboundReceipt(context.Background(), "rcpt-part", requests.InboundReceipt{ShipmentID: id, NodeID: "n-1", ReceivedAt: a.clock.Now(),
		Cartons: []requests.ReceiptCarton{{SSCC: unlistedSSCC, Status: "UNEXPECTED"}}}); err != nil {
		t.Fatal(err)
	}
	got := a.mustCode(http.MethodGet, "/inbound-shipments/"+id, "", 200)
	if got["state"] != "RECEIVING" || got["lastReceiptAt"] != receivedAt || got["receiptStalledAt"] != nil {
		t.Fatalf("receiving shipment %v", got)
	}
	a.clock.Advance(49 * time.Hour)
	if out, err := a.svc.FlagOverdueShipments(context.Background()); err != nil || out.Flagged != 1 {
		t.Fatalf("stall sweep %+v %v", out, err)
	}
	got = a.mustCode(http.MethodGet, "/inbound-shipments/"+id, "", 200)
	if got["state"] != "RECEIVING" || got["receiptStalledAt"] != a.clock.Now().UTC().Format(time.RFC3339) {
		t.Fatalf("stalled shipment %v", got)
	}
	checkShipmentAgainstContract(t, got, "receivedAt")
	if err := a.svc.ApplyInboundReceipt(context.Background(), "rcpt-rest", requests.InboundReceipt{ShipmentID: id, NodeID: "n-1", ReceivedAt: a.clock.Now(),
		Cartons: []requests.ReceiptCarton{{SSCC: carton, Status: "RECEIVED"}}}); err != nil {
		t.Fatal(err)
	}
	if got = a.mustCode(http.MethodGet, "/inbound-shipments/"+id, "", 200); got["receiptStalledAt"] != nil || got["state"] == "RECEIVING" {
		t.Fatalf("after the closing receipt %v", got)
	}
}

// unlistedSSCC is a valid SSCC no manifest of these tests lists.
const unlistedSSCC = "006141410000099993"

// checkShipmentAgainstContract: the live answer has exactly the InboundShipment
// schema's properties except the named ones its state cannot carry.
func checkShipmentAgainstContract(t *testing.T, live map[string]any, absent ...string) {
	t.Helper()
	raw, err := os.ReadFile("../../../../apis/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var spec map[string]any
	if err := yaml.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	props := slices.DeleteFunc(keysOf(dig(t, spec, "components", "schemas", "InboundShipment", "properties")),
		func(k string) bool { return slices.Contains(absent, k) })
	if got := keysOf(live); !slices.Equal(got, props) {
		body, _ := json.Marshal(live)
		t.Errorf("live fields %v differ from the schema properties %v (%s)", got, props, body)
	}
}
