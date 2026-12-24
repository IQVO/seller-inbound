package fastassortment

import "sort"

// OrderLine is one released line of an order: the co-occurrence fact, read
// from order-sourcing's FulfillmentReleasedToNode (ids and quantities only).
type OrderLine struct {
	OrderID       string
	CatalogItemID string
	NodeID        string
	// RegionID is the region of the node the line was released to; empty
	// when the node view has not seen the node's region yet.
	RegionID string
	Quantity int
}

// BuildOrders folds the lines into the distinct item sets of the region's
// orders, ordered by order id, each set sorted. An order is skipped and
// counted in spread when any of its released lines is outside the region (or
// at a node whose region is not known): the order cannot be served from one
// region's fast node. An order with more than MaxOrderItems distinct items is
// left out without counting. Lines without an order id are ignored.
func BuildOrders(lines []OrderLine, regionID string) (orders [][]string, spread int) {
	type order struct {
		items  map[string]bool
		inside bool
	}
	byID := map[string]*order{}
	for _, l := range lines {
		if l.OrderID == "" {
			continue
		}
		o := byID[l.OrderID]
		if o == nil {
			o = &order{items: map[string]bool{}, inside: true}
			byID[l.OrderID] = o
		}
		o.items[l.CatalogItemID] = true
		if l.RegionID != regionID {
			o.inside = false
		}
	}
	ids := make([]string, 0, len(byID))
	for id := range byID {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		o := byID[id]
		if !o.inside {
			spread++
			continue
		}
		if len(o.items) <= MaxOrderItems {
			set := make([]string, 0, len(o.items))
			for it := range o.items {
				set = append(set, it)
			}
			sort.Strings(set)
			orders = append(orders, set)
		}
	}
	return orders, spread
}

// ItemUnits is the units the region demanded of one item over a window.
type ItemUnits struct {
	CatalogItemID string
	Units         int
}
