package categoryview_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/IQVO/product-discovery/internal/domain/categoryview"
	"github.com/IQVO/product-discovery/internal/domain/shared"
)

// propVocabulary is a small set of names (plural and singular forms) so that a text query matches many categories.
var propVocabulary = []string{"Kettle", "Kettles", "Mug", "Mugs", "Pan", "Home"}

// propForest draws an acyclic tree: category i has no parent or a parent among 0..i-1; the result is shuffled.
func propForest(t *rapid.T, minSize int) []categoryview.Category {
	n := rapid.IntRange(minSize, 12).Draw(t, "size")
	cats := make([]categoryview.Category, n)
	for i := range cats {
		parent := ""
		if i > 0 && rapid.IntRange(0, 3).Draw(t, "hasParent") > 0 {
			parent = cats[rapid.IntRange(0, i-1).Draw(t, "parent")].ID
		}
		name := rapid.OneOf(rapid.StringMatching(`[A-Za-z]{1,6}`), rapid.SampledFrom(propVocabulary)).Draw(t, "name")
		cats[i] = categoryview.Category{ID: fmt.Sprintf("c%d", i), ParentID: parent, Name: name, Path: rapid.StringMatching(`[a-c/]{0,5}`).Draw(t, "path")}
	}
	return rapid.Permutation(cats).Draw(t, "order")
}

func propIndex(cats []categoryview.Category) map[string]categoryview.Category {
	m := map[string]categoryview.Category{}
	for _, c := range cats {
		m[c.ID] = c
	}
	return m
}

// propDescendants is the reference subtree: id and everything below it, found by repeated scans of the parent links.
func propDescendants(cats []categoryview.Category, id string) map[string]bool {
	in := map[string]bool{id: true}
	for grew := true; grew; {
		grew = false
		for _, c := range cats {
			if !in[c.ID] && in[c.ParentID] {
				in[c.ID], grew = true, true
			}
		}
	}
	return in
}

// TestNewKeepsEveryCategoryOrderedAndNavigableProp: any acyclic tree is accepted whatever the input order; Categories come
// back ordered by path then id with nothing lost, Get finds each, Names runs root to node, and Subtree is exactly the node
// plus its descendants, once each.
func TestNewKeepsEveryCategoryOrderedAndNavigableProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		cats := propForest(t, 0)
		version := int64(rapid.IntRange(1, 9).Draw(t, "version"))
		v, err := categoryview.New(version, cats)
		if err != nil {
			t.Fatalf("New(%d, %+v): %v", version, cats, err)
		}
		if v.Version() != version || len(v.Categories()) != len(cats) {
			t.Fatalf("version %d, %d categories; want %d and %d", v.Version(), len(v.Categories()), version, len(cats))
		}
		propCheckOrder(t, v.Categories())
		byID := propIndex(cats)
		for _, c := range cats {
			if g, ok := v.Get(c.ID); !ok || g != c {
				t.Fatalf("Get(%s) = %+v, %v; want %+v", c.ID, g, ok, c)
			}
			propCheckNavigation(t, v, cats, byID, c)
		}
		if _, ok := v.Get("nope"); ok || v.Names("nope") != nil || v.Subtree("nope") != nil || v.Names("") != nil {
			t.Fatal("an unknown id was found")
		}
	})
}

func propCheckOrder(t *rapid.T, got []categoryview.Category) {
	t.Helper()
	for i, c := range got {
		if i > 0 && (got[i-1].Path > c.Path || (got[i-1].Path == c.Path && got[i-1].ID >= c.ID)) {
			t.Fatalf("not ordered by path then id: %+v", got)
		}
	}
}

func propCheckNavigation(t *rapid.T, v categoryview.View, cats []categoryview.Category, byID map[string]categoryview.Category, c categoryview.Category) {
	var want []string
	for cur, ok := c, true; ok; cur, ok = byID[cur.ParentID] {
		want = append([]string{cur.Name}, want...)
		if cur.ParentID == "" {
			break
		}
	}
	if names := v.Names(c.ID); !slices.Equal(names, want) {
		t.Fatalf("Names(%s) = %v, want %v", c.ID, names, want)
	}
	sub := v.Subtree(c.ID)
	ref := propDescendants(cats, c.ID)
	if len(sub) == 0 || sub[0] != c.ID || len(sub) != len(ref) {
		t.Fatalf("Subtree(%s) = %v, want %d ids led by itself", c.ID, sub, len(ref))
	}
	seen := map[string]bool{}
	for _, id := range sub {
		if !ref[id] || seen[id] {
			t.Fatalf("Subtree(%s) = %v: %s is foreign or repeated", c.ID, sub, id)
		}
		seen[id] = true
	}
}

// TestCountedRollsPurchasableCountsUpTheTreeProp: a category counts its own purchasable products plus those of every
// descendant, so the roots together count every product of the tree, and a category never counts less than a child.
func TestCountedRollsPurchasableCountsUpTheTreeProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		cats := propForest(t, 1)
		v, err := categoryview.New(1, cats)
		if err != nil {
			t.Fatal(err)
		}
		direct := map[string]int{"outside-the-tree": 7}
		total := 0
		for _, c := range cats {
			n := rapid.IntRange(0, 5).Draw(t, "direct")
			direct[c.ID] = n
			total += n
		}
		counted := v.Counted(direct)
		if len(counted) != len(cats) {
			t.Fatalf("%d counted, want %d", len(counted), len(cats))
		}
		byID := map[string]int{}
		for _, c := range counted {
			byID[c.ID] = c.PurchasableCount
		}
		propCheckRollUp(t, cats, direct, byID, total)
	})
}

