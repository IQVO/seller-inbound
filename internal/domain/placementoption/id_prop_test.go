package placementoption

import (
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// TestParseIDInvertsIDProp: ParseID(ID(k, node)) is (k, node) for the node-carrying kinds with a non-empty node, and
// CURRENT carries no node. Any other string parses only when it is CURRENT or "<kind>:<node>" of a known kind.
func TestParseIDInvertsIDProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		kind := rapid.SampledFrom([]Kind{KindBestSingle, KindOptimizedSplit}).Draw(t, "kind")
		node := rapid.StringMatching(`[A-Za-z0-9][A-Za-z0-9._:-]{0,20}`).Draw(t, "node")
		gotKind, gotNode, ok := ParseID(ID(kind, node))
		if !ok || gotKind != kind || gotNode != node {
			t.Fatalf("ParseID(%q) = %q %q %v", ID(kind, node), gotKind, gotNode, ok)
		}
		if k, n, ok := ParseID(ID(KindCurrent, node)); !ok || k != KindCurrent || n != "" {
			t.Fatalf("CURRENT parsed as %q %q %v", k, n, ok)
		}
	})
}

func TestParseIDAcceptsOnlyWhatIDProducesProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		s := rapid.OneOf(rapid.String(), rapid.SampledFrom([]string{"CURRENT", "CURRENT:", "BEST_SINGLE:", "BEST_SINGLE:n1", "OPTIMIZED_SPLIT:x:y", ":n", "best_single:n1"})).Draw(t, "id")
		kind, node, ok := ParseID(s)
		if !ok {
			return
		}
		if ID(kind, node) != s {
			t.Fatalf("ParseID(%q) accepted as %q %q, which re-encodes as %q", s, kind, node, ID(kind, node))
		}
		if kind != KindCurrent && (node == "" || !strings.HasPrefix(s, string(kind)+":")) {
			t.Fatalf("ParseID(%q) = %q %q", s, kind, node)
		}
	})
}
