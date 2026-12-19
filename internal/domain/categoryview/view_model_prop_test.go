package categoryview_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/IQVO/product-discovery/internal/domain/categoryview"
	"github.com/IQVO/product-discovery/internal/domain/shared"
)

// The model-based test of CategoryView (STANDARD section 2): the view is replaced wholesale by CategoryTreePublished,
// guarded by its version. The model is the version and the category list last accepted, nothing else; every read is
// predicted from that list by plain scans.

// cvmModel is the model: the accepted version (0 = nothing published) and the categories it published.
type cvmModel struct {
	version int64
	cats    []categoryview.Category
}

// cvmReads is everything a reader can observe of a view, for a fixed set of probe ids.
type cvmReads struct {
	Version    int64
	Categories []categoryview.Category
	Get        map[string]categoryview.Category
	Names      map[string][]string
	Subtree    map[string][]string // sorted, so the comparison is about membership
	Counted    []categoryview.Counted
}

var cvmProbes = []string{"c0", "c1", "c2", "c3", "c5", "c11", "ghost", ""}

// cvmDirect is the purchasable count per category the Counted read is given (one id outside every tree).
var cvmDirect = map[string]int{"c0": 1, "c1": 2, "c2": 0, "c3": 4, "c4": 1, "c7": 3, "c10": 5, "outside": 9}

func cvmObserve(v categoryview.View) cvmReads {
	r := cvmReads{Version: v.Version(), Categories: v.Categories(), Get: map[string]categoryview.Category{}, Names: map[string][]string{}, Subtree: map[string][]string{}, Counted: v.Counted(cvmDirect)}
	if len(r.Categories) == 0 && len(r.Counted) == 0 { // an empty tree: nil and empty lists read the same
		r.Categories, r.Counted = nil, nil
	}
	for _, id := range cvmProbes {
		if c, ok := v.Get(id); ok {
			r.Get[id] = c
		}
		if n := v.Names(id); n != nil {
			r.Names[id] = n
		}
		if s := v.Subtree(id); s != nil {
			s = slices.Clone(s)
			if s[0] != id {
				r.Subtree[id] = []string{"<not led by " + id + ">"}
				continue
			}
			slices.Sort(s)
			r.Subtree[id] = s
		}
	}
	return r
}

// predict is what the reads of the model's tree must be.
func (m cvmModel) predict() cvmReads {
	r := cvmReads{Version: m.version, Get: map[string]categoryview.Category{}, Names: map[string][]string{}, Subtree: map[string][]string{}}
	sorted := slices.Clone(m.cats)
	slices.SortFunc(sorted, func(a, b categoryview.Category) int {
		if a.Path != b.Path {
			return strings.Compare(a.Path, b.Path)
		}
		return strings.Compare(a.ID, b.ID)
	})
	byID := map[string]categoryview.Category{}
	for _, c := range m.cats {
		byID[c.ID] = c
	}
	for _, c := range sorted {
		n := 0
		for id := range propDescendants(m.cats, c.ID) {
			n += cvmDirect[id]
		}
		r.Categories = append(r.Categories, c)
		r.Counted = append(r.Counted, categoryview.Counted{Category: c, PurchasableCount: n})
	}
	for _, id := range cvmProbes {
		c, ok := byID[id]
		if !ok {
			continue
		}
		r.Get[id] = c
		var names []string
		for cur := c; ; cur = byID[cur.ParentID] {
			names = append([]string{cur.Name}, names...)
			if cur.ParentID == "" {
				break
			}
		}
		r.Names[id] = names
		var sub []string
		for d := range propDescendants(m.cats, id) {
			sub = append(sub, d)
		}
		slices.Sort(sub)
		r.Subtree[id] = sub
	}
	if len(r.Categories) == 0 {
		r.Categories, r.Counted = nil, nil
	}
	return r
}

type cvmHarness struct {
	cov *modelCoverage
	v   categoryview.View
	m   cvmModel
}

// cvmBreak introduces one defect the New rules refuse into a tree of at least two categories.
func cvmBreak(t *rapid.T, cats []categoryview.Category) (string, []categoryview.Category) {
	cats = slices.Clone(cats)
	i := rapid.IntRange(0, len(cats)-1).Draw(t, "victim")
	switch kind := rapid.SampledFrom([]string{"id", "name", "parent", "duplicate", "self", "cycle"}).Draw(t, "defect"); kind {
	case "id":
		cats[i].ID = rapid.SampledFrom([]string{"", "bad id", "-c", strings.Repeat("c", shared.MaxID+1)}).Draw(t, "badID")
		return kind, cats
	case "name":
		cats[i].Name = ""
		return kind, cats
	case "parent":
		cats[i].ParentID = "ghost"
		return kind, cats
	case "duplicate":
		cats[(i+1)%len(cats)].ID = cats[i].ID
		return kind, cats
	case "cycle":
		// a child becomes the parent of its own parent; without any parent link, fall back to a self parent
		for j, c := range cats {
			if c.ParentID == "" {
				continue
			}
			for k := range cats {
				if cats[k].ID == c.ParentID {
					cats[k].ParentID = cats[j].ID
					return kind, cats
				}
			}
		}
	}
	cats[i].ParentID = cats[i].ID
	return "self", cats
}

