package http

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/claudioed/seller-inbound/internal/application/requests"
	"github.com/claudioed/seller-inbound/internal/application/views"
	"github.com/claudioed/seller-inbound/internal/domain/shared"
	"github.com/go-chi/chi/v5"
)

// fastPlanBody is the compute command of the fast assortment advisory (ADR 0020).
type fastPlanBody struct {
	NodeID    string `json:"nodeId"`
	CoverDays *int   `json:"coverDays,omitempty"`
	Basis     string `json:"basis,omitempty"`
}

type fastItemOut struct {
	Rank            int    `json:"rank"`
	CatalogItemID   string `json:"catalogItemId"`
	CoverUnits      int    `json:"coverUnits"`
	FootprintDm3    int    `json:"footprintDm3"`
	CompletedOrders int    `json:"completedOrders"`
	Score           int    `json:"score"`
}

type fastPlanOut struct {
	PlanID             string        `json:"planId"`
	NodeID             string        `json:"nodeId"`
	RegionID           string        `json:"regionId"`
	Method             string        `json:"method"`
	Basis              string        `json:"basis"`
	VolumeDm3          int           `json:"volumeDm3"`
	CoverDays          int           `json:"coverDays"`
	Items              []fastItemOut `json:"items"`
	UnknownVolumeItems int           `json:"unknownVolumeItems"`
	SpreadOrders       int           `json:"spreadOrders"`
	State              string        `json:"state"`
	CreatedAt          string        `json:"createdAt"`
	SupersededAt       *string       `json:"supersededAt,omitempty"`
}

func fastPlanOf(p views.FastAssortmentPlan) fastPlanOut {
	out := fastPlanOut{PlanID: p.PlanID, NodeID: p.NodeID, RegionID: p.RegionID, Method: p.Method, Basis: p.Basis, VolumeDm3: p.VolumeDm3,
		CoverDays: p.CoverDays, Items: make([]fastItemOut, len(p.Items)), UnknownVolumeItems: p.UnknownVolumeItems,
		SpreadOrders: p.SpreadOrders, State: p.State, CreatedAt: p.CreatedAt.UTC().Format(time.RFC3339)}
	for i, it := range p.Items {
		out.Items[i] = fastItemOut(it)
	}
	if !p.SupersededAt.IsZero() {
		t := p.SupersededAt.UTC().Format(time.RFC3339)
		out.SupersededAt = &t
	}
	return out
}

type fastCoverageOut struct {
	PlanID                  string   `json:"planId"`
	NodeID                  string   `json:"nodeId"`
	From                    string   `json:"from"`
	To                      string   `json:"to"`
	AdvisedUnitsAtNode      int      `json:"advisedUnitsAtNode"`
	AdvisedUnitsInRegion    int      `json:"advisedUnitsInRegion"`
	HitRate                 *float64 `json:"hitRate,omitempty"`
	OrdersWholeInPlan       int      `json:"ordersWholeInPlan"`
	OrdersWholeInPlanAtNode int      `json:"ordersWholeInPlanAtNode"`
	CompletedOrderShare     *float64 `json:"completedOrderShare,omitempty"`
}

func (s *Server) handleComputeFastAssortmentPlan(w http.ResponseWriter, r *http.Request) {
	var in fastPlanBody
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, r, err)
		return
	}
	req := requests.ComputeFastAssortmentPlan{NodeID: in.NodeID, Basis: in.Basis}
	if in.CoverDays != nil {
		if *in.CoverDays == 0 {
			writeError(w, r, shared.Invalid("coverDays must be at least 1"))
			return
		}
		req.CoverDays = *in.CoverDays
	}
	v, err := s.Service.ComputeFastAssortmentPlan(r.Context(), req)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, fastPlanOf(v))
}

func (s *Server) handleGetFastAssortmentPlan(w http.ResponseWriter, r *http.Request) {
	v, err := s.Service.GetFastAssortmentPlan(r.Context(), chi.URLParam(r, "planId"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, fastPlanOf(v))
}

// handleListFastAssortmentPlans pages the plans newest first with the fleet
// keyset convention {items, nextCursor}; the cursor is "<createdAt RFC3339 (fractional seconds kept)>|<planId>".
func (s *Server) handleListFastAssortmentPlans(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := 50
	if raw := q.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 100 {
			writeError(w, r, fmt.Errorf("%w: limit must be 1..100", errMalformedRequest))
			return
		}
		limit = n
	}
	var afterCreatedAt time.Time
	var afterPlanID string
	if cur := q.Get("cursor"); cur != "" {
		parts := strings.SplitN(cur, "|", 2)
		t, err := time.Parse(time.RFC3339, parts[0])
		if len(parts) != 2 || err != nil {
			writeError(w, r, fmt.Errorf("%w: cursor must be \"<createdAt RFC 3339>|<planId>\"", errMalformedRequest))
			return
		}
		afterCreatedAt, afterPlanID = t.UTC(), parts[1]
	}
	plans, err := s.Service.ListFastAssortmentPlans(r.Context(), q.Get("nodeId"), afterCreatedAt, afterPlanID, limit)
	if err != nil {
		writeError(w, r, err)
		return
	}
	body := struct {
		Items      []fastPlanOut `json:"items"`
		NextCursor string        `json:"nextCursor"`
	}{Items: make([]fastPlanOut, len(plans))}
	for i, p := range plans {
		body.Items[i] = fastPlanOf(p)
	}
	if len(plans) == limit {
		last := plans[len(plans)-1]
		body.NextCursor = fmt.Sprintf("%s|%s", last.CreatedAt.UTC().Format(time.RFC3339Nano), last.PlanID)
	}
	writeJSON(w, http.StatusOK, body)
}

// coverageWindow reads from and to (dates, to inclusive); they default to the
// 28 days ending today.
func coverageWindow(r *http.Request, now time.Time) (from, to time.Time, err error) {
	q := r.URL.Query()
	to = now.UTC().Truncate(24 * time.Hour)
	if raw := q.Get("to"); raw != "" {
		if to, err = parseDate("to", raw); err != nil {
			return time.Time{}, time.Time{}, err
		}
	}
	from = to.AddDate(0, 0, -28)
	if raw := q.Get("from"); raw != "" {
		if from, err = parseDate("from", raw); err != nil {
			return time.Time{}, time.Time{}, err
		}
	}
	return from, to, nil
}

// handleFastAssortmentCoverage answers the measure of a plan (ADR 0020).
func (s *Server) handleFastAssortmentCoverage(w http.ResponseWriter, r *http.Request) {
	from, to, err := coverageWindow(r, time.Now())
	if err != nil {
		writeError(w, r, err)
		return
	}
	end := to.AddDate(0, 0, 1).Add(-time.Microsecond) // the day of `to` is part of the window
	c, err := s.Service.FastAssortmentCoverage(r.Context(), chi.URLParam(r, "planId"), from, end)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, fastCoverageOut{PlanID: c.PlanID, NodeID: c.NodeID, From: from.Format(dateLayout), To: to.Format(dateLayout),
		AdvisedUnitsAtNode: c.AdvisedUnitsAtNode, AdvisedUnitsInRegion: c.AdvisedUnitsInRegion, HitRate: c.HitRate,
		OrdersWholeInPlan: c.OrdersWholeInPlan, OrdersWholeInPlanAtNode: c.OrdersWholeInPlanAtNode, CompletedOrderShare: c.CompletedOrderShare})
}
