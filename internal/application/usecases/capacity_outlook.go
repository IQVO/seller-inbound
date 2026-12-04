package usecases

import (
	"context"
	"errors"
	"sort"

	"github.com/claudioed/seller-inbound/internal/application/ports"
	"github.com/claudioed/seller-inbound/internal/application/views"
	"github.com/claudioed/seller-inbound/internal/domain/capacity"
	"github.com/claudioed/seller-inbound/internal/domain/seller"
	"github.com/claudioed/seller-inbound/internal/domain/shared"
)

// GetSellerCapacityOutlook answers the capacity outlook of ADR 0021: the
// current month and the next two, per node the seller actually ships to (a
// reservation in the current or the previous month). The limit is the node's
// declared monthly volume x the seller's CURRENT tier factor; the forward
// months carry the declared figure flat and the seller's own history (the mean
// of the three months before this one that have a row) as the expectation. An
// unknown seller is ports.ErrNotFound.
func (s *Service) GetSellerCapacityOutlook(ctx context.Context, sellerID string) (views.CapacityOutlook, error) {
	if _, err := s.d.Sellers.Get(ctx, seller.ID(sellerID)); err != nil {
		return views.CapacityOutlook{}, err
	}
	now := s.d.Clock.Now()
	current := shared.MonthOf(now)
	reserved, err := s.reservedByMonth(ctx, sellerID, current)
	if err != nil {
		return views.CapacityOutlook{}, err
	}
	nodeIDs := outlookNodeIDs(reserved, current)
	factor, err := s.tierFactorBps(ctx, sellerID, now)
	if err != nil {
		return views.CapacityOutlook{}, err
	}
	nodes := make(map[string]views.OutlookNode, len(nodeIDs))
	for _, id := range nodeIDs {
		n, err := s.outlookNode(ctx, id, current, factor, reserved)
		if err != nil {
			return views.CapacityOutlook{}, err
		}
		nodes[id] = n
	}
	out := views.CapacityOutlook{Months: make([]views.OutlookMonth, capacity.OutlookMonths)}
	for i := range out.Months {
		month := capacity.MonthPlus(current, i)
		m := views.OutlookMonth{Month: month, Kind: "ESTIMATE", Nodes: make([]views.OutlookNode, 0, len(nodeIDs))}
		if i == 0 {
			m.Kind = "CURRENT"
		}
		for _, id := range nodeIDs {
			n := nodes[id]
			n.ReservedDm3 = reserved[month][id]
			m.Nodes = append(m.Nodes, n)
		}
		out.Months[i] = m
	}
	return out, nil
}

// reservedByMonth reads the seller's reservations of the current month and of
// the HistoryMonths before it: month -> node -> dm3 (only the months and
// nodes that have a row appear).
func (s *Service) reservedByMonth(ctx context.Context, sellerID, current string) (map[string]map[string]int64, error) {
	out := map[string]map[string]int64{}
	for back := 0; back <= capacity.HistoryMonths; back++ {
		month := capacity.MonthPlus(current, -back)
		rows, err := s.d.Capacity.Allocations(ctx, sellerID, month)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			if out[month] == nil {
				out[month] = map[string]int64{}
			}
			out[month][r.NodeID] = r.ReservedDm3
		}
	}
	return out, nil
}

// outlookNodeIDs are the nodes with a reservation in the current or the
// previous month, ordered by id; never nil.
func outlookNodeIDs(reserved map[string]map[string]int64, current string) []string {
	seen := map[string]bool{}
	ids := []string{}
	for _, month := range []string{current, capacity.MonthPlus(current, -1)} {
		for id := range reserved[month] {
			if !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
	}
	sort.Strings(ids)
	return ids
}

// outlookNode builds the month-independent part of a node of the outlook: the
// limit, the expectation from history and the headroom.
func (s *Service) outlookNode(ctx context.Context, nodeID, current string, factorBps int, reserved map[string]map[string]int64) (views.OutlookNode, error) {
	n := views.OutlookNode{NodeID: nodeID, Basis: capacity.OutlookBasisDeclaredFlat}
	node, err := s.d.Nodes.Get(ctx, nodeID)
	if err != nil && !errors.Is(err, ports.ErrNotFound) {
		return n, err
	}
	if err == nil && node.Limits != nil && node.Limits.MonthlyVolumeDm3 > 0 {
		limit := capacity.LimitDm3(node.Limits.MonthlyVolumeDm3, factorBps)
		n.LimitDm3 = &limit
	}
	var history []int64
	for back := 1; back <= capacity.HistoryMonths; back++ {
		if dm3, ok := reserved[capacity.MonthPlus(current, -back)][nodeID]; ok {
			history = append(history, dm3)
		}
	}
	if expected, ok := capacity.ExpectedDm3(history); ok {
		n.ExpectedDm3 = &expected
	}
	if headroom, ok := capacity.Headroom(n.LimitDm3, n.ExpectedDm3); ok {
		n.HeadroomDm3 = &headroom
	}
	return n, nil
}
