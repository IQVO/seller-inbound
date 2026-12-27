package requests

// PartnerApplicationApproved is the input of the policy that onboards a seller
// when partner-onboarding approves its application (ADR 0028): the fields of
// that event this context relies on.
type PartnerApplicationApproved struct {
	// PartnerID is the requested account id; it becomes the sellerId.
	PartnerID string
	// LegalName becomes the seller's name.
	LegalName string
	// Lanes are the approved partner lanes (SELLER, VENDOR); never empty.
	Lanes []string
}
