package http

import (
	"errors"
	"testing"
	"time"

	"github.com/claudioed/seller-inbound/internal/domain/shared"
)

// FuzzParseDate: any input is either refused as a validation failure or is exactly the canonical YYYY-MM-DD of a
// real UTC calendar day (midnight), so a date that is accepted always formats back to what was sent.
func FuzzParseDate(f *testing.F) {
	for _, s := range []string{"2026-10-24", "2026-02-30", "2026-2-3", "", " 2026-10-24", "2026-10-24T00:00:00Z", "0000-01-01", "9999-12-31", "２０２６-10-24", "2026-10-24\n"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		got, err := parseDate("startDate", raw)
		if err != nil {
			if !errors.Is(err, shared.ErrValidation) {
				t.Fatalf("parseDate(%q) = %v, want a validation error", raw, err)
			}
			return
		}
		if got.Format(dateLayout) != raw || got.Location() != time.UTC || got.Hour()+got.Minute()+got.Second()+got.Nanosecond() != 0 {
			t.Fatalf("parseDate(%q) = %v", raw, got)
		}
	})
}

// FuzzParseOutlook: only "", "false" and "true" are accepted; anything else is a validation error.
func FuzzParseOutlook(f *testing.F) {
	for _, s := range []string{"", "true", "false", "TRUE", "1", "yes", " true"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		got, err := parseOutlook(raw)
		switch raw {
		case "", "false":
			if err != nil || got {
				t.Fatalf("parseOutlook(%q) = %v %v", raw, got, err)
			}
		case "true":
			if err != nil || !got {
				t.Fatalf("parseOutlook(%q) = %v %v", raw, got, err)
			}
		default:
			if !errors.Is(err, shared.ErrValidation) || got {
				t.Fatalf("parseOutlook(%q) = %v %v", raw, got, err)
			}
		}
	})
}