func propCheckRollUp(t *rapid.T, cats []categoryview.Category, direct, counted map[string]int, total int) {
	t.Helper()
	roots := 0
	for _, c := range cats {
		want := 0
		for id := range propDescendants(cats, c.ID) {
			want += direct[id]
		}
		if counted[c.ID] != want {
			t.Fatalf("category %s counts %d, want %d", c.ID, counted[c.ID], want)
		}
		if c.ParentID == "" {
			roots += counted[c.ID]
		} else if counted[c.ParentID] < counted[c.ID] {
			t.Fatalf("parent %s counts less than child %s", c.ParentID, c.ID)
		}
	}
	if roots != total {
		t.Fatalf("roots count %d products, the tree holds %d", roots, total)
	}
}

// TestNewRefusesEveryBrokenTreeProp: a bad version, a bad or duplicate id, an empty name, an unknown parent or a parent
// cycle (including a self parent) is an ErrInvalidFact, never a half-built view.
func TestNewRefusesEveryBrokenTreeProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		cats := propForest(t, 2)
		version := int64(1)
		i := rapid.IntRange(0, len(cats)-1).Draw(t, "victim")
		switch rapid.IntRange(0, 5).Draw(t, "defect") {
		case 0:
			version = int64(rapid.IntRange(-3, 0).Draw(t, "badVersion"))
		case 1:
			cats[i].ID = rapid.SampledFrom([]string{"", "bad id", "-x", strings.Repeat("a", 65)}).Draw(t, "badID")
		case 2:
			cats[i].Name = ""
		case 3:
			cats[i].ParentID = "ghost"
		case 4:
			j := (i + 1) % len(cats)
			cats[j].ID = cats[i].ID
		default:
			// make a category the parent of one of its own ancestors (or itself): a cycle
			sub := slices.Collect(func(yield func(string) bool) {
				for id := range propDescendants(cats, cats[i].ID) {
					if !yield(id) {
						return
					}
				}
			})
			slices.Sort(sub)
			cats[i].ParentID = rapid.SampledFrom(sub).Draw(t, "descendant")
		}
		if _, err := categoryview.New(version, cats); !errors.Is(err, shared.ErrInvalidFact) {
			t.Fatalf("New(%d, %+v) err = %v, want ErrInvalidFact", version, cats, err)
		}
	})
}

// TestReplaceIsGuardedByTheVersionProp: a publication replaces the tree iff its version is strictly newer; an older or equal
// one is acknowledged without touching the view (even when its categories would be invalid), and a version below 1 is
// refused.
func TestReplaceIsGuardedByTheVersionProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		curVersion := int64(rapid.IntRange(0, 5).Draw(t, "cur"))
		cur := categoryview.View{}
		if curVersion > 0 {
			var err error
			if cur, err = categoryview.New(curVersion, propForest(t, 0)); err != nil {
				t.Fatal(err)
			}
		}
		version := int64(rapid.IntRange(-1, 7).Draw(t, "version"))
		broken := rapid.Bool().Draw(t, "broken")
		cats := propForest(t, 1)
		if broken {
			cats[0].Name = ""
		}
		next, applied, err := categoryview.Replace(cur, version, cats)
		propCheckReplace(t, cur, next, applied, err, version, len(cats), broken)
	})
}

func propCheckReplace(t *rapid.T, cur, next categoryview.View, applied bool, err error, version int64, n int, broken bool) {
	t.Helper()
	switch {
	case version >= 1 && version <= cur.Version():
		propWantUntouched(t, cur, next, applied, err, version)
	case version < 1 || broken:
		if applied || !errors.Is(err, shared.ErrInvalidFact) || next.Version() != cur.Version() {
			t.Fatalf("refused publication %d (broken=%v): applied=%v err=%v", version, broken, applied, err)
		}
	default:
		if !applied || err != nil || next.Version() != version || len(next.Categories()) != n {
			t.Fatalf("version %d over %d: applied=%v err=%v", version, cur.Version(), applied, err)
		}
	}
}

func propWantUntouched(t *rapid.T, cur, next categoryview.View, applied bool, err error, version int64) {
	t.Helper()
	if applied || err != nil || next.Version() != cur.Version() || len(next.Categories()) != len(cur.Categories()) {
		t.Fatalf("stale version %d over %d: applied=%v err=%v next=%d", version, cur.Version(), applied, err, next.Version())
	}
}

// TestSuggestionsAreMatchesShallowestFirstProp: suggestions are matching categories only, at most limit of them (all when
// limit is not positive), ordered by depth.
func TestSuggestionsAreMatchesShallowestFirstProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		v, err := categoryview.New(1, propForest(t, 1))
		if err != nil {
			t.Fatal(err)
		}
		text := rapid.OneOf(rapid.StringMatching(`[A-Za-z]{1,3}`), rapid.SampledFrom([]string{"kettle", "kettles", "mug", "pans", "home"})).Draw(t, "text")
		limit := rapid.IntRange(-1, 6).Draw(t, "limit")
		matches := v.Match(text)
		got := v.Suggestions(text, limit)
		wantLen := len(matches)
		if limit > 0 {
			wantLen = min(limit, len(matches))
		}
		if len(got) != wantLen {
			t.Fatalf("%d suggestions, want %d of %d matches (limit %d)", len(got), wantLen, len(matches), limit)
		}
		for i, c := range got {
			if !slices.Contains(matches, c.ID) {
				t.Fatalf("suggestion %s does not match %q", c.ID, text)
			}
			if i > 0 && len(v.Names(got[i-1].ID)) > len(v.Names(c.ID)) {
				t.Fatalf("suggestions not shallowest first: %+v", got)
			}
		}
	})
}
