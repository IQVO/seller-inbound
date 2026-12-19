package http_test

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"strconv"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/claudioed/seller-inbound/internal/application/usecases"
	"github.com/claudioed/seller-inbound/internal/domain/fastassortment"
	"github.com/claudioed/seller-inbound/internal/domain/placementplan"
)

// propPage is the {items, nextCursor} body of a keyset-paged list.
type propPage struct {
	Items []struct {
		PlanID string `json:"planId"`
	} `json:"items"`
	NextCursor string `json:"nextCursor"`
}

// propPlanRow is one stored plan of a paged list: its id and creation instant.
type propPlanRow struct {
	id string
	at time.Time
}

// propLister is one keyset-paged list route and how to store a plan under it.
type propLister struct {
	name  string
	cfg   usecases.Config
	path  string
	query url.Values
	save  func(a *api, row propPlanRow) error
}

var propListers = []propLister{
	{name: "placement plans", path: "/placement-plans", query: url.Values{"sellerId": {"S-1"}},
		save: func(a *api, r propPlanRow) error {
			p, err := placementplan.Restore(placementplan.Snapshot{ID: placementplan.ID(r.id), SellerID: "S-1", CatalogItemID: "item-1",
				CoverDays: 14, WindowDays: 28, Basis: "demand-heat-v1", State: placementplan.Suggested, CreatedAt: r.at, Version: 1})
			if err != nil {
				return err
			}
			return a.store.PlacementPlans().Save(context.Background(), p)
		}},
	{name: "fast assortment plans", cfg: usecases.Config{FastAssortmentEnabled: true}, path: "/fast-assortment-plans", query: url.Values{"nodeId": {"n-1"}},
		save: func(a *api, r propPlanRow) error {
			p, err := fastassortment.Restore(fastassortment.Snapshot{ID: fastassortment.ID(r.id), NodeID: "n-1", RegionID: "r-1", Method: fastassortment.Method,
				Basis: fastassortment.BasisHeat, VolumeDm3: 100, CoverDays: 7, State: fastassortment.Suggested, CreatedAt: r.at, Version: 1})
			if err != nil {
				return err
			}
			return a.store.FastAssortmentPlans().Save(context.Background(), p)
		}},
}

// TestKeysetPagesConcatenateToTheFullListProp: keyset-paging a plan list with any limit walks every plan
// exactly once, newest first (createdAt, then planId, descending), whatever the plans' instants: ties and
// sub-second differences included (the database keeps microseconds). A page is never longer than its limit
// and the cursor is empty exactly when the page is short.
func TestKeysetPagesConcatenateToTheFullListProp(tt *testing.T) {
	for _, l := range propListers {
		tt.Run(l.name, func(tt *testing.T) {
			rapid.Check(tt, func(t *rapid.T) {
				a := newAPIWith(tt, slog.New(slog.DiscardHandler), l.cfg)
				n := rapid.IntRange(0, 12).Draw(t, "plans")
				var want []propPlanRow
				for i := range n {
					row := propPlanRow{id: fmt.Sprintf("plp-%02d", i), at: t0.Add(time.Duration(rapid.IntRange(0, 3000).Draw(t, "ms")) * time.Millisecond)}
					if err := l.save(a, row); err != nil {
						t.Fatalf("save %v: %v", row, err)
					}
					want = append(want, row)
				}
				slices.SortFunc(want, func(x, y propPlanRow) int {
					return cmp.Or(y.at.Compare(x.at), cmp.Compare(y.id, x.id))
				})
				limit := rapid.IntRange(1, 5).Draw(t, "limit")
				got := walkPages(t, a, l, limit, n)
				var ids []string
				for _, r := range want {
					ids = append(ids, r.id)
				}
				if !slices.Equal(got, ids) {
					t.Fatalf("pages of %d walked %v, want %v (instants %v)", limit, got, ids, want)
				}
			})
		})
	}
}

func walkPages(t *rapid.T, a *api, l propLister, limit, plans int) []string {
	var got []string
	cursor := ""
	for pages := 0; ; pages++ {
		if pages > plans+1 {
			t.Fatalf("paging does not terminate after %d pages: %v", pages, got)
		}
		q := url.Values{"limit": {strconv.Itoa(limit)}}
		for k, v := range l.query {
			q[k] = v
		}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		res := a.do("GET", l.path+"?"+q.Encode(), "")
		if res.code != 200 {
			t.Fatalf("GET page %d: %d %s", pages, res.code, res.body)
		}
		var page propPage
		if err := json.Unmarshal([]byte(res.body), &page); err != nil {
			t.Fatalf("page is not JSON: %v (%s)", err, res.body)
		}
		if len(page.Items) > limit || (len(page.Items) == limit) != (page.NextCursor != "") {
			t.Fatalf("page of %d items with limit %d and cursor %q", len(page.Items), limit, page.NextCursor)
		}
		for _, it := range page.Items {
			got = append(got, it.PlanID)
		}
		if page.NextCursor == "" {
			return got
		}
		cursor = page.NextCursor
	}
}
