package views

// PlacementOption is one offered placement of a DRAFT plan (ADR 0023).
// ForecastCoverageBps is nil when no item of the plan has advice.
type PlacementOption struct {
	OptionID            string
	Kind                string
	PlacementOption     string
	DestinationNodeID   string
	RecipientNodeIDs    []string
	EffortBand          string
	ForecastCoverageBps *int
	CoveredRegions      []string
	CapacityEnforced    bool
	Current             bool
}

// PlacementOptions is the options of one plan, best coverage first.
type PlacementOptions struct {
	PlanID  string
	Basis   string
	Options []PlacementOption
}

// PlacementChoice is the answer of the placement confirmation: the option
// chosen, whether the plan moved, and the plan as it now stands.
type PlacementChoice struct {
	PlanID     string
	OptionID   string
	Kind       string
	EffortBand string
	Rehomed    bool
	Plan       Plan
}
