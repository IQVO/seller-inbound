package fastassortment

import (
	"errors"
	"fmt"
	"time"

	"github.com/claudioed/seller-inbound/internal/domain/shared"
)

// The demand bases a plan can be computed under (copy of ADR 0012 / 0019).
const (
	BasisHeat     = "demand-heat-v1"
	BasisForecast = "demand-forecast-v1"
)

// CoverDays bounds of the compute command.
const (
	DefaultCoverDays = 7
	MinCoverDays     = 1
	MaxCoverDays     = 28
)

// ID identifies a fast-assortment plan (planId).
type ID string

// State is the lifecycle state of a plan.
type State string

// The two states: a newer plan of the same node supersedes the older one.
const (
	Suggested  State = "SUGGESTED"
	Superseded State = "SUPERSEDED"
)

// Snapshot is the persisted form of a plan. Restore validates it.
type Snapshot struct {
	ID                 ID
	NodeID             string
	RegionID           string
	Method             string
	Basis              string
	VolumeDm3          int
	CoverDays          int
	Items              []PickedItem
	UnknownVolumeItems int
	SpreadOrders       int
	State              State
	CreatedAt          time.Time
	SupersededAt       time.Time
	Version            int64
}

// Plan is the aggregate root: the advised fast assortment of one node.
type Plan struct{ s Snapshot }

// NewPlan is the input of Compute: the command's facts and the selection the
// method produced (empty is legal).
type NewPlan struct {
	ID                 ID
	NodeID             string
	RegionID           string
	VolumeDm3          int
	CoverDays          int
	Basis              string
	Items              []PickedItem
	UnknownVolumeItems int
	SpreadOrders       int
}

// Compute builds a SUGGESTED plan at version 1 and raises
// FastAssortmentSuggested. An empty plan is a legal answer.
func Compute(in NewPlan, now time.Time) (*Plan, []shared.Event, error) {
	p, err := build(Snapshot{ID: in.ID, NodeID: in.NodeID, RegionID: in.RegionID, Method: Method, Basis: in.Basis,
		VolumeDm3: in.VolumeDm3, CoverDays: in.CoverDays, Items: in.Items, UnknownVolumeItems: in.UnknownVolumeItems,
		SpreadOrders: in.SpreadOrders, State: Suggested, CreatedAt: now.UTC(), Version: 1})
	if err != nil {
		return nil, nil, shared.Invalid("fast assortment plan: %v", err)
	}
	s := p.s
	return p, []shared.Event{FastAssortmentSuggested{Header: shared.Header{Version: s.Version, At: s.CreatedAt},
		PlanID: s.ID, NodeID: s.NodeID, RegionID: s.RegionID, Method: s.Method, Basis: s.Basis, VolumeDm3: s.VolumeDm3,
		CoverDays: s.CoverDays, Items: p.Items(), UnknownVolumeItems: s.UnknownVolumeItems, SpreadOrders: s.SpreadOrders,
		CreatedAt: s.CreatedAt}}, nil
}

// Restore rebuilds a persisted plan, validating every invariant.
func Restore(s Snapshot) (*Plan, error) {
	p, err := build(s)
	if err != nil {
		return nil, shared.Corrupt("fast assortment plan %q: %v", s.ID, err)
	}
	return p, nil
}

func build(s Snapshot) (*Plan, error) {
	if err := check(s); err != nil {
		return nil, err
	}
	s.Items = append([]PickedItem(nil), s.Items...)
	s.CreatedAt, s.SupersededAt = s.CreatedAt.UTC(), shared.UTC(s.SupersededAt)
	return &Plan{s: s}, nil
}

