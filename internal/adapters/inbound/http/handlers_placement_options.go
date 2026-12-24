package http

import (
	"net/http"

	"github.com/claudioed/seller-inbound/internal/application/requests"
	"github.com/claudioed/seller-inbound/internal/application/views"
	"github.com/go-chi/chi/v5"
)

// The placement options of an inbound plan (ADR 0023).

type placementOptionBody struct {
	OptionID            string   `json:"optionId"`
	Kind                string   `json:"kind"`
	PlacementOption     string   `json:"placementOption"`
	DestinationNodeID   string   `json:"destinationNodeId"`
	RecipientNodeIDs    []string `json:"recipientNodeIds"`
	EffortBand          string   `json:"effortBand"`
	ForecastCoverageBps *int     `json:"forecastCoverageBps,omitempty"`
	CoveredRegions      []string `json:"coveredRegions"`
	CapacityEnforced    bool     `json:"capacityEnforced"`
	Current             bool     `json:"current"`
}

type placementOptionsResponse struct {
	PlanID  string                `json:"planId"`
	Basis   string                `json:"basis"`
	Options []placementOptionBody `json:"options"`
}

type placementChoiceBody struct {
	OptionID string `json:"optionId"`
}

type placementChoiceResponse struct {
	PlanID     string       `json:"planId"`
	OptionID   string       `json:"optionId"`
	Kind       string       `json:"kind"`
	EffortBand string       `json:"effortBand"`
	Rehomed    bool         `json:"rehomed"`
	Plan       planResponse `json:"plan"`
}

func nonNil(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

func placementOptionsOut(v views.PlacementOptions) placementOptionsResponse {
	out := placementOptionsResponse{PlanID: v.PlanID, Basis: v.Basis, Options: make([]placementOptionBody, len(v.Options))}
	for i, o := range v.Options {
		out.Options[i] = placementOptionBody{OptionID: o.OptionID, Kind: o.Kind, PlacementOption: o.PlacementOption, DestinationNodeID: o.DestinationNodeID,
			RecipientNodeIDs: nonNil(o.RecipientNodeIDs), EffortBand: o.EffortBand, ForecastCoverageBps: o.ForecastCoverageBps,
			CoveredRegions: nonNil(o.CoveredRegions), CapacityEnforced: o.CapacityEnforced, Current: o.Current}
	}
	return out
}

func (s *Server) handleGetPlacementOptions(w http.ResponseWriter, r *http.Request) {
	v, err := s.Service.GetPlacementOptions(r.Context(), chi.URLParam(r, "planId"))
	respond(w, r, placementOptionsOut(v), err)
}

func (s *Server) handleChoosePlacement(w http.ResponseWriter, r *http.Request) {
	var in placementChoiceBody
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, r, err)
		return
	}
	v, err := s.Service.ChoosePlacement(r.Context(), requests.ChoosePlacement{PlanID: chi.URLParam(r, "planId"), OptionID: in.OptionID})
	respond(w, r, placementChoiceResponse{PlanID: v.PlanID, OptionID: v.OptionID, Kind: v.Kind, EffortBand: v.EffortBand, Rehomed: v.Rehomed,
		Plan: planOut(v.Plan)}, err)
}
