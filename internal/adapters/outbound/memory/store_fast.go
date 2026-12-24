package memory

import (
	"context"
	"sort"
	"time"

	"github.com/claudioed/seller-inbound/internal/application/ports"
	"github.com/claudioed/seller-inbound/internal/domain/fastassortment"
)

var (
	_ ports.FastAssortmentPlans = (*FastAssortmentPlans)(nil)
	_ ports.AssortmentFacts     = (*AssortmentFacts)(nil)
)

type itemVolume struct {
	dm3 int
	at  time.Time
}

// FastAssortmentPlans is the in-memory ports.FastAssortmentPlans.
type FastAssortmentPlans struct{ s *Store }

// Get returns the plan or ports.ErrNotFound.
func (r *FastAssortmentPlans) Get(ctx context.Context, id fastassortment.ID) (*fastassortment.Plan, error) {
	defer r.s.enter(ctx)()
	snap, ok := r.s.fastPlans[id]
	if !ok {
		return nil, ports.ErrNotFound
	}
	return fastassortment.Restore(snap)
}

// Save stores the plan under the concurrency rule.
func (r *FastAssortmentPlans) Save(ctx context.Context, p *fastassortment.Plan) error {
	defer r.s.enter(ctx)()
	old, ok := r.s.fastPlans[p.ID()]
	if !versionOK(old.Version, ok, p.Version()) {
		return ports.ErrConcurrentUpdate
	}
	r.s.fastPlans[p.ID()] = p.Snapshot()
	return nil
}

func (r *FastAssortmentPlans) newestFirst(nodeID string) []fastassortment.Snapshot {
	var snaps []fastassortment.Snapshot
	for _, snap := range r.s.fastPlans {
		if nodeID == "" || snap.NodeID == nodeID {
			snaps = append(snaps, snap)
		}
	}
	sort.Slice(snaps, func(i, j int) bool {
		if !snaps[i].CreatedAt.Equal(snaps[j].CreatedAt) {
			return snaps[i].CreatedAt.After(snaps[j].CreatedAt)
		}
		return snaps[i].ID > snaps[j].ID
	})
	return snaps
}

// LatestOf returns the node's newest plan, or ErrNotFound.
func (r *FastAssortmentPlans) LatestOf(ctx context.Context, nodeID string) (*fastassortment.Plan, error) {
	defer r.s.enter(ctx)()
	snaps := r.newestFirst(nodeID)
	if len(snaps) == 0 {
		return nil, ports.ErrNotFound
	}
	return fastassortment.Restore(snaps[0])
}

// List returns the plans newest first, keyset-paged after (afterCreatedAt, afterPlanID).
func (r *FastAssortmentPlans) List(ctx context.Context, nodeID string, afterCreatedAt time.Time, afterPlanID string, limit int) ([]*fastassortment.Plan, error) {
	defer r.s.enter(ctx)()
	out := []*fastassortment.Plan{}
	for _, snap := range r.newestFirst(nodeID) {
		if !afterCreatedAt.IsZero() && !snap.CreatedAt.Before(afterCreatedAt) &&
			(!snap.CreatedAt.Equal(afterCreatedAt) || string(snap.ID) >= afterPlanID) {
			continue
		}
		if len(out) == limit {
			break
		}
		p, err := fastassortment.Restore(snap)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

// AssortmentFacts is the in-memory ports.AssortmentFacts, over the demand
// lines and the item volumes of the store.
type AssortmentFacts struct{ s *Store }

// RegionItemDemand sums the released units per item at the region's nodes.
func (r *AssortmentFacts) RegionItemDemand(ctx context.Context, regionID string, from time.Time) ([]fastassortment.ItemUnits, error) {
	defer r.s.enter(ctx)()
	units := map[string]int{}
	for _, lines := range r.s.demand {
		for _, l := range lines {
			if l.ReleasedAt.Before(from) || r.s.nodes[l.NodeID].RegionID != regionID {
				continue
			}
			units[l.CatalogItemID] += l.Quantity
		}
	}
	out := make([]fastassortment.ItemUnits, 0, len(units))
	for id, n := range units {
		if n > 0 {
			out = append(out, fastassortment.ItemUnits{CatalogItemID: id, Units: n})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Units != out[j].Units {
			return out[i].Units > out[j].Units
		}
		return out[i].CatalogItemID < out[j].CatalogItemID
	})
	return out, nil
}

// OrderLines answers every line of the orders that touch the region in [from, to].
func (r *AssortmentFacts) OrderLines(ctx context.Context, regionID string, from, to time.Time) ([]fastassortment.OrderLine, error) {
	defer r.s.enter(ctx)()
	type keyed struct {
		assignment string
		group, no  int
		line       fastassortment.OrderLine
	}
	var all []keyed
	touches := map[string]bool{}
	for k, lines := range r.s.demand {
		for _, l := range lines {
			if l.OrderID == "" || l.ReleasedAt.Before(from) || l.ReleasedAt.After(to) {
				continue
			}
			region := r.s.nodes[l.NodeID].RegionID
			if region == regionID {
				touches[l.OrderID] = true
			}
			all = append(all, keyed{k.assignment, k.groupNo, l.LineNo, fastassortment.OrderLine{OrderID: l.OrderID,
				CatalogItemID: l.CatalogItemID, NodeID: l.NodeID, RegionID: region, Quantity: l.Quantity}})
		}
	}
	sort.Slice(all, func(i, j int) bool {
		a, b := all[i], all[j]
		if a.line.OrderID != b.line.OrderID {
			return a.line.OrderID < b.line.OrderID
		}
		if a.assignment != b.assignment {
			return a.assignment < b.assignment
		}
		if a.group != b.group {
			return a.group < b.group
		}
		return a.no < b.no
	})
	out := []fastassortment.OrderLine{}
	for _, k := range all {
		if touches[k.line.OrderID] {
			out = append(out, k.line)
		}
	}
	return out, nil
}

// SaveItemVolume keeps the latest declaration of the item's unit volume.
func (r *AssortmentFacts) SaveItemVolume(ctx context.Context, catalogItemID string, unitVolumeDm3 int, at time.Time) error {
	defer r.s.enter(ctx)()
	if old, ok := r.s.itemVolumes[catalogItemID]; ok && old.at.After(at) {
		return nil
	}
	r.s.itemVolumes[catalogItemID] = itemVolume{dm3: unitVolumeDm3, at: at}
	return nil
}

// ItemVolumes answers the known unit volumes of the items.
func (r *AssortmentFacts) ItemVolumes(ctx context.Context, catalogItemIDs []string) (map[string]int, error) {
	defer r.s.enter(ctx)()
	out := map[string]int{}
	for _, id := range catalogItemIDs {
		if v, ok := r.s.itemVolumes[id]; ok {
			out[id] = v.dm3
		}
	}
	return out, nil
}
