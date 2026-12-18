package http

import (
	"testing"

	"pgregory.net/rapid"
)

// TestIdempotencyKeyShapeProp: 1..128 printable ASCII characters are valid; one longer than 128 or holding a
// control, DEL or non-ASCII character is not. (The empty key is "absent": requestKey answers it before this runs.)
func TestIdempotencyKeyShapeProp(t *testing.T) {
	var printable []rune
	for c := rune(0x20); c <= 0x7e; c++ {
		printable = append(printable, c)
	}
	chars := rapid.RuneFrom(printable)
	rapid.Check(t, func(t *rapid.T) {
		valid := rapid.StringOfN(chars, 1, MaxIdempotencyKeyLength, -1).Draw(t, "valid")
		if !validIdempotencyKey(valid) {
			t.Fatalf("%q must be valid", valid)
		}
		if k := valid + rapid.StringOfN(chars, MaxIdempotencyKeyLength, MaxIdempotencyKeyLength+5, -1).Draw(t, "tail"); validIdempotencyKey(k) {
			t.Fatalf("%d-byte key must be invalid", len(k))
		}
		bad := rapid.RuneFrom([]rune{0x00, 0x09, 0x0a, 0x1f, 0x7f, 0x80, 'é', '界'}).Draw(t, "bad")
		cut := rapid.IntRange(0, len(valid)).Draw(t, "cut")
		if k := valid[:cut] + string(bad) + valid[cut:]; len(k) <= MaxIdempotencyKeyLength && validIdempotencyKey(k) {
			t.Fatalf("%q carries %U and must be invalid", k, bad)
		}
	})
}
