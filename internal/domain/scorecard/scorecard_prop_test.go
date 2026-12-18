package scorecard

import (
	"errors"
	"math"
	"testing"
	"time"

	"pgregory.net/rapid"
)

func propCounts(t *rapid.T) Counts {
	reported := rapid.IntRange(0, 500).Draw(t, "reported")
	c := Counts{
		ShipmentsReceived: rapid.IntRange(0, 50).Draw(t, "shipments"),
		CartonsReported:   reported,
		CartonsReceived:   rapid.IntRange(0, reported).Draw(t, "received"),
		Violations:        rapid.IntRange(0, 12).Draw(t, "violations"),
		Discrepancies:     map[string]int{},
	}
	for _, k := range []string{"MissingCarton", "Short", "Over", "Damaged"} {
		if n := rapid.IntRange(0, 30).Draw(t, k); n > 0 {
			c.Discrepancies[k] = n
		}
	}
	return c
}

func propTotal(m map[string]int) int {
	n := 0
	for _, v := range m {
		n += v
	}
	return n
}

// propRank orders the tiers best to worst.
func propRank(t Tier) int {
	switch t {
	case TierGood:
		return 0
	case TierWatch:
		return 1
	}
	return 2
}

// propCheckRate: a rate is absent exactly when its denominator is not positive; a present one is the exact ratio
// rounded to four decimals.
func propCheckRate(t *rapid.T, what string, got *float64, num, den int) {
	if (got == nil) != (den <= 0) {
		t.Fatalf("%s %v for denominator %d", what, got, den)
	}
	if got == nil {
		return
	}
	exact := float64(num) / float64(den)
	if math.Abs(*got-exact) > 0.5e-4+1e-12 || *got < 0 {
		t.Fatalf("%s %v, exact %v", what, *got, exact)
	}
}

// TestComputeRatesProp: rates follow the counts (accuracy within [0,1] when no more cartons were received than
// reported), the window spans exactly its days, and the card never shares its kind map with the input.
func TestComputeRatesProp(t *testing.T) {
	now := time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC)
	rapid.Check(t, func(t *rapid.T) {
		c := propCounts(t)
		w := rapid.SampledFrom([]Window{Window7d, Window30d}).Draw(t, "window")
		card := Compute(w, now, c)

		propCheckRate(t, "accuracy", card.ReceiptAccuracyRate, c.CartonsReceived, c.CartonsReported)
		if card.ReceiptAccuracyRate != nil && *card.ReceiptAccuracyRate > 1 {
			t.Fatalf("accuracy %v above 1", *card.ReceiptAccuracyRate)
		}
		propCheckRate(t, "per-shipment rate", card.DiscrepancyRatePerShipment, propTotal(c.Discrepancies), c.ShipmentsReceived)
		if card.DiscrepanciesByKind == nil || propTotal(card.DiscrepanciesByKind) != propTotal(c.Discrepancies) {
			t.Fatalf("kinds %v from %v", card.DiscrepanciesByKind, c.Discrepancies)
		}
		card.DiscrepanciesByKind["Short"] += 1000
		if c.Discrepancies["Short"] >= 1000 {
			t.Fatalf("the card shares its kind map with the input")
		}
		if got := card.Until.Sub(card.Since); got != time.Duration(w.Days())*24*time.Hour {
			t.Fatalf("window %s spans %s", w, got)
		}
	})
}

// propSpecTier restates the declared thresholds of ADR 0005 A3 with literals: AT_RISK below 90% accuracy, at 2.0
// discrepancies per shipment or at 5 violations; WATCH below 98%, at 0.5 or at 1 violation.
func propSpecTier(acc, per *float64, viol int) int {
	switch {
	case acc != nil && *acc < 0.90, per != nil && *per >= 2.0, viol >= 5:
		return 2
	case acc != nil && *acc < 0.98, per != nil && *per >= 0.5, viol >= 1:
		return 1
	}
	return 0
}

// TestTierIsTheWorstSignalProp: the tier matches the declared thresholds, edges included, and never improves when
// accuracy falls, the discrepancy rate rises or violations grow.
func TestTierIsTheWorstSignalProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		acc := rapid.OneOf(rapid.Float64Range(0, 1), rapid.SampledFrom([]float64{0, 0.9, 0.98, 1, 0.8999, 0.9801})).Draw(t, "accuracy")
		per := rapid.OneOf(rapid.Float64Range(0, 4), rapid.SampledFrom([]float64{0, 0.5, 2, 0.4999, 1.9999})).Draw(t, "perShipment")
		viol := rapid.IntRange(0, 10).Draw(t, "violations")
		var pAcc, pPer *float64
		if rapid.Bool().Draw(t, "hasAccuracy") {
			pAcc = &acc
		}
		if rapid.Bool().Draw(t, "hasPerShipment") {
			pPer = &per
		}
		got := TierFor(pAcc, pPer, viol)
		if propRank(got) != propSpecTier(pAcc, pPer, viol) {
			t.Fatalf("TierFor(%v, %v, %d) = %s, the declared thresholds say rank %d", acc, per, viol, got, propSpecTier(pAcc, pPer, viol))
		}
		worseAcc := acc * rapid.Float64Range(0, 1).Draw(t, "accFactor")
		worsePer := per + rapid.Float64Range(0, 3).Draw(t, "perExtra")
		worseViol := viol + rapid.IntRange(0, 5).Draw(t, "violExtra")
		if pAcc != nil {
			pAcc = &worseAcc
		}
		if pPer != nil {
			pPer = &worsePer
		}
		if worse := TierFor(pAcc, pPer, worseViol); propRank(worse) < propRank(got) {
			t.Fatalf("tier improved from %s to %s with worse inputs", got, worse)
		}
		if TierFor(nil, nil, 0) != TierGood {
			t.Fatal("no signal must be GOOD")
		}
	})
}

// TestParseWindowProp: empty is the default, "7d" and "30d" are themselves, any other string is ErrInvalidWindow.
func TestParseWindowProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		s := rapid.OneOf(rapid.String(), rapid.SampledFrom([]string{"7d", "30d", "", " 7d", "7D", "07d", "7d\n", "1y"})).Draw(t, "window")
		w, err := ParseWindow(s)
		switch s {
		case "":
			if err != nil || w != DefaultWindow {
				t.Fatalf("empty = %v %v", w, err)
			}
		case "7d", "30d":
			if err != nil || string(w) != s || w.Days() != map[string]int{"7d": 7, "30d": 30}[s] {
				t.Fatalf("%q = %v %v", s, w, err)
			}
		default:
			if !errors.Is(err, ErrInvalidWindow) {
				t.Fatalf("%q = %v %v, want ErrInvalidWindow", s, w, err)
			}
		}
	})
}
