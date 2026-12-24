package http

import (
	"github.com/claudioed/seller-inbound/internal/application/views"
	"github.com/claudioed/seller-inbound/internal/domain/shared"
)

// outlookNodeResponse is one node of one month of the capacity outlook (ADR
// 0021). The figures that are not known are omitted, never null.
type outlookNodeResponse struct {
	NodeID      string `json:"nodeId"`
	LimitDm3    *int64 `json:"limitDm3,omitempty"`
	ReservedDm3 int64  `json:"reservedDm3"`
	ExpectedDm3 *int64 `json:"expectedDm3,omitempty"`
	HeadroomDm3 *int64 `json:"headroomDm3,omitempty"`
	Basis       string `json:"basis"`
}

type outlookMonthResponse struct {
	Month string                `json:"month"`
	Kind  string                `json:"kind"`
	Nodes []outlookNodeResponse `json:"nodes"`
}

type capacityOutlookResponse struct {
	Months []outlookMonthResponse `json:"months"`
}

// parseOutlook reads ?outlook: absent, empty or false is the legacy answer.
func parseOutlook(raw string) (bool, error) {
	if raw == "" || raw == "false" {
		return false, nil
	}
	if raw == "true" {
		return true, nil
	}
	return false, shared.Invalid("outlook must be true or false")
}

func outlookOut(v views.CapacityOutlook) *capacityOutlookResponse {
	months := make([]outlookMonthResponse, len(v.Months))
	for i, m := range v.Months {
		nodes := make([]outlookNodeResponse, len(m.Nodes))
		for j, n := range m.Nodes {
			nodes[j] = outlookNodeResponse(n)
		}
		months[i] = outlookMonthResponse{Month: m.Month, Kind: m.Kind, Nodes: nodes}
	}
	return &capacityOutlookResponse{Months: months}
}
