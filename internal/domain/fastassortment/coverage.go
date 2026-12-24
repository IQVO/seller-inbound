package fastassortment

import "math"

// Coverage is the measure of a plan over a window (ADR 0020): how much of the
// region's demand for the advised items the fast node actually served, and
// how many of the orders that could be filled from the plan were.
type Coverage struct {
	// AdvisedUnitsAtNode and AdvisedUnitsInRegion: units of advised items
	// released to the node, and to the node's whole region.
	AdvisedUnitsAtNode   int
	AdvisedUnitsInRegion int
	// OrdersWholeInPlan are the orders every item of which is advised;
	// OrdersWholeInPlanAtNode are those released entirely to the node.
	OrdersWholeInPlan       int
	OrdersWholeInPlanAtNode int
}

// Measure computes the coverage of the advised items over the lines of the
// window's orders (lines of orders with at least one line in the region).
func Measure(advised []string, lines []OrderLine, nodeID, regionID string) Coverage {
	in := make(map[string]bool, len(advised))
	for _, it := range advised {
		in[it] = true
	}
	type order struct{ whole, atNode bool }
	orders := map[string]*order{}
	var c Coverage
	for _, l := range lines {
		if in[l.CatalogItemID] && l.RegionID == regionID {
			c.AdvisedUnitsInRegion += l.Quantity
			if l.NodeID == nodeID {
				c.AdvisedUnitsAtNode += l.Quantity
			}
		}
		if l.OrderID == "" {
			continue
		}
		o := orders[l.OrderID]
		if o == nil {
			o = &order{whole: true, atNode: true}
			orders[l.OrderID] = o
		}
		o.whole = o.whole && in[l.CatalogItemID]
		o.atNode = o.atNode && l.NodeID == nodeID
	}
	for _, o := range orders {
		if !o.whole {
			continue
		}
		c.OrdersWholeInPlan++
		if o.atNode {
			c.OrdersWholeInPlanAtNode++
		}
	}
	return c
}

// HitRate is advisedUnitsAtNode / advisedUnitsInRegion; ok is false when the
// region sold none of the advised items (the rate is then omitted, not 0).
func (c Coverage) HitRate() (float64, bool) {
	return ratio(c.AdvisedUnitsAtNode, c.AdvisedUnitsInRegion)
}

// CompletedOrderShare is the share of the orders that could be filled from the
// plan that were released whole to the node; ok is false without such orders.
func (c Coverage) CompletedOrderShare() (float64, bool) {
	return ratio(c.OrdersWholeInPlanAtNode, c.OrdersWholeInPlan)
}

func ratio(n, d int) (float64, bool) {
	if d == 0 {
		return 0, false
	}
	return math.Round(float64(n)/float64(d)*10000) / 10000, true
}
