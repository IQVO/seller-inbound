package fastassortment_test

import (
	"reflect"
	"testing"

	fa "github.com/claudioed/seller-inbound/internal/domain/fastassortment"
)

func line(order, item, node, region string, qty int) fa.OrderLine {
	return fa.OrderLine{OrderID: order, CatalogItemID: item, NodeID: node, RegionID: region, Quantity: qty}
}

func TestBuildOrdersGroupsDistinctItemsPerOrder(t *testing.T) {
	orders, spread := fa.BuildOrders([]fa.OrderLine{
		line("o2", "b", "n1", "r1", 1), line("o1", "b", "n1", "r1", 1), line("o1", "a", "n1", "r1", 2), line("o1", "a", "n2", "r1", 1),
	}, "r1")
	if want := [][]string{{"a", "b"}, {"b"}}; !reflect.DeepEqual(orders, want) || spread != 0 {
		t.Fatalf("orders = %v spread = %d, want %v 0", orders, spread, want)
	}
}

func TestBuildOrdersSkipsAndCountsAnOrderSpreadOverRegions(t *testing.T) {
	orders, spread := fa.BuildOrders([]fa.OrderLine{
		line("o1", "a", "n1", "r1", 1), line("o1", "b", "n9", "r2", 1), // spread
		line("o2", "c", "n1", "r1", 1),
		line("o3", "d", "n7", "", 1), // node without a region yet: not provably in r1
	}, "r1")
	if want := [][]string{{"c"}}; !reflect.DeepEqual(orders, want) || spread != 2 {
		t.Fatalf("orders = %v spread = %d, want %v 2", orders, spread, want)
	}
}

func TestBuildOrdersKeepsEightItemsAndDropsNine(t *testing.T) {
	var eight, nine []fa.OrderLine
	for i := 0; i < 9; i++ {
		l := line("o9", string(rune('a'+i)), "n1", "r1", 1)
		nine = append(nine, l)
		if i < 8 {
			e := l
			e.OrderID = "o8"
			eight = append(eight, e)
		}
	}
	orders, spread := fa.BuildOrders(append(eight, nine...), "r1")
	if len(orders) != 1 || len(orders[0]) != fa.MaxOrderItems || spread != 0 {
		t.Fatalf("orders = %v spread = %d: eight distinct items stay, nine are dropped without counting", orders, spread)
	}
}

func TestBuildOrdersCountsDistinctItemsNotLines(t *testing.T) {
	var ls []fa.OrderLine
	for i := 0; i < 12; i++ {
		ls = append(ls, line("o1", string(rune('a'+i%3)), "n1", "r1", 1))
	}
	if orders, _ := fa.BuildOrders(ls, "r1"); len(orders) != 1 || len(orders[0]) != 3 {
		t.Fatalf("orders = %v", orders)
	}
}

func TestBuildOrdersIgnoresLinesWithoutAnOrderId(t *testing.T) {
	if orders, spread := fa.BuildOrders([]fa.OrderLine{line("", "a", "n1", "r1", 1)}, "r1"); len(orders) != 0 || spread != 0 {
		t.Fatalf("orders = %v spread = %d", orders, spread)
	}
}
