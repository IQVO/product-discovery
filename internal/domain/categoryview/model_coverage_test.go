package categoryview_test

import (
	"sort"
	"testing"

	"pgregory.net/rapid"
)

// modelCoverage counts, across one or more rapid.Check runs, which actions of a model-based test ran, which outcome
// each command reached (accepted, stale, refused) and which model states were seen ("test your generators", Hughes
// section 4). A model test that never reaches the interesting states passes without testing anything. A nil
// *modelCoverage counts nothing, so the plain property and its coverage twin share one harness.
type modelCoverage struct {
	declared map[string]bool
	actions  map[string]int
	seen     map[string]int
}

func newModelCoverage() *modelCoverage {
	return &modelCoverage{declared: map[string]bool{}, actions: map[string]int{}, seen: map[string]int{}}
}

// hit records one outcome or state tag.
func (c *modelCoverage) hit(tag string) {
	if c != nil {
		c.seen[tag]++
	}
}

// repeat runs t.Repeat over actions with check as the invariant action ("") and records, after every step, the
// action that ran and every state tag the model reports.
func (c *modelCoverage) repeat(t *rapid.T, actions map[string]func(*rapid.T), check func(*rapid.T), states func() []string) {
	wrapped := make(map[string]func(*rapid.T), len(actions)+1)
	for name, act := range actions {
		if c != nil {
			c.declared[name] = true
		}
		wrapped[name] = func(t *rapid.T) {
			act(t)
			if c != nil {
				c.actions[name]++
			}
		}
	}
	wrapped[""] = func(t *rapid.T) {
		check(t)
		for _, s := range states() {
			c.hit(s)
		}
	}
	t.Repeat(wrapped)
}

// require fails unless every declared action ran and every tag in tags was seen.
func (c *modelCoverage) require(t *testing.T, tags ...string) {
	t.Helper()
	var missing []string
	for name := range c.declared {
		if c.actions[name] == 0 {
			missing = append(missing, "action "+name)
		}
	}
	for _, s := range tags {
		if c.seen[s] == 0 {
			missing = append(missing, s)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Fatalf("generator never reached %v (actions %v, seen %v)", missing, c.actions, c.seen)
	}
}
