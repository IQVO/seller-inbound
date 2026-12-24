package kafka_test

import (
	"context"
	"reflect"
	"testing"
	"time"

	kafkaconsumer "github.com/claudioed/seller-inbound/internal/adapters/inbound/kafka"
	"github.com/claudioed/seller-inbound/internal/domain/fastassortment"
)

func TestSourcingHandlersDecodeTheOrderIdOfAPlainRelease(t *testing.T) {
	s, c := sourcingFixture(t)
	if err := c.HandleMessage(context.Background(), event("rel-1", kafkaconsumer.TypeReleasedToNode, "asg-7f3c2d10", releasedPlain())); err != nil {
		t.Fatal(err)
	}
	lines, err := s.AssortmentFacts().OrderLines(context.Background(), "r-south", t0.Add(-24*time.Hour), t0.Add(24*time.Hour))
	want := []fastassortment.OrderLine{{OrderID: "ord-1", CatalogItemID: "cat-1", NodeID: "n1", RegionID: "r-south", Quantity: 2}}
	if err != nil || !reflect.DeepEqual(lines, want) {
		t.Fatalf("lines = %+v %v, want %+v", lines, err, want)
	}
}

func TestSourcingHandlersTakeTheOrderOfEachLineOfAMergedReleaseFromItsMembers(t *testing.T) {
	s, c := sourcingFixture(t)
	if err := c.HandleMessage(context.Background(), event("rel-1", kafkaconsumer.TypeReleasedToNode, "asg-7f3c2d10", releasedMerged())); err != nil {
		t.Fatal(err)
	}
	lines, err := s.AssortmentFacts().OrderLines(context.Background(), "r-south", t0.Add(-24*time.Hour), t0.Add(24*time.Hour))
	got := map[string]int{}
	for _, l := range lines {
		got[l.OrderID] += l.Quantity
	}
	if err != nil || !reflect.DeepEqual(got, map[string]int{"ord-1": 2, "ord-2": 3}) {
		t.Fatalf("units per order = %v %v, want ord-1 2 and ord-2 3", got, err)
	}
}

func TestSourcingHandlersKeepTheDemandOfAReleaseWithoutAnOrderId(t *testing.T) {
	s, c := sourcingFixture(t)
	d := releasedPlain()
	delete(d, "orderId")
	if err := c.HandleMessage(context.Background(), event("rel-1", kafkaconsumer.TypeReleasedToNode, "asg-7f3c2d10", d)); err != nil {
		t.Fatal(err)
	}
	if got := regionUnits(t, s, "cat-1"); got != 2 {
		t.Fatalf("region demand = %d, want 2", got)
	}
	if lines, _ := s.AssortmentFacts().OrderLines(context.Background(), "r-south", t0.Add(-24*time.Hour), t0.Add(24*time.Hour)); len(lines) != 0 {
		t.Fatalf("no order id, no co-occurrence fact: %+v", lines)
	}
}

func TestNodeProfileCarriesTheFastAssortmentVolume(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	c := f.nodes()
	for _, msg := range [][]byte{
		event("e1", kafkaconsumer.TypeNodeRegistered, "n-1", m{"nodeId": "n-1", "nodeType": "FULFILLMENT_CENTER", "operator": "VENDOR"}),
		event("e2", kafkaconsumer.TypeProfileDeclared, "n-1", m{"nodeId": "n-1", "profileRevision": 1, "fastAssortmentVolumeDm3": 4200}),
	} {
		if err := c.HandleMessage(ctx, msg); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := f.store.Nodes().Get(ctx, "n-1"); err != nil || n.FastAssortmentVolumeDm3 != 4200 {
		t.Fatalf("node = %+v %v", n, err)
	}
	if err := c.HandleMessage(ctx, event("e3", kafkaconsumer.TypeProfileDeclared, "n-1", m{"nodeId": "n-1", "profileRevision": 2})); err != nil {
		t.Fatal(err)
	}
	if n, _ := f.store.Nodes().Get(ctx, "n-1"); n.FastAssortmentVolumeDm3 != 0 {
		t.Fatalf("a profile without the key declares none: %+v", n)
	}
}
