package http

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/claudioed/seller-inbound/internal/application/requests"
	"github.com/claudioed/seller-inbound/internal/application/views"
	"github.com/claudioed/seller-inbound/internal/domain/shared"
)

const dateLayout = "2006-01-02"

// calendarEntryBody is the declare command of the demand calendar (ADR 0019).
type calendarEntryBody struct {
	Kind      string `json:"kind"`
	RegionID  string `json:"regionId,omitempty"`
	StartDate string `json:"startDate"`
	EndDate   string `json:"endDate"`
	LiftBps   int    `json:"liftBps"`
}

type calendarEntryOut struct {
	EntryID   string  `json:"entryId"`
	Kind      string  `json:"kind"`
	RegionID  string  `json:"regionId,omitempty"`
	StartDate string  `json:"startDate"`
	EndDate   string  `json:"endDate"`
	LiftBps   int     `json:"liftBps"`
	State     string  `json:"state"`
	Revision  int64   `json:"revision"`
	CreatedAt string  `json:"createdAt"`
	RetiredAt *string `json:"retiredAt,omitempty"`
}

func calendarOut(e views.CalendarEntry) calendarEntryOut {
	out := calendarEntryOut{EntryID: e.EntryID, Kind: e.Kind, RegionID: e.RegionID, StartDate: e.StartDate.UTC().Format(dateLayout),
		EndDate: e.EndDate.UTC().Format(dateLayout), LiftBps: e.LiftBps, State: e.State, Revision: e.Revision,
		CreatedAt: e.CreatedAt.UTC().Format(time.RFC3339)}
	if !e.RetiredAt.IsZero() {
		t := e.RetiredAt.UTC().Format(time.RFC3339)
		out.RetiredAt = &t
	}
	return out
}

// parseDate reads a YYYY-MM-DD UTC date; a bad one is validation-failed.
func parseDate(name, raw string) (time.Time, error) {
	t, err := time.Parse(dateLayout, raw)
	if err != nil {
		return time.Time{}, shared.Invalid("%s must be a date (YYYY-MM-DD)", name)
	}
	return t, nil
}

func (s *Server) handleCreateCalendarEntry(w http.ResponseWriter, r *http.Request) {
	var in calendarEntryBody
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, r, err)
		return
	}
	start, err := parseDate("startDate", in.StartDate)
	if err != nil {
		writeError(w, r, err)
		return
	}
	end, err := parseDate("endDate", in.EndDate)
	if err != nil {
		writeError(w, r, err)
		return
	}
	v, err := s.Service.CreateCalendarEntry(r.Context(), requests.CreateCalendarEntry{Kind: in.Kind, RegionID: in.RegionID,
		StartDate: start, EndDate: end, LiftBps: in.LiftBps})
	created(w, r, calendarOut(v), err)
}

func (s *Server) handleRetireCalendarEntry(w http.ResponseWriter, r *http.Request) {
	v, err := s.Service.RetireCalendarEntry(r.Context(), chi.URLParam(r, "entryId"))
	respond(w, r, calendarOut(v), err)
}

func (s *Server) handleListCalendarEntries(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	list, err := s.Service.ListCalendarEntries(r.Context(), q.Get("regionId"), q.Get("state"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	out := make([]calendarEntryOut, len(list))
	for i, e := range list {
		out[i] = calendarOut(e)
	}
	writeJSON(w, http.StatusOK, struct {
		Items []calendarEntryOut `json:"items"`
	}{out})
}
