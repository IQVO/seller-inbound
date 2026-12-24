package capacity

import "time"

// OutlookBasisDeclaredFlat names how the forward months of the outlook are
// estimated today (ADR 0021): the node's single declared monthly volume,
// carried flat. A node capacity plan, if one is ever published, adds a value.
const OutlookBasisDeclaredFlat = "DECLARED_FLAT"

// OutlookMonths is how many months the outlook shows: the current and two more.
const OutlookMonths = 3

// HistoryMonths is how many calendar months before the current one the
// expected reservation looks back over.
const HistoryMonths = 3

// MonthPlus answers the "YYYY-MM" key n months after (or, negative, before)
// month. The month must be valid.
func MonthPlus(month string, n int) string {
	first, err := time.Parse("2006-01", month)
	if err != nil {
		return month
	}
	return first.AddDate(0, n, 0).Format("2006-01")
}

// ExpectedDm3 is the rounded (half up) mean of the reserved dm3 of the months
// that have a row; ok is false without any: a gap month is not a zero.
func ExpectedDm3(history []int64) (expected int64, ok bool) {
	if len(history) == 0 {
		return 0, false
	}
	var sum int64
	for _, h := range history {
		sum += h
	}
	n := int64(len(history))
	return (2*sum + n) / (2 * n), true
}

// Headroom is the limit less the expected reservation; ok is false unless both
// are known. It is negative when the history already exceeds the limit.
func Headroom(limit, expected *int64) (headroom int64, ok bool) {
	if limit == nil || expected == nil {
		return 0, false
	}
	return *limit - *expected, true
}
