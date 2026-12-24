package shared_test

import (
	"regexp"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/IQVO/product-discovery/internal/domain/shared"
)

var propIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,63}\z`)

// propBoundaryID draws ids of 62 to 66 characters (around MaxID), valid or with one foreign character at a random place.
func propBoundaryID() *rapid.Generator[string] {
	return rapid.Custom(func(t *rapid.T) string {
		b := []byte(strings.Repeat("a", rapid.IntRange(62, 66).Draw(t, "len")))
		if rapid.Bool().Draw(t, "foreign") {
			b[rapid.IntRange(0, len(b)-1).Draw(t, "at")] = rapid.SampledFrom([]byte{'-', '.', ' ', '/', '_', ':', 'Z', '0'}).Draw(t, "char")
		}
		return string(b)
	})
}

// TestValidIDMatchesItsDocumentedGrammarProp: ValidID accepts exactly 1..64 characters of A-Za-z0-9._:- starting with a
// letter or digit. Strings come from the id alphabet (both sides of the length and first-character rules) and from
// arbitrary text.
func TestValidIDMatchesItsDocumentedGrammarProp(t *testing.T) {
	gen := rapid.OneOf(rapid.String(), rapid.StringMatching(`[A-Za-z0-9._:-]{0,70}`), rapid.StringMatching(`[a-z0-9][a-z0-9._:-]{0,65}`), propBoundaryID())
	rapid.Check(t, func(t *rapid.T) {
		s := gen.Draw(t, "s")
		if got, want := shared.ValidID(s), propIDPattern.MatchString(s); got != want {
			t.Fatalf("ValidID(%q) = %v, want %v", s, got, want)
		}
	})
}

// FuzzValidID: ValidID never panics and agrees with the documented grammar on any string.
func FuzzValidID(f *testing.F) {
	for _, s := range []string{"", "a", "-a", "a-", "item-004512", "é", "a\x00", "\xff"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if got, want := shared.ValidID(s), propIDPattern.MatchString(s); got != want {
			t.Fatalf("ValidID(%q) = %v, want %v", s, got, want)
		}
	})
}