// publish feeds one CategoryTreePublished: a newer, equal, older or invalid version, with a valid or a broken tree.
func (h *cvmHarness) publish(t *rapid.T) {
	version := h.m.version + rapid.Int64Range(-2, 2).Draw(t, "delta")
	if rapid.IntRange(0, 5).Draw(t, "badVersion") == 0 {
		version = rapid.Int64Range(-1, 0).Draw(t, "low")
	}
	cats := propForest(t, 0)
	defect := ""
	if len(cats) >= 2 && rapid.IntRange(0, 3).Draw(t, "broken") == 0 {
		defect, cats = cvmBreak(t, cats)
	}
	before := cvmObserve(h.v)
	next, applied, err := categoryview.Replace(h.v, version, cats)
	if after := cvmObserve(h.v); !reflect.DeepEqual(after, before) {
		t.Fatalf("Replace changed the view it was given")
	}
	tag := h.expect(t, version, defect, cats, applied, err)
	if !reflect.DeepEqual(cvmObserve(next), h.m.predict()) {
		t.Fatalf("%s version %d: reads\n%+v\nmodel\n%+v", tag, version, cvmObserve(next), h.m.predict())
	}
	h.cov.hit(tag)
	h.v = next
}

// expect checks the outcome against the model and updates it; it returns the coverage tag of the outcome.
func (h *cvmHarness) expect(t *rapid.T, version int64, defect string, cats []categoryview.Category, applied bool, err error) string {
	switch {
	case version >= 1 && version <= h.m.version:
		if applied || err != nil {
			t.Fatalf("stale version %d over %d: applied=%v err=%v", version, h.m.version, applied, err)
		}
		if defect != "" {
			return "stale:broken"
		}
		return "stale:publish"
	case version < 1 || defect != "":
		if applied || !errors.Is(err, shared.ErrInvalidFact) {
			t.Fatalf("version %d defect %q: applied=%v err=%v, want ErrInvalidFact", version, defect, applied, err)
		}
		if version < 1 {
			return "refused:version"
		}
		return "refused:" + defect
	}
	if !applied || err != nil {
		t.Fatalf("newer version %d over %d: applied=%v err=%v", version, h.m.version, applied, err)
	}
	h.m = cvmModel{version: version, cats: slices.Clone(cats)}
	if len(cats) == 0 {
		return "ok:empty-tree"
	}
	return "ok:publish"
}

func (h *cvmHarness) check(t *rapid.T) {
	if got, want := cvmObserve(h.v), h.m.predict(); !reflect.DeepEqual(got, want) {
		t.Fatalf("reads\n%+v\nmodel\n%+v", got, want)
	}
	if h.v.Version() > 0 {
		again, applied, err := categoryview.Replace(h.v, h.v.Version(), nil)
		if applied || err != nil || !reflect.DeepEqual(cvmObserve(again), cvmObserve(h.v)) {
			t.Fatalf("a replay of the current version must be a no-op: applied=%v err=%v", applied, err)
		}
	}
}

func (h *cvmHarness) states() []string {
	switch {
	case h.m.version == 0:
		return []string{"state:unpublished"}
	case h.m.version >= 3:
		return []string{"state:republished"}
	}
	return []string{"state:published"}
}

func runCategoryViewModel(t *testing.T, cov *modelCoverage) {
	rapid.Check(t, func(t *rapid.T) {
		h := &cvmHarness{cov: cov}
		cov.repeat(t, map[string]func(*rapid.T){"publish": h.publish}, h.check, h.states)
	})
}

// TestCategoryViewFollowsItsModelProp: any sequence of tree publications (newer, equal, older and invalid versions;
// valid and broken trees) leaves a view whose every read (version, ordered categories, Get, Names, Subtree, Counted)
// equals the last accepted publication; a stale publication is acknowledged untouched even when its tree is broken, an
// invalid one is ErrInvalidFact and changes nothing, and Replace never alters the view it was given.
func TestCategoryViewFollowsItsModelProp(t *testing.T) {
	runCategoryViewModel(t, nil)
}

// TestCategoryViewModelPropCoverage: at rapid's default depth every outcome (applied, empty tree, stale, stale broken,
// bad version and each kind of broken tree) occurs and the view gets republished.
func TestCategoryViewModelPropCoverage(t *testing.T) {
	cov := newModelCoverage()
	runCategoryViewModel(t, cov)
	cov.require(t, "ok:publish", "ok:empty-tree", "stale:publish", "stale:broken", "refused:version", "refused:id", "refused:name",
		"refused:parent", "refused:duplicate", "refused:self", "refused:cycle", "state:published", "state:republished")
}
