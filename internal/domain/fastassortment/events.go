package fastassortment

import (
	"time"

	"github.com/claudioed/seller-inbound/internal/domain/shared"
)

// Entity is the CloudEvents entity segment of the plan's event.
const Entity = "fastassortmentplan"

// FastAssortmentSuggested is raised by Compute: the advisory was recorded.
// No context consumes it in v1 (ADR 0020); analytics acknowledges it.
type FastAssortmentSuggested struct {
	shared.Header
	PlanID             ID
	NodeID             string
	RegionID           string
	Method             string
	Basis              string
	VolumeDm3          int
	CoverDays          int
	Items              []PickedItem
	UnknownVolumeItems int
	SpreadOrders       int
	CreatedAt          time.Time
}

// EventName returns "FastAssortmentSuggested".
func (FastAssortmentSuggested) EventName() string { return "FastAssortmentSuggested" }

// Entity returns "fastassortmentplan".
func (FastAssortmentSuggested) Entity() string { return Entity }

// SubjectID returns the planId.
func (e FastAssortmentSuggested) SubjectID() string { return string(e.PlanID) }

var _ shared.Event = FastAssortmentSuggested{}