func check(s Snapshot) error {
	if err := checkIdentity(s); err != nil {
		return err
	}
	if s.Method != Method {
		return fmt.Errorf("method must be %s", Method)
	}
	if s.Basis != BasisHeat && s.Basis != BasisForecast {
		return fmt.Errorf("basis must be %s or %s", BasisHeat, BasisForecast)
	}
	if s.VolumeDm3 < 1 {
		return errors.New("volumeDm3 must be at least 1")
	}
	if s.CoverDays < MinCoverDays || s.CoverDays > MaxCoverDays {
		return fmt.Errorf("coverDays must be between %d and %d", MinCoverDays, MaxCoverDays)
	}
	if s.UnknownVolumeItems < 0 || s.SpreadOrders < 0 {
		return errors.New("unknownVolumeItems and spreadOrders must not be negative")
	}
	if s.CreatedAt.IsZero() {
		return errors.New("createdAt is required")
	}
	if s.Version < 1 {
		return errors.New("version must be at least 1")
	}
	if err := checkItems(s.Items, s.VolumeDm3); err != nil {
		return err
	}
	return checkState(s)
}

func checkIdentity(s Snapshot) error {
	if !shared.ValidID(string(s.ID)) {
		return errors.New("planId is not a valid id")
	}
	if !shared.ValidID(s.NodeID) {
		return errors.New("nodeId is not a valid id")
	}
	if !shared.ValidID(s.RegionID) {
		return errors.New("regionId is not a valid id")
	}
	return nil
}

func checkItems(items []PickedItem, volume int) error {
	seen := map[string]bool{}
	total := 0
	for i, it := range items {
		if it.Rank != i+1 {
			return fmt.Errorf("items[%d].rank must follow the pick order, starting at 1", i)
		}
		if !shared.ValidID(it.CatalogItemID) {
			return fmt.Errorf("items[%d].catalogItemId is not a valid id", i)
		}
		if seen[it.CatalogItemID] {
			return fmt.Errorf("items[%d].catalogItemId %q appears twice", i, it.CatalogItemID)
		}
		if it.CoverUnits < 1 || it.FootprintDm3 < 1 || it.Score < 1 {
			return fmt.Errorf("items[%d]: coverUnits, footprintDm3 and score must be at least 1", i)
		}
		if it.CompletedOrders < 0 {
			return fmt.Errorf("items[%d].completedOrders must not be negative", i)
		}
		seen[it.CatalogItemID] = true
		total += it.FootprintDm3
	}
	if total > volume {
		return fmt.Errorf("the footprints (%d dm3) exceed the node's volume (%d dm3)", total, volume)
	}
	return nil
}

func checkState(s Snapshot) error {
	if s.State != Suggested && s.State != Superseded {
		return errors.New("state must be SUGGESTED or SUPERSEDED")
	}
	if s.State == Suggested && !s.SupersededAt.IsZero() {
		return errors.New("a suggested plan is not superseded")
	}
	if s.State == Superseded && s.SupersededAt.IsZero() {
		return errors.New("a superseded plan needs supersededAt")
	}
	return nil
}

// Supersede moves a SUGGESTED plan to SUPERSEDED: a newer plan of the same
// node was computed. It publishes no event; the newer plan's event is the record.
func (p *Plan) Supersede(now time.Time) error {
	if p.s.State == Superseded {
		return fmt.Errorf("%w: plan is already SUPERSEDED", shared.ErrIllegalTransition)
	}
	p.s.State, p.s.SupersededAt = Superseded, now.UTC()
	p.s.Version++
	return nil
}

// Snapshot returns the persisted form.
func (p *Plan) Snapshot() Snapshot {
	s := p.s
	s.Items = p.Items()
	return s
}

// ID returns the planId.
func (p *Plan) ID() ID { return p.s.ID }

// NodeID returns the node the advice is for.
func (p *Plan) NodeID() string { return p.s.NodeID }

// RegionID returns the node's region at compute time.
func (p *Plan) RegionID() string { return p.s.RegionID }

// CreatedAt returns when the plan was computed.
func (p *Plan) CreatedAt() time.Time { return p.s.CreatedAt }

// State returns the lifecycle state.
func (p *Plan) State() State { return p.s.State }

// Version returns the optimistic-concurrency version.
func (p *Plan) Version() int64 { return p.s.Version }

// Items returns a copy of the advised items.
func (p *Plan) Items() []PickedItem { return append([]PickedItem(nil), p.s.Items...) }
