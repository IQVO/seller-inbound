package requests

// ChoosePlacement is the command of the placement confirmation (ADR 0023):
// the seller picks one of the options the plan was offered.
type ChoosePlacement struct {
	PlanID   string
	OptionID string
}
