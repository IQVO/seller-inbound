// Package cover is the days-of-supply rule of ADR 0021: for one seller's item,
// how many days the stock at the nodes lasts at the trailing demand and at the
// forecast demand, and whether BOTH looks are under the threshold. It is a pure
// function of its inputs; the use case gathers them.
package cover

import (
	"math"
	"time"

	"github.com/claudioed/seller-inbound/internal/domain/shared"
)

// Method names the rule, as the ADR does.
const Method = "cover-v1"

// DefaultThresholdDays is T when LOW_COVER_DAYS is unset: the plan's four weeks.
const DefaultThresholdDays = 28

// BackDays is the trailing window of the seller's demand, in days.
const BackDays = 28

// The forward basis of an assessment: the forecast scaled the demand, or the
// trailing demand stood in for it (no forecast row, or none to scale by).
const (
	BasisForecast = "FORECAST"
	BasisTrailing = "TRAILING_ONLY"
)

// Entity is the CloudEvents entity segment of SellerItemCoverChanged.
const Entity = "seller"

// Input is what one assessment needs, all in eaches. SellerUnits28 is the
// seller's own released units of the item over the last BackDays days;
// StockUnits its available units across nodes; ForecastUnits4w the F28 forecast
// of the item for the next four weeks (all regions); ReleasedUnits4w the units
// released over the last four weeks (all owners).
type Input struct {
	SellerUnits28   int64
	StockUnits      int64
	ForecastUnits4w int64
	ReleasedUnits4w int64
}

// Result is one assessment. Assessed is false when the seller has no demand
// for the item: there is no cover figure then.
type Result struct {
	Assessed      bool
	Low           bool
	CoverBackDays float64
	CoverFwdDays  float64
	ForwardBasis  string
}

// NormalizeThreshold answers T: the default for a value that is not positive.
func NormalizeThreshold(days int) int {
	if days <= 0 {
		return DefaultThresholdDays
	}
	return days
}

// Assess applies cover-v1. coverBack = S / (B/28); the forward demand is the
// trailing demand scaled by F4/A4 when both are known, so coverFwd =
// S x 28 x A4 / (B x F4). The comparison with T is exact integer arithmetic.
func Assess(in Input, thresholdDays int) Result {
	if in.SellerUnits28 <= 0 {
		return Result{}
	}
	t := int64(NormalizeThreshold(thresholdDays))
	stock, demand := in.StockUnits*BackDays, in.SellerUnits28
	res := Result{Assessed: true, ForwardBasis: BasisTrailing, CoverBackDays: days(stock, demand)}
	res.CoverFwdDays = res.CoverBackDays
	low := stock < t*demand
	if in.ForecastUnits4w > 0 && in.ReleasedUnits4w > 0 {
		res.ForwardBasis = BasisForecast
		res.CoverFwdDays = days(stock*in.ReleasedUnits4w, demand*in.ForecastUnits4w)
		low = low && stock*in.ReleasedUnits4w < t*demand*in.ForecastUnits4w
	}
	res.Low = low
	return res
}

// days is num/den rounded to two decimals.
func days(num, den int64) float64 {
	return math.Round(float64(num)/float64(den)*100) / 100
}

// Share is low/assessed rounded to four decimals (the ADR 0005 A3 rule); nil
// when nothing is assessed.
func Share(assessed, low int) *float64 {
	if assessed <= 0 {
		return nil
	}
	v := math.Round(float64(low)/float64(assessed)*10000) / 10000
	return &v
}

// StockRow is one seller's available units of one item at one node, from
// offer-availability's ListingAvailabilityChanged carrying an ownerRef.
type StockRow struct {
	SellerID      string
	CatalogItemID string
	NodeID        string
	AvailableQty  int
	AsOf          time.Time
}

// Validate checks the row before it is stored.
func (r StockRow) Validate() error {
	if !shared.ValidOwnerRef(r.SellerID) {
		return shared.Invalid("the owner must be a valid sellerId")
	}
	if !shared.ValidID(r.CatalogItemID) || !shared.ValidID(r.NodeID) {
		return shared.Invalid("catalogItemId and nodeId must be valid ids")
	}
	if r.AvailableQty < 0 {
		return shared.Invalid("availableQty must not be negative")
	}
	if r.AsOf.IsZero() {
		return shared.Invalid("asOf is required")
	}
	return nil
}

// SellerDemand is one seller's released units of one item over a window.
type SellerDemand struct {
	SellerID      string
	CatalogItemID string
	Units         int64
}

// State is the stored assessment of one (seller, item).
type State struct {
	SellerID      string
	CatalogItemID string
	Low           bool
	CoverBackDays float64
	CoverFwdDays  float64
	ForwardBasis  string
	AssessedAt    time.Time
}

// SellerItemCoverChanged is the analytics-only fact raised on the first
// assessment of a (seller, item) and on every change of `low`.
type SellerItemCoverChanged struct {
	shared.Header
	State
	ThresholdDays int
}

// NewChanged builds the event of a state at threshold T.
func NewChanged(s State, thresholdDays int) SellerItemCoverChanged {
	return SellerItemCoverChanged{Header: shared.Header{Version: 1, At: s.AssessedAt}, State: s, ThresholdDays: thresholdDays}
}

// EventName returns "SellerItemCoverChanged".
func (SellerItemCoverChanged) EventName() string { return "SellerItemCoverChanged" }

// Entity returns "seller".
func (SellerItemCoverChanged) Entity() string { return Entity }

// SubjectID returns the sellerId.
func (e SellerItemCoverChanged) SubjectID() string { return e.SellerID }

var _ shared.Event = SellerItemCoverChanged{}
