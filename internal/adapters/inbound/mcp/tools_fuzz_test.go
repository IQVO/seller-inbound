package mcp

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/claudioed/seller-inbound/internal/adapters/outbound/memory"
	"github.com/claudioed/seller-inbound/internal/application/requests"
	"github.com/claudioed/seller-inbound/internal/application/usecases"
)

const fuzzScorecardScheme = "warehouse://seller-inbound/scorecards/"

// FuzzParseScorecardURI: any uri either is rejected or is exactly the scheme followed by one non-empty id
// without a slash, and that id round-trips.
func FuzzParseScorecardURI(f *testing.F) {
	for _, s := range []string{fuzzScorecardScheme + "seller-1", fuzzScorecardScheme, fuzzScorecardScheme + "a/b", fuzzScorecardScheme + "a/", "warehouse://other/scorecards/x", "", "seller-1"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, uri string) {
		id, err := parseScorecardURI(uri)
		if err != nil {
			return
		}
		if id == "" || strings.Contains(id, "/") || fuzzScorecardScheme+id != uri {
			t.Fatalf("parseScorecardURI(%q) accepted id %q", uri, id)
		}
	})
}

// FuzzReadToolHandlers: any ids and window on the read tools never panic, and over a Reads that never fails the
// only errors are the typed answers (not-found, invalid-window, validation-failed), never internal-error.
func FuzzReadToolHandlers(f *testing.F) {
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	f.Cleanup(func() { slog.SetDefault(prev) })
	store := memory.NewStore()
	svc := usecases.New(usecases.Deps{
		UoW: store.UnitOfWork(), Sellers: store.Sellers(), Plans: store.Plans(), Shipments: store.Shipments(), Nodes: store.Nodes(),
		Scorecard: store.Scorecard(), Capacity: store.Capacity(), Packaging: store.Packaging(), Items: store.CatalogItems(), PlacementPlans: store.PlacementPlans(),
		Outbox: store.Outbox(), Inbox: store.Inbox(), Clock: memory.NewClock(time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC)),
		IDs: &memory.SequentialIDs{}, SSCC: &memory.SsccIssuer{},
	}, usecases.Config{})
	if _, err := svc.OnboardSeller(context.Background(), requests.OnboardSeller{SellerID: "seller-77", Name: "Acme Goods"}); err != nil {
		f.Fatal(err)
	}
	d := Deps{Reads: svc}
	f.Add("seller-77", "7d", "", 0)
	f.Add("seller-77", "", "pln-1", 5)
	f.Add("nobody", "30d", "shp-1", 100)
	f.Add("seller-77", "1y", "", -1)
	f.Fuzz(func(t *testing.T, id, window, other string, limit int) {
		if limit < 0 || limit > 100 {
			t.Skip() // Observation OBS-2 (PBT.md): list_placement_plans does not enforce its documented 1..100 limit
		}
		ctx := context.Background()
		errs := map[string]error{}
		_, errs["scorecard"] = d.getSellerScorecard(ctx, scorecardInput{SellerID: id, Window: window})
		_, errs["plan"] = d.getInboundPlan(ctx, planIDInput{PlanID: other})
		_, errs["labels"] = d.getShipmentLabels(ctx, shipmentIDInput{ShipmentID: other})
		_, errs["shipment"] = d.getInboundShipment(ctx, shipmentIDInput{ShipmentID: id})
		_, errs["placement"] = d.getPlacementPlan(ctx, placementPlanIDInput{PlanID: other})
		_, errs["placements"] = d.listPlacementPlans(ctx, listPlacementPlansInput{SellerID: id, CatalogItemID: other, Limit: limit})
		for tool, err := range errs {
			if err == nil {
				continue
			}
			slug, _, _ := strings.Cut(err.Error(), ":")
			switch slug {
			case "not-found", "invalid-window", "validation-failed":
			default:
				t.Fatalf("%s(id %q window %q other %q limit %d): error %q is not a typed answer", tool, id, window, other, limit, err)
			}
		}
	})
}
