// Package listingcontract is THE contract of the availability half of the
// placement view, ports.ListingView (ADR 0012, ADR 0022): one row per (item,
// node, owner). One suite, run against the in-memory double
// (memory/listing_contract_test.go) and against real Postgres
// (postgres/listing_integration_test.go).
package listingcontract

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/claudioed/seller-inbound/internal/application/ports"
	"github.com/claudioed/seller-inbound/internal/domain/network"
)

var (
	ctx = context.Background()
	t0  = time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
)

func row(listing, node, owner string, qty int, at time.Time) network.NodeAvailability {
	return network.NodeAvailability{ListingID: listing, CatalogItemID: "itm-1", NodeID: node, OwnerRef: owner, AvailableQty: qty, AsOf: at}
}

// Run runs every case against a fresh view from newView.
func Run(t *testing.T, newView func(t *testing.T) ports.ListingView) {
	t.Run("two owners of one item and node keep a row each", func(t *testing.T) { owners(t, newView(t)) })
	t.Run("an owner's next event replaces only its own row", func(t *testing.T) { replace(t, newView(t)) })
}

func save(t *testing.T, v ports.ListingView, r network.NodeAvailability) {
	t.Helper()
	if err := v.SaveAvailability(ctx, r); err != nil {
		t.Fatal(err)
	}
}

func owners(t *testing.T, v ports.ListingView) {
	save(t, v, row("lst-op", "fc-a", "", 30, t0))
	save(t, v, row("lst-x", "fc-a", "sel-x", 10, t0))
	save(t, v, row("lst-y", "fc-a", "sel-y", 5, t0))
	save(t, v, row("lst-b", "fc-b", "", 20, t0))
	got, err := v.Availability(ctx, "itm-1")
	if err != nil {
		t.Fatal(err)
	}
	want := []network.NodeAvailability{row("lst-op", "fc-a", "", 30, t0), row("lst-x", "fc-a", "sel-x", 10, t0),
		row("lst-y", "fc-a", "sel-y", 5, t0), row("lst-b", "fc-b", "", 20, t0)}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("availability = %+v\nwant %+v", got, want)
	}
}

func replace(t *testing.T, v ports.ListingView) {
	save(t, v, row("lst-op", "fc-a", "", 30, t0))
	save(t, v, row("lst-x", "fc-a", "sel-x", 10, t0))
	save(t, v, row("lst-x", "fc-a", "sel-x", 4, t0.Add(time.Minute)))
	got, _ := v.Availability(ctx, "itm-1")
	if len(got) != 2 || got[0].AvailableQty != 30 || got[1].AvailableQty != 4 || !got[1].AsOf.Equal(t0.Add(time.Minute)) {
		t.Fatalf("availability = %+v, want the operator's 30 and the owner's latest 4", got)
	}
}
