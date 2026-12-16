package bind

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"Dendrite/pkg/testintel/decompose"
	"Dendrite/pkg/testintel/models"
	"Dendrite/pkg/testkit"
)

// offline runs Stage 1 without any model: the splitter writes the steps.
func offline(t *testing.T) decompose.Options {
	t.Helper()
	t.Setenv("LITELLM_PROXY_URL", "http://127.0.0.1:1")
	return decompose.Options{Models: models.Options{Offline: true, NoLocal: true}}
}

func TestPlanDecomposesThenBinds(t *testing.T) {
	standin(t)
	r, err := Plan(context.Background(), "Given a user, when they log in, then they see the dashboard",
		PlanOptions{Decompose: offline(t), Bind: Options{Root: t.TempDir()}})
	testkit.Check(t, err)
	testkit.Equal(t, "steps", len(r.Steps.Steps), 3)
	testkit.Equal(t, "splitter", r.Steps.Degraded, true)
	testkit.Equal(t, "bindings", len(r.Binding.Bindings), 3)
	testkit.Equal(t, "the log-in step is reused", r.Binding.Bindings[1].Decision, Reuse)
	testkit.Equal(t, "reuse rate", r.ReuseRate, 1.0/3)
}

func TestPlanRejectsAnEmptyDescription(t *testing.T) {
	_, err := Plan(context.Background(), " ", PlanOptions{Decompose: offline(t)})
	testkit.Equal(t, "error", errors.Is(err, decompose.ErrEmptyDescription), true)
}

func TestDefaultCacheLivesUnderTheDendriteHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("DENDRITE_HOME", home)
	testkit.Equal(t, "dir", DefaultCache().Dir, filepath.Join(home, "cache", "testintel-bind"))
}

func TestDefaultCacheWithoutAHomeCachesNothing(t *testing.T) {
	t.Setenv("DENDRITE_HOME", "")
	t.Setenv("HOME", "")
	testkit.Equal(t, "cache", DefaultCache() == nil, true)
}

func TestCamelStartsLowerAfterDroppedWords(t *testing.T) {
	testkit.Equal(t, "identifier", camel([]string{"-", "Open", "page"}), "openPage")
}
